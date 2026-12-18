package notificationchannelservice

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/textproto"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/wneessen/go-mail"
	"github.com/wneessen/go-mail/smtp"
)

var (
	ErrMailAuthRequired      = errors.New("SMTP authentication required")
	ErrMailAuthTemporary     = errors.New("SMTP authentication temporarily unavailable")
	ErrMailDisconnected      = errors.New("SMTP connection interrupted")
	ErrMailTemporary         = errors.New("SMTP service temporarily unavailable")
	ErrMailSenderRejected    = errors.New("SMTP sender rejected")
	ErrMailAuth              = errors.New("SMTP authentication failed")
	ErrMailAuthUnsupported   = errors.New("no compatible SMTP authentication method")
	ErrMailTooLarge          = errors.New("email exceeds the configured size limit")
	ErrAttachmentsTooLarge   = errors.New("attachments exceed the configured size limit")
	ErrMailDNS               = errors.New("mail server hostname resolution failed")
	ErrMailTimeout           = errors.New("mail server connection timed out")
	ErrMailTLS               = errors.New("mail server TLS negotiation failed")
	ErrMailSMTP              = errors.New("SMTP handshake failed")
	ErrCreateMailClient      = errors.New("failed to create mail client")
	ErrMailServerUnreachable = errors.New("mail server is unreachable")
	ErrCreatingMailMessage   = errors.New("failed to create mail message")
	ErrSendingEmail          = errors.New("failed to send mail")
)

type MailService interface {
	// SendMail sends an HTML email
	SendMail(
		ctx context.Context,
		mailServer models.NotificationChannel,
		receiver string,
		subject string,
		body string,
	) error

	// ConnectionCheck checks connection for host, port and TLS settings
	ConnectionCheck(ctx context.Context, mailServer models.NotificationChannel) error
}

type mailService struct {
	rootCAs *x509.CertPool
}

func NewMailService() MailService {
	return &mailService{}
}

// SendMail sends an email to the given receiver.
// The message has to be in HTML format.
func (m *mailService) SendMail(
	ctx context.Context,
	mailServer models.NotificationChannel,
	receiver string,
	subject string,
	body string,
) error {
	client, err := m.createClient(mailServer)
	if err != nil {
		return err
	}

	message := mail.NewMsg()
	if err := message.From(*mailServer.SenderEmailAddress); err != nil {
		return errors.Join(err, ErrCreatingMailMessage)
	}
	if err := message.To(receiver); err != nil {
		return errors.Join(err, ErrCreatingMailMessage)
	}
	body = strings.ReplaceAll(body, "\n", "<br>") // Convert newlines to HTML line breaks
	message.Subject(subject)
	message.SetBodyString(mail.TypeTextHTML, body)

	if err := checkMailSize(message, mailServer); err != nil {
		return err
	}
	session, err := m.dialSMTP(ctx, client, mailServer)
	if err != nil {
		return errors.Join(err, ErrSendingEmail)
	}
	sendErr := client.SendWithSMTPClient(session, message)
	err = errors.Join(sendErr, client.CloseWithSMTPClient(session))
	if err != nil {
		return errors.Join(err, ErrSendingEmail)
	}
	return nil
}

// The form uses decimal units (1 GB = 1000 MB). Count attachments before
// encoding and the entire MIME message after encoding. Legacy channels
// may store a non-positive value for an unset limit.
func checkMailSize(message *mail.Msg, channel models.NotificationChannel) error {
	const megabyte = 1_000_000
	if limit := channel.MaxEmailAttachmentSizeMb; limit != nil && *limit > 0 {
		var total int64
		for _, file := range message.GetAttachments() {
			n, err := file.Writer(io.Discard)
			if err != nil {
				return errors.Join(ErrCreatingMailMessage, err)
			}
			total += n
			if total > int64(*limit)*megabyte {
				return ErrAttachmentsTooLarge
			}
		}
	}
	if limit := channel.MaxEmailIncludeSizeMb; limit != nil && *limit > 0 {
		size, err := message.WriteTo(io.Discard)
		if err != nil {
			return errors.Join(ErrCreatingMailMessage, err)
		}
		if size > int64(*limit)*megabyte {
			return ErrMailTooLarge
		}
	}
	return nil
}

