package notificationchannelservice

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	stdmail "net/mail"
	"net/textproto"
	"strings"
	"time"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/wneessen/go-mail"
)

var (
	ErrMailAuthRequired      = errors.New("SMTP authentication required")
	ErrMailAuthTemporary     = errors.New("SMTP authentication temporarily unavailable")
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

	defer func() {
		_ = client.Close()
	}()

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
	err = client.DialAndSendWithContext(ctx, message)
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

	smtpClient, err := client.DialToSMTPClientWithContext(ctx)
	if err != nil {
		return errors.Join(err, mailConnectionError(err))
	}
	defer func() { _ = smtpClient.Quit() }()

	// Some servers require authentication only at MAIL FROM. End the
	// transaction before any recipient or message data is submitted.
	if sender := mailServer.SenderEmailAddress; sender != nil && *sender != "" {
		address, err := stdmail.ParseAddress(*sender)
		if err != nil {
			return ErrMailSenderRejected
		}
		if err := smtpClient.Mail("<" + address.Address + ">"); err != nil {
			if reply, ok := errors.AsType[*textproto.Error](err); ok {
				if reply.Code == 530 && (mailServer.IsAuthenticationRequired == nil || !*mailServer.IsAuthenticationRequired) {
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
	if e, ok := errors.AsType[*net.OpError](err); ok && e.Op == "dial" {
		return ErrMailServerUnreachable
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return ErrMailTLS
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return ErrMailTLS
	}
	// go-mail wraps AUTH replies but returns a plain error when AUTH is absent.
	if errors.Is(err, mail.ErrNoSupportedAuthDiscovered) || err.Error() == "server does not support SMTP AUTH" {
		return ErrMailAuthUnsupported
	}
	if strings.HasPrefix(err.Error(), "SMTP AUTH failed:") {
		if reply, ok := errors.AsType[*textproto.Error](err); ok && reply.Code >= 400 && reply.Code < 500 {
			return ErrMailAuthTemporary
		}
		return ErrMailAuth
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
	options := []mail.Option{
		mail.WithPort(*mailServer.Port),
		mail.WithTimeout(5 * time.Second),
	}

	enforceTLS := mailServer.IsTlsEnforced != nil && *mailServer.IsTlsEnforced
	switch {
	case !enforceTLS:
		options = append(options, mail.WithTLSPolicy(mail.TLSOpportunistic))
	case *mailServer.Port == mail.DefaultPortSSL:
		options = append(options, mail.WithSSL())
	default:
		options = append(options, mail.WithTLSPolicy(mail.TLSMandatory))
	}

	if mailServer.IsAuthenticationRequired != nil && *mailServer.IsAuthenticationRequired {
		if mailServer.Username == nil || strings.TrimSpace(*mailServer.Username) == "" || mailServer.Password == nil || strings.TrimSpace(*mailServer.Password) == "" {
			return nil, ErrMailAuth
		}
		// Auto-discovery excludes PLAIN and LOGIN if optional STARTTLS is unavailable.
		auth := mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover)
		if enforceTLS {
			// Exchange can advertise NTLM alongside LOGIN, but the channel has
			// no NT domain. Prefer password authentication over NTLM after TLS.
			auth = mail.WithOpportunisticSMTPAuth(
				mail.SMTPAuthSCRAMSHA256PLUS, mail.SMTPAuthSCRAMSHA256,
				mail.SMTPAuthSCRAMSHA1PLUS, mail.SMTPAuthSCRAMSHA1,
				mail.SMTPAuthPlain, mail.SMTPAuthLogin,
			)
		}
		options = append(options, auth,
			mail.WithUsername(*mailServer.Username), mail.WithPassword(*mailServer.Password))
	}

	client, err := mail.NewClient(
		*mailServer.Domain,
		options...,
	)
	if err != nil {
		return nil, errors.Join(err, ErrCreateMailClient)
	}
	return client, nil
}
