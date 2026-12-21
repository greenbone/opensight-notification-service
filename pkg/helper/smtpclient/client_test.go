// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package smtpclient

import (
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

	"github.com/stretchr/testify/require"
	"github.com/wneessen/go-mail"
	"github.com/wneessen/go-mail/smtp"
)

func TestSMTPAuthSelection(t *testing.T) {
	const host = "smtp.example.test"
	credentials := Credentials{Username: "user", Password: "pass"}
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
			auth := smtpAuth(tc.advertised, tls.ConnectionState{HandshakeComplete: tc.encrypted}, host, credentials)
			if tc.want == "" {
				require.Nil(t, auth)
				return
			}
			require.NotNil(t, auth)
			method, _, err := auth.Start(&smtp.ServerInfo{Name: host, TLS: tc.encrypted, Auth: strings.Fields(tc.advertised)})
			require.NoError(t, err)
			require.Equal(t, tc.want, method)
		})
	}
}

func TestMailConnectionError(t *testing.T) {
	require.ErrorIs(t, mailConnectionError(tls.RecordHeaderError{Msg: "unexpected plaintext"}), ErrTLS)
	require.ErrorIs(t, mailConnectionError(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}), ErrTLS)
	require.ErrorIs(t, mailConnectionError(errors.New("remote error: tls: handshake failure")), ErrTLS)
	require.ErrorIs(t, mailConnectionError(&net.OpError{Op: "dial", Err: &net.DNSError{}}), ErrDNS)
	require.ErrorIs(t, mailConnectionError(&net.OpError{Op: "dial", Err: context.DeadlineExceeded}), ErrTimeout)
	require.ErrorIs(t, mailConnectionError(&net.OpError{Op: "dial", Err: net.ErrClosed}), ErrServerUnreachable)
}

