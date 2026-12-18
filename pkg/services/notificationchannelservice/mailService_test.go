// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/stretchr/testify/require"
	"github.com/wneessen/go-mail"
	"github.com/wneessen/go-mail/smtp"
)

func TestMailConnectionCheck(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enforced bool
		greeting string
		hello    string
		sender   string
		auth     bool
		want     error
	}{
		{"plaintext without STARTTLS", false, "220 localhost", "250 localhost", "", false, nil},
		{"advertised STARTTLS rejected", false, "220 localhost", "250-localhost\r\n250 STARTTLS", "", false, ErrMailTLS},
		{"enforcement blocks plaintext AUTH", true, "220 localhost", "250-localhost\r\n250 AUTH CRAM-MD5", "", true, ErrMailTLS},
		{"mandatory STARTTLS missing", true, "220 localhost", "250 localhost", "", false, ErrMailTLS},
		{"SMTP greeting rejected", false, "421 unavailable", "", "", false, ErrMailSMTP},
		{"malformed sender", false, "220 localhost", "250 localhost", "invalid", false, ErrMailSenderRejected},
		{"plaintext must not use password auth", false, "220 localhost", "250-localhost\r\n250 AUTH LOGIN PLAIN", "", true, ErrMailAuthUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer func() { require.NoError(t, listener.Close()) }()
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				_, _ = fmt.Fprintf(conn, "%s\r\n", tc.greeting)
				scanner := bufio.NewScanner(conn)
				for scanner.Scan() {
					switch {
					case strings.HasPrefix(scanner.Text(), "EHLO "):
						_, _ = fmt.Fprintf(conn, "%s\r\n", tc.hello)
					case scanner.Text() == "STARTTLS":
						_, _ = fmt.Fprint(conn, "454 TLS unavailable\r\n")
						return
					case scanner.Text() == "QUIT":
						_, _ = fmt.Fprint(conn, "221 bye\r\n")
						return
					default:
						return
					}
				}
			}()
			err = NewMailService().ConnectionCheck(t.Context(), models.NotificationChannel{
				Domain: new("127.0.0.1"), Port: new(listener.Addr().(*net.TCPAddr).Port), IsTlsEnforced: &tc.enforced,
				SenderEmailAddress:       &tc.sender,
				IsAuthenticationRequired: &tc.auth, Username: new("user"), Password: new("pass"),
			})
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestSMTPAuthSelection(t *testing.T) {
	channel := models.NotificationChannel{Domain: new("smtp.example.test"), Username: new("user"), Password: new("pass")}
	for _, tc := range []struct {
		advertised string
		encrypted  bool
		want       string
	}{
		{"GSSAPI NTLM LOGIN PLAIN", true, "PLAIN"},
		{"GSSAPI NTLM LOGIN", true, "LOGIN"},
		{"GSSAPI NTLM LOGIN", false, "NTLM"},
		{"LOGIN PLAIN", false, ""},
		{"GSSAPI", true, ""},
		{"NTLM LOGIN PLAIN SCRAM-SHA-256 SCRAM-SHA-256-PLUS", true, "SCRAM-SHA-256-PLUS"},
		{"SCRAM-SHA-256-PLUS SCRAM-SHA-256 LOGIN", false, "SCRAM-SHA-256"},
		{"LOGIN SCRAM-SHA-1-PLUS SCRAM-SHA-1", true, "SCRAM-SHA-1-PLUS"},
		{"SCRAM-SHA-1-PLUS SCRAM-SHA-1 LOGIN", false, "SCRAM-SHA-1"},
		{"PLAIN CRAM-MD5", false, "CRAM-MD5"},
	} {
		t.Run(fmt.Sprintf("TLS=%t/%s", tc.encrypted, tc.advertised), func(t *testing.T) {
			auth := smtpAuth(tc.advertised, tls.ConnectionState{HandshakeComplete: tc.encrypted}, channel)
			if tc.want == "" {
				require.Nil(t, auth)
				return
			}
			require.NotNil(t, auth)
			method, _, err := auth.Start(&smtp.ServerInfo{Name: *channel.Domain, TLS: tc.encrypted, Auth: strings.Fields(tc.advertised)})
			require.NoError(t, err)
			require.Equal(t, tc.want, method)
		})
	}
}

func TestMailConnectionError(t *testing.T) {
	require.ErrorIs(t, mailConnectionError(tls.RecordHeaderError{Msg: "unexpected plaintext"}), ErrMailTLS)
	require.ErrorIs(t, mailConnectionError(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}), ErrMailTLS)
	require.ErrorIs(t, mailConnectionError(errors.New("remote error: tls: handshake failure")), ErrMailTLS)
	require.ErrorIs(t, mailConnectionError(&net.OpError{Op: "dial", Err: &net.DNSError{}}), ErrMailDNS)
	require.ErrorIs(t, mailConnectionError(&net.OpError{Op: "dial", Err: context.DeadlineExceeded}), ErrMailTimeout)
	require.ErrorIs(t, mailConnectionError(&net.OpError{Op: "dial", Err: net.ErrClosed}), ErrMailServerUnreachable)
}

func TestMailDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, username, password string
		recipient                string
		want                     error
	}{
		{"authenticated delivery", "user", "pass", "recipient@example.com", nil},
		{"delivery rejected during authentication", "user", "wrong", "recipient@example.com", ErrMailAuth},
		{"recipient rejected after authentication", "user", "pass", "unknown@example.com", ErrSendingEmail},
		{"wrong password", "user", "wrong", "", ErrMailAuth},
		{"wrong username", "wrong", "pass", "", ErrMailAuth},
		{"both wrong", "wrong", "wrong", "", ErrMailAuth},
		{"missing username", "", "pass", "", ErrMailAuth},
		{"missing password", "user", "", "", ErrMailAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer func() { require.NoError(t, listener.Close()) }()
			delivered := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				server := textproto.NewConn(conn)
				_ = server.PrintfLine("220 localhost")
				for {
					line, err := server.ReadLine()
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO "):
						_ = server.PrintfLine("250-localhost\r\n250 AUTH CRAM-MD5")
					case line == "AUTH CRAM-MD5":
						_ = server.PrintfLine("334 dGVzdA==")
						response, _ := server.ReadLine()
						// CRAM-MD5 response for user/pass and the challenge "test".
						if response != "dXNlciAxYjk5YjI1MjNkYTFjN2U4ZTI4YTI4MDIxZjk4MTA5ZQ==" {
							_ = server.PrintfLine("535 authentication failed")
						} else {
							_ = server.PrintfLine("235 authenticated")
						}
					case strings.HasPrefix(line, "MAIL FROM:<sender@example.com>"), line == "RCPT TO:<recipient@example.com>", line == "NOOP", line == "RSET":
						_ = server.PrintfLine("250 OK")
					case line == "RCPT TO:<unknown@example.com>":
						_ = server.PrintfLine("550 unknown recipient")
					case line == "DATA":
						_ = server.PrintfLine("354 send message")
						body, _ := server.ReadDotBytes()
						delivered <- string(body)
						_ = server.PrintfLine("250 accepted")
					case line == "QUIT":
						_ = server.PrintfLine("221 bye")
						return
					default:
						_ = server.PrintfLine("500 unexpected command")
					}
				}
			}()
			channel := models.NotificationChannel{
				Domain: new("127.0.0.1"), Port: new(listener.Addr().(*net.TCPAddr).Port),
				SenderEmailAddress: new("sender@example.com"), IsAuthenticationRequired: new(true),
				Username: &tc.username, Password: &tc.password, MaxEmailIncludeSizeMb: new(1),
			}
			if tc.recipient == "" {
				err = NewMailService().ConnectionCheck(t.Context(), channel)
			} else {
				err = NewMailService().SendMail(t.Context(), channel, tc.recipient, "Test subject", "test body")
			}
			require.ErrorIs(t, err, tc.want)
			if tc.want != nil && tc.recipient != "" {
				require.ErrorIs(t, err, ErrSendingEmail)
				require.Empty(t, delivered)
			}
			if tc.want == nil {
				require.Len(t, delivered, 1)
				body := <-delivered
				require.Contains(t, body, "sender@example.com")
				require.Contains(t, body, "Test subject")
				require.Contains(t, body, "test body")
			}
		})
	}
}

func TestMailInvalidPort(t *testing.T) {
	channel := models.NotificationChannel{Domain: new("localhost"), Port: new(65536)}
	service := NewMailService()
	require.ErrorIs(t, service.ConnectionCheck(t.Context(), channel), ErrCreateMailClient)
	err := service.SendMail(t.Context(), channel, "recipient@example.com", "subject", "body")
	require.ErrorIs(t, err, ErrCreateMailClient)
	require.ErrorIs(t, err, mail.ErrInvalidPort)
}

