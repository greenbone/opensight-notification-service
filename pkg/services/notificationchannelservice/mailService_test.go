// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/stretchr/testify/require"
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
		{"TLS off ignores STARTTLS", false, "220 localhost", "250-localhost\r\n250 STARTTLS", "", false, nil},
		{"advertised STARTTLS rejected", true, "220 localhost", "250-localhost\r\n250 STARTTLS", "", false, ErrMailTLS},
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

func TestMailDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, username, password string
		recipient                string
		want                     error
	}{
		{"disconnect during AUTH", "disconnect", "pass", "", ErrMailDisconnected},
		{"STARTTLS required after AUTH", "user", "pass", "", ErrMailTLS},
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
						_ = server.PrintfLine("250-localhost\r\n250-STARTTLS\r\n250 AUTH CRAM-MD5")
					case line == "AUTH CRAM-MD5":
						if tc.username == "disconnect" {
							return
						}
						_ = server.PrintfLine("334 dGVzdA==")
						response, _ := server.ReadLine()
						// CRAM-MD5 response for user/pass and the challenge "test".
						if response != "dXNlciAxYjk5YjI1MjNkYTFjN2U4ZTI4YTI4MDIxZjk4MTA5ZQ==" {
							_ = server.PrintfLine("535 authentication failed for private-user")
						} else {
							_ = server.PrintfLine("235 authenticated")
						}
					case strings.HasPrefix(line, "MAIL FROM:") && tc.want == ErrMailTLS:
						_ = server.PrintfLine("530 Must issue STARTTLS first")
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
				SenderEmailAddress: new("sender@example.com"), IsAuthenticationRequired: new(true), IsTlsEnforced: new(false),
				Username: &tc.username, Password: &tc.password, MaxEmailIncludeSizeMb: new(1),
			}
			if tc.recipient == "" {
				err = NewMailService().ConnectionCheck(t.Context(), channel)
			} else {
				err = NewMailService().SendMail(t.Context(), channel, tc.recipient, "Test subject", "test body")
			}
			require.ErrorIs(t, err, tc.want)
			if tc.want == ErrMailAuth {
				require.NotContains(t, err.Error(), "private-user")
			}
			if tc.want != nil && tc.recipient != "" {
				require.ErrorIs(t, err, ErrSendingEmail)
				require.True(t, IsPermanentMailError(err))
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
}

type testMessageSizes struct {
	attachments, encoded int64
	err                  error
}

func (s testMessageSizes) AttachmentSize() (int64, error) { return s.attachments, s.err }
func (s testMessageSizes) EncodedSize() (int64, error)    { return s.encoded, s.err }

func TestMailSizeReadFailure(t *testing.T) {
	msg := testMessageSizes{err: io.ErrUnexpectedEOF}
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
	msg := testMessageSizes{attachments: 1000000, encoded: 1500000}
	channel := models.NotificationChannel{MaxEmailAttachmentSizeMb: new(1), MaxEmailIncludeSizeMb: new(2)}
	require.NoError(t, checkMailSize(msg, channel))
	channel.MaxEmailIncludeSizeMb = new(1)
	require.ErrorIs(t, checkMailSize(msg, channel), ErrMailTooLarge)
	msg.attachments++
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

func TestMailSenderCheck(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  error
	}{
		{"250 OK", nil},
		{"530 Authentication required", ErrMailAuthRequired},
		{"530 Must issue STARTTLS first", ErrMailTLS},
		{"421 Service not available, closing transmission channel", ErrMailTemporary},
		{"451 Try later", ErrMailTemporary},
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
					if strings.HasPrefix(reply, "421 ") {
						return // The relay closes the session without waiting for QUIT.
					}
				}
			}()
			err = NewMailService().ConnectionCheck(t.Context(), models.NotificationChannel{
				Domain: new("127.0.0.1"), Port: new(listener.Addr().(*net.TCPAddr).Port),
				SenderEmailAddress: new("\"sender name\"@example.com"), IsAuthenticationRequired: new(false),
				Username: new("stale"), Password: new("stale"),
			})
			require.ErrorIs(t, err, tc.want)
			require.True(t, strings.HasPrefix(<-commands, "EHLO "))
			require.Equal(t, "MAIL FROM:<\"sender name\"@example.com>", <-commands)
			if strings.HasPrefix(tc.reply, "421 ") {
				require.NotErrorIs(t, err, ErrMailSenderRejected)
				require.False(t, IsPermanentMailError(err))
				return
			}
			require.Equal(t, "QUIT", <-commands)
		})
	}
}
