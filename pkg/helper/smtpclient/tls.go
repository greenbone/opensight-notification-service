// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package smtpclient

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"time"

	"github.com/wneessen/go-mail"
)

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