func (m *mailService) ConnectionCheck(ctx context.Context, mailServer models.NotificationChannel) error {
	client, err := m.createClient(mailServer)
	if err != nil {
		return err
	}

	smtpClient, err := m.dialSMTP(ctx, client, mailServer)
	if err != nil {
		return err
	}
	defer func() { _ = smtpClient.Quit() }()

	// Some servers require authentication only at MAIL FROM. End the
	// transaction before any recipient or message data is submitted.
	if sender := mailServer.SenderEmailAddress; sender != nil && *sender != "" {
		msg := mail.NewMsg()
		if err := msg.From(*sender); err != nil {
			return ErrMailSenderRejected
		}
		address, err := msg.GetSender(false)
		if err != nil {
			return ErrMailSenderRejected
		}
		if err := smtpClient.Mail(address); err != nil {
			if reply, ok := errors.AsType[*textproto.Error](err); ok {
				if reply.Code >= 400 && reply.Code < 500 {
					return errors.Join(err, ErrMailTemporary)
				}
				if reply.Code == 530 {
					if strings.Contains(strings.ToUpper(reply.Msg), "STARTTLS") {
						return errors.Join(err, ErrMailTLS)
					}
					return errors.Join(err, ErrMailAuthRequired)
				}
				return errors.Join(err, ErrMailSenderRejected)
			}
			return errors.Join(err, mailConnectionError(err))
		}
	}
	return nil
}

func mailConnectionError(err error) error {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return ErrMailDNS
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return ErrMailTimeout
	}
	if e, ok := errors.AsType[*net.OpError](err); ok {
		if e.Op == "dial" {
			return ErrMailServerUnreachable
		}
		if e.Op == "read" || e.Op == "write" {
			return ErrMailDisconnected
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return ErrMailDisconnected
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return ErrMailTLS
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return ErrMailTLS
	}
	// SMTP status 454 indicates temporary TLS unavailability during STARTTLS.
	if e, ok := errors.AsType[*textproto.Error](err); ok && e.Code == 454 {
		return ErrMailTLS
	}
	if strings.HasPrefix(err.Error(), "STARTTLS mode set to:") ||
		strings.HasPrefix(err.Error(), "tls:") || strings.HasPrefix(err.Error(), "remote error: tls:") {
		return ErrMailTLS
	}
	return ErrMailSMTP
}

func (m *mailService) createClient(mailServer models.NotificationChannel) (*mail.Client, error) {
	if mailServer.IsAuthenticationRequired != nil && *mailServer.IsAuthenticationRequired {
		if mailServer.Username == nil || strings.TrimSpace(*mailServer.Username) == "" || mailServer.Password == nil || strings.TrimSpace(*mailServer.Password) == "" {
			return nil, ErrMailAuth
		}
	}

	options := []mail.Option{
		mail.WithPort(*mailServer.Port),
		mail.WithTimeout(5 * time.Second),
		// dialSMTP handles STARTTLS only when the connection isn't already encrypted.
		mail.WithTLSPolicy(mail.NoTLS),
	}
	if mailServer.IsTlsEnforced != nil && *mailServer.IsTlsEnforced {
		options = append(options, mail.WithDialContextFunc(detectSMTPTransport(m.tlsConfig(mailServer))))
	}
	client, err := mail.NewClient(*mailServer.Domain, options...)
	if err != nil {
		return nil, errors.Join(err, ErrCreateMailClient)
	}
	return client, nil
}

func (m *mailService) tlsConfig(channel models.NotificationChannel) *tls.Config {
	return &tls.Config{ServerName: *channel.Domain, MinVersion: mail.DefaultTLSMinVersion, RootCAs: m.rootCAs}
}

// greetingConn preserves the SMTP greeting for go-mail after peeking.
type greetingConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *greetingConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

// STARTTLS servers speak first. Implicit TLS servers wait for a ClientHello.
// Probe on the same connection so normal STARTTLS servers never see TLS
// handshake bytes before the STARTTLS command.
func detectSMTPTransport(cfg *tls.Config) mail.DialContextFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		deadline := time.Now().Add(time.Second)
		if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
			deadline = end
		}
		if err = conn.SetReadDeadline(deadline); err != nil {
			_ = conn.Close()
			return nil, err
		}
		reader := bufio.NewReader(conn)
		_, err = reader.Peek(1)
		if err == nil {
			// go-mail resets the connection deadline before reading the greeting.
			return &greetingConn{Conn: conn, reader: reader}, nil
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			_ = conn.Close()
			return nil, err
		}
		if err = conn.SetReadDeadline(time.Time{}); err != nil {
			_ = conn.Close()
			return nil, err
		}
		secure := tls.Client(conn, cfg)
		if err = secure.HandshakeContext(ctx); err == nil {
			return secure, nil
		}
		_ = conn.Close()
		// A delayed SMTP greeting can race the ClientHello. Reconnect once
		// for STARTTLS only on a 220 greeting, never on a certificate error.
		if header, ok := errors.AsType[tls.RecordHeaderError](err); ok {
			switch string(header.RecordHeader[:4]) {
			case "220 ", "220-":
				return dialer.DialContext(ctx, network, address)
			}
		}
		return nil, err
	}
}