func TestMailSizeReadFailure(t *testing.T) {
	msg := mail.NewMsg()
	msg.SetBodyString(mail.TypeTextHTML, "body")
	require.NoError(t, msg.AttachReader("report.txt", strings.NewReader("report")))
	msg.GetAttachments()[0].Writer = func(io.Writer) (int64, error) { return 0, io.ErrUnexpectedEOF }
	for _, channel := range []models.NotificationChannel{
		{MaxEmailAttachmentSizeMb: new(1)},
		{MaxEmailIncludeSizeMb: new(1)},
	} {
		err := checkMailSize(msg, channel)
		require.ErrorIs(t, err, ErrCreatingMailMessage)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	}
}

func TestMailSizeLimits(t *testing.T) {
	msg := mail.NewMsg()
	msg.SetBodyString(mail.TypeTextHTML, "body")
	channel := models.NotificationChannel{MaxEmailAttachmentSizeMb: new(1), MaxEmailIncludeSizeMb: new(2)}
	require.NoError(t, msg.AttachReader("a.txt", strings.NewReader(strings.Repeat("x", 500000))))
	require.NoError(t, msg.AttachReader("b.txt", strings.NewReader(strings.Repeat("x", 500000))))
	require.NoError(t, checkMailSize(msg, channel))
	channel.MaxEmailIncludeSizeMb = new(1)
	require.ErrorIs(t, checkMailSize(msg, channel), ErrMailTooLarge)
	require.NoError(t, msg.AttachReader("c.txt", strings.NewReader("x")))
	require.ErrorIs(t, checkMailSize(msg, channel), ErrAttachmentsTooLarge)
	require.NoError(t, checkMailSize(msg, models.NotificationChannel{}))
	for _, legacy := range []int{0, -1} {
		limits := models.NotificationChannel{MaxEmailAttachmentSizeMb: &legacy, MaxEmailIncludeSizeMb: &legacy}
		require.NoError(t, checkMailSize(msg, limits))
		limits.MaxEmailIncludeSizeMb = new(1)
		require.ErrorIs(t, checkMailSize(msg, limits), ErrMailTooLarge)
		limits.MaxEmailIncludeSizeMb = &legacy
		limits.MaxEmailAttachmentSizeMb = new(1)
		require.ErrorIs(t, checkMailSize(msg, limits), ErrAttachmentsTooLarge)
	}
	channel.Domain = new("localhost")
	channel.Port = new(1025)
	channel.SenderEmailAddress = new("sender@example.com")
	err := NewMailService().SendMail(t.Context(), channel, "recipient@example.com", "subject", strings.Repeat("x", 1000000))
	require.ErrorIs(t, err, ErrMailTooLarge)
}