func TestMailTLS(t *testing.T) {
	// Reuse the standard library's localhost certificate without disabling verification.
	fixture := httptest.NewTLSServer(nil)
	t.Cleanup(fixture.Close)
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	for _, tc := range []struct {
		name      string
		host      string
		port      int
		authReply string
		deliver   bool
		implicit  bool
		delayed   bool
		untrusted bool
	}{
		{name: "IPv6 STARTTLS check", host: "::1", authReply: "235 authenticated"},
		{name: "IPv6 implicit TLS check", host: "::1", implicit: true, authReply: "235 authenticated"},
		{name: "IPv6 STARTTLS delivery", host: "::1", deliver: true, authReply: "235 authenticated"},
		{name: "IPv6 implicit TLS delivery", host: "::1", deliver: true, implicit: true, authReply: "235 authenticated"},
		{name: "legacy IPv6 STARTTLS delivery", host: "[0:0:0:0:0:0:0:1]", deliver: true, authReply: "235 authenticated"},
		{name: "legacy IPv6 implicit TLS check", host: "[::1]", implicit: true, authReply: "235 authenticated"},
		{name: "untrusted IPv6 STARTTLS", host: "::1", untrusted: true},
		{name: "authenticated STARTTLS delivery", authReply: "235 authenticated", deliver: true},
		{name: "STARTTLS on port 465", port: 465, authReply: "235 authenticated"},
		{name: "mandatory STARTTLS with Exchange LOGIN", port: 587, authReply: "235 authenticated"},
		{name: "Exchange rejects LOGIN", port: 587, authReply: "535 authentication failed"},
		{name: "mandatory STARTTLS on custom port", port: 1025},
		{name: "STARTTLS on port 25", port: 25},
		{name: "implicit TLS on port 465", port: 465, authReply: "235 authenticated", implicit: true},
		{name: "implicit TLS on custom port", port: 2465, implicit: true},
		{name: "authenticated implicit TLS delivery", authReply: "235 authenticated", deliver: true, implicit: true},
		{name: "delayed greeting requires STARTTLS on reconnect", port: 587, delayed: true},
		{name: "untrusted implicit TLS", port: 465, implicit: true, untrusted: true},
		{name: "untrusted STARTTLS", port: 587, untrusted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			address := "127.0.0.1:0"
			if tc.host != "" {
				address = "[::1]:0"
			}
			listener, err := net.Listen("tcp", address)
			require.NoError(t, err)
			defer func() { require.NoError(t, listener.Close()) }()
			done := make(chan struct{})
			go func() {
				defer close(done)
				if tc.delayed {
					// Simulate a greeting arriving just after the client starts TLS.
					first, err := listener.Accept()
					if err != nil {
						return
					}
					defer func() { _ = first.Close() }()
					_ = first.SetDeadline(time.Now().Add(5 * time.Second))
					var header [5]byte
					if _, err = io.ReadFull(first, header[:]); err != nil || header[0] != 22 {
						t.Error("expected TLS ClientHello before delayed greeting")
						return
					}
					_, _ = io.WriteString(first, "220 localhost\r\n")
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
				if tc.deliver {
					for _, expected := range []string{"NOOP", "MAIL FROM:<from@example.com>", "RCPT TO:<to@example.com>", "DATA", "NOOP", "RSET"} {
						line, err := secure.ReadLine()
						if err != nil || line != expected {
							t.Errorf("want %q over TLS, got %q (%v)", expected, line, err)
							return
						}
						if line == "DATA" {
							_ = secure.PrintfLine("354 send message")
							body, err := secure.ReadDotBytes()
							if err != nil || !strings.Contains(string(body), "encrypted body") {
								t.Error("missing encrypted body")
								return
							}
						}
						_ = secure.PrintfLine("250 OK")
					}
				}
				if line, _ := secure.ReadLine(); line != "QUIT" {
					t.Error("expected QUIT without another authentication attempt")
					return
				}
				_ = secure.PrintfLine("221 bye")
			}()
			cfg := Config{Host: "127.0.0.1", Port: tc.port, RequireTLS: true, RootCAs: roots}
			if tc.authReply != "" {
				cfg.Credentials = &Credentials{Username: "user", Password: "pass"}
			}
			if tc.untrusted {
				cfg.RootCAs = x509.NewCertPool()
			}
			if tc.host != "" {
				cfg.Host = tc.host
			}
			if tc.deliver || tc.host != "" {
				cfg.Port = listener.Addr().(*net.TCPAddr).Port
			}
			client, err := New(cfg)
			require.NoError(t, err)
			if tc.deliver {
				message, err := NewHTMLMessage("from@example.com", "to@example.com", "test", "encrypted body")
				require.NoError(t, err)
				require.NoError(t, client.Send(t.Context(), message))
				<-done
				return
			}
			// Configure the requested port, then redirect the transport to the local listener.
			if tc.host == "" {
				require.NoError(t, mail.WithPort(listener.Addr().(*net.TCPAddr).Port)(client.transport))
			}
			err = client.Check(t.Context(), "")
			if tc.untrusted {
				require.ErrorIs(t, err, ErrTLS)
				require.ErrorAs(t, err, new(*tls.CertificateVerificationError))
				<-done
				return
			}
			if strings.HasPrefix(tc.authReply, "535") {
				require.Error(t, err)
				require.ErrorIs(t, err, ErrAuth)
				<-done
				return
			}
			require.NoError(t, err)
			<-done
		})
	}
}

func TestTemporaryAuthenticationError(t *testing.T) {
	timeout := &net.OpError{Op: "read", Err: context.DeadlineExceeded}
	for _, cause := range []error{timeout, errors.Join(timeout, &textproto.Error{Code: 535})} {
		err := mailAuthError(cause)
		require.Same(t, ErrTimeout, err)
		require.NotErrorIs(t, err, ErrAuth)
		require.False(t, IsPermanentRejection(err))
	}
	require.Same(t, ErrTLS, mailAuthError(&textproto.Error{Code: 538}))
	require.Same(t, ErrAuth, mailAuthError(&textproto.Error{Code: 535, Msg: "private details"}))
	require.Same(t, ErrSMTP, mailAuthError(errors.New("malformed private reply")))
	reply := &textproto.Error{Code: 454, Msg: "Temporary authentication failure"}
	require.Same(t, ErrAuthTemporary, mailAuthError(reply))
	require.ErrorIs(t, mailConnectionError(reply), ErrTLS)
}

func TestInvalidPort(t *testing.T) {
	_, err := New(Config{Host: "localhost", Port: 65536})
	require.ErrorIs(t, err, mail.ErrInvalidPort)
}

func TestInvalidIPv6Host(t *testing.T) {
	_, err := New(Config{Host: "[[::1]]", Port: 2525})
	require.Error(t, err)
}