// dialSMTP selects authentication after EHLO and any STARTTLS upgrade.
// Both connection checks and delivery make at most one authentication attempt.
func (m *mailService) dialSMTP(ctx context.Context, client *mail.Client, channel models.NotificationChannel) (*smtp.Client, error) {
	session, err := client.DialToSMTPClientWithContext(ctx)
	if err != nil {
		return nil, errors.Join(err, mailConnectionError(err))
	}
	state, _ := session.TLSConnectionState()
	if channel.IsTlsEnforced != nil && *channel.IsTlsEnforced && !state.HandshakeComplete {
		if ok, _ := session.Extension("STARTTLS"); !ok {
			_ = session.Close()
			return nil, ErrMailTLS
		}
		if err := session.StartTLS(m.tlsConfig(channel)); err != nil {
			_ = session.Close()
			return nil, errors.Join(err, ErrMailTLS)
		}
		state, _ = session.TLSConnectionState()
		if !state.HandshakeComplete {
			_ = session.Close()
			return nil, ErrMailTLS
		}
	}
	if channel.IsAuthenticationRequired == nil || !*channel.IsAuthenticationRequired {
		return session, nil
	}

	_, advertised := session.Extension("AUTH")
	auth := smtpAuth(advertised, state, channel)
	if auth == nil {
		_ = client.CloseWithSMTPClient(session)
		return nil, ErrMailAuthUnsupported
	}
	if err := session.Auth(auth); err != nil {
		_ = session.Close()
		return nil, mailAuthError(err)
	}
	return session, nil
}

func mailAuthError(err error) error {
	// A transport timeout is not evidence that the relay rejected credentials.
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return errors.Join(err, ErrMailTimeout)
	}
	reply, ok := errors.AsType[*textproto.Error](err)
	if !ok {
		return errors.Join(err, mailConnectionError(err))
	}
	if reply.Code >= 400 && reply.Code < 500 {
		return errors.Join(err, ErrMailAuthTemporary)
	}
	if reply.Code == 538 || (reply.Code == 530 && strings.Contains(strings.ToUpper(reply.Msg), "STARTTLS")) {
		return errors.Join(err, ErrMailTLS)
	}
	return errors.Join(err, ErrMailAuth)
}

// IsPermanentMailError identifies failures that retrying the same message cannot resolve.
func IsPermanentMailError(err error) bool {
	if send, ok := errors.AsType[*mail.SendError](err); ok && send.ErrorCode() >= 500 && send.ErrorCode() < 600 {
		return true
	}
	return errors.Is(err, ErrMailTooLarge) || errors.Is(err, ErrAttachmentsTooLarge) ||
		errors.Is(err, ErrMailAuth) || errors.Is(err, ErrMailAuthUnsupported) ||
		errors.Is(err, ErrCreatingMailMessage) || errors.Is(err, ErrCreateMailClient)
}

// Keep go-mail's SCRAM preference. On encrypted sessions prefer PLAIN and
// LOGIN over NTLM because SMTP channels have no NT domain setting.
func smtpAuth(advertised string, state tls.ConnectionState, channel models.NotificationChannel) smtp.Auth {
	methods := strings.Fields(strings.ToUpper(advertised))
	offers := func(method mail.SMTPAuthType) bool { return slices.Contains(methods, string(method)) }
	user, password := *channel.Username, *channel.Password
	switch {
	case state.HandshakeComplete && offers(mail.SMTPAuthSCRAMSHA256PLUS):
		return smtp.ScramSHA256PlusAuth(user, password, &state)
	case offers(mail.SMTPAuthSCRAMSHA256):
		return smtp.ScramSHA256Auth(user, password)
	case state.HandshakeComplete && offers(mail.SMTPAuthSCRAMSHA1PLUS):
		return smtp.ScramSHA1PlusAuth(user, password, &state)
	case offers(mail.SMTPAuthSCRAMSHA1):
		return smtp.ScramSHA1Auth(user, password)
	case state.HandshakeComplete && offers(mail.SMTPAuthPlain):
		return smtp.PlainAuth("", user, password, *channel.Domain, false)
	case state.HandshakeComplete && offers(mail.SMTPAuthLogin):
		return smtp.LoginAuth(user, password, *channel.Domain, false)
	case offers(mail.SMTPAuthNTLM):
		return smtp.NTLMAuth(user, password, "")
	case offers(mail.SMTPAuthCramMD5):
		return smtp.CRAMMD5Auth(user, password)
	default:
		return nil
	}
}