func TestMailTLS(t *testing.T) {
	// Reuse the standard library's localhost certificate without disabling verification.
	fixture := httptest.NewTLSServer(nil)
	defer fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	for _, tc := range []struct {
		name      string
		port      int
		enforce   bool
		implicit  bool
		authReply string
	}{
		{"implicit TLS on custom port", 2465, true, true, "235 authenticated"},
		{"implicit TLS with Exchange LOGIN", 465, true, true, "235 authenticated"},
		{"mandatory STARTTLS with Exchange LOGIN", 587, true, false, "235 authenticated"},
		{"Exchange rejects LOGIN", 587, true, false, "535 authentication failed"},
		{"delayed SMTP greeting", 1587, true, false, ""},
		{"mandatory STARTTLS on custom port", 1025, true, false, ""},
		{"opportunistic STARTTLS", 25, false, false, ""},
		{"opportunistic STARTTLS with Exchange LOGIN", 587, false, false, "235 authenticated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer func() { require.NoError(t, listener.Close()) }()
			done := make(chan struct{})
			go func() {
				defer close(done)
				if tc.port == 1587 {
					// Simulate a greeting arriving just after the ClientHello.
					slow, err := listener.Accept()
					if err != nil {
						return
					}
					_ = slow.SetDeadline(time.Now().Add(4 * time.Second))
					_, _ = slow.Read(make([]byte, 8192))
					_, _ = fmt.Fprint(slow, "220 localhost\r\n")
					_ = slow.Close()
				}
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				if !tc.implicit {
					plain := textproto.NewConn(conn)
					_ = plain.PrintfLine("220 localhost")
					if line, _ := plain.ReadLine(); !strings.HasPrefix(line, "EHLO ") {
						return
					}
					_ = plain.PrintfLine("250-localhost\r\n250 STARTTLS")
					if line, _ := plain.ReadLine(); line != "STARTTLS" {
						return
					}
					_ = plain.PrintfLine("220 ready")
				}
				secure := textproto.NewConn(tls.Server(conn, fixture.TLS))
				if tc.implicit {
					_ = secure.PrintfLine("220 localhost")
				}
				if line, _ := secure.ReadLine(); !strings.HasPrefix(line, "EHLO ") {
					return
				}
				if tc.authReply == "" {
					_ = secure.PrintfLine("250 localhost")
				} else {
					_ = secure.PrintfLine("250-localhost\r\n250 AUTH GSSAPI NTLM LOGIN")
					for _, step := range []struct{ command, reply string }{
						{"AUTH LOGIN", "334 VXNlcm5hbWU6"},
						{"dXNlcg==", "334 UGFzc3dvcmQ6"},
						{"cGFzcw==", tc.authReply},
					} {
						line, err := secure.ReadLine()
						if err != nil || line != step.command {
							t.Errorf("unexpected Exchange LOGIN sequence at %s", step.reply)
							return
						}
						_ = secure.PrintfLine("%s", step.reply)
					}
					if strings.HasPrefix(tc.authReply, "535") {
						// go-mail cancels the failed AUTH exchange before quitting.
						if line, _ := secure.ReadLine(); line != "*" {
							t.Error("expected authentication cancellation")
							return
						}
						_ = secure.PrintfLine("501 canceled")
					}
				}
				if line, _ := secure.ReadLine(); line != "QUIT" {
					t.Error("expected QUIT without another authentication attempt")
					return
				}
				_ = secure.PrintfLine("221 bye")
			}()
			channel := models.NotificationChannel{
				Domain: new("127.0.0.1"), Port: &tc.port, IsTlsEnforced: &tc.enforce,
				IsAuthenticationRequired: new(tc.authReply != ""), Username: new("user"), Password: new("pass"),
			}
			client, err := (&mailService{rootCAs: roots}).createClient(channel)
			require.NoError(t, err)
			// Select the policy using the configured port, then dial the local test listener.
			require.NoError(t, mail.WithPort(listener.Addr().(*net.TCPAddr).Port)(client))
			session, err := dialSMTP(t.Context(), client, channel)
			if strings.HasPrefix(tc.authReply, "535") {
				require.Error(t, err)
				require.ErrorIs(t, err, ErrMailAuth)
				<-done
				return
			}
			require.NoError(t, err)
			require.NoError(t, client.CloseWithSMTPClient(session))
			<-done
		})
	}
}

func TestMailSenderCheck(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  error
	}{
		{"250 OK", nil},
		{"530 Authentication required", ErrMailAuthRequired},
		{"530 Must issue STARTTLS first", ErrMailTLS},
		{"553 Sender not authorized", ErrMailSenderRejected},
		{"invalid SMTP response", ErrMailSMTP},
	} {
		t.Run(tc.reply, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer func() { require.NoError(t, listener.Close()) }()
			commands := make(chan string, 3)
			go func() {
				defer close(commands)
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				server := textproto.NewConn(conn)
				_ = server.PrintfLine("220 localhost")
				for _, reply := range []string{"250 localhost", tc.reply, "221 bye"} {
					line, err := server.ReadLine()
					if err != nil {
						return
					}
					commands <- line
					_ = server.PrintfLine("%s", reply)
				}
			}()
			err = NewMailService().ConnectionCheck(t.Context(), models.NotificationChannel{
				Domain: new("127.0.0.1"), Port: new(listener.Addr().(*net.TCPAddr).Port),
				SenderEmailAddress: new("sender@example.com"), IsAuthenticationRequired: new(false),
				Username: new("stale"), Password: new("stale"),
			})
			require.ErrorIs(t, err, tc.want)
			require.True(t, strings.HasPrefix(<-commands, "EHLO "))
			require.Equal(t, "MAIL FROM:<sender@example.com>", <-commands)
			require.Equal(t, "QUIT", <-commands)
		})
	}
}

func TestTemporaryAuthenticationError(t *testing.T) {
	reply := &textproto.Error{Code: 454, Msg: "Temporary authentication failure"}
	require.ErrorIs(t, mailAuthError(reply), ErrMailAuthTemporary)
	require.ErrorIs(t, mailConnectionError(reply), ErrMailTLS)
}
