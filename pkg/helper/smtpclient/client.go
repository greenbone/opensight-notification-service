// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package smtpclient handles SMTP sessions, transport security and MIME messages.
package smtpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"time"

	"github.com/greenbone/opensight-notification-service/pkg/policy"
	"github.com/wneessen/go-mail"
	"github.com/wneessen/go-mail/smtp"
)

// Config describes one SMTP endpoint. A nil Credentials field skips AUTH.
type Config struct {
	Host        string
	Port        int
	RequireTLS  bool
	Credentials *Credentials
	RootCAs     *x509.CertPool
}

// Client opens a new SMTP session for each Check or Send.
type Client struct {
	transport   *mail.Client
	host        string
	tlsConfig   *tls.Config
	credentials *Credentials
}

// New configures a client without connecting. RequireTLS selects implicit TLS
// or mandatory STARTTLS. With RequireTLS off, the connection stays plaintext.
func New(cfg Config) (*Client, error) {
	host, err := policy.SMTPHost(cfg.Host)
	if err != nil {
		return nil, err
	}
	cfg.Host = host
	c := &Client{host: cfg.Host}
	if cfg.Credentials != nil {
		credentials := *cfg.Credentials
		c.credentials = &credentials
	}
	options := []mail.Option{
		mail.WithPort(cfg.Port),
		mail.WithTimeout(5 * time.Second),
		// dial handles STARTTLS only when the connection isn't already encrypted.
		mail.WithTLSPolicy(mail.NoTLS),
	}
	if cfg.RequireTLS {
		c.tlsConfig = &tls.Config{ServerName: cfg.Host, MinVersion: mail.DefaultTLSMinVersion, RootCAs: cfg.RootCAs}
		options = append(options, mail.WithDialContextFunc(detectSMTPTransport(c.tlsConfig)))
	}
	transport, err := mail.NewClient(cfg.Host, options...)
	if err != nil {
		return nil, err
	}
	c.transport = transport
	return c, nil
}

// Send submits a prepared message through the configured SMTP endpoint.
func (c *Client) Send(ctx context.Context, message *Message) error {
	session, err := c.dial(ctx)
	if err != nil {
		return err
	}
	sendErr := c.transport.SendWithSMTPClient(session, message.msg)
	return errors.Join(sendErr, c.transport.CloseWithSMTPClient(session))
}

// Check verifies session setup and optionally probes MAIL FROM without submitting a message.
func (c *Client) Check(ctx context.Context, sender string) error {
	smtpClient, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = smtpClient.Quit() }()

	if sender == "" {
		return nil
	}
	msg := mail.NewMsg()
	if err := msg.From(sender); err != nil {
		return ErrSenderRejected
	}
	address, err := msg.GetSender(false)
	if err != nil {
		return ErrSenderRejected
	}
	if err := smtpClient.Mail(address); err != nil {
		return senderError(err)
	}
	return nil
}

// Authenticate only after EHLO and any required TLS negotiation.
func (c *Client) dial(ctx context.Context) (*smtp.Client, error) {
	session, err := c.transport.DialToSMTPClientWithContext(ctx)
	if err != nil {
		return nil, errors.Join(err, mailConnectionError(err))
	}
	state, _ := session.TLSConnectionState()
	if c.tlsConfig != nil && !state.HandshakeComplete {
		if ok, _ := session.Extension("STARTTLS"); !ok {
			_ = session.Close()
			return nil, ErrTLS
		}
		if err := session.StartTLS(c.tlsConfig); err != nil {
			_ = session.Close()
			return nil, errors.Join(err, ErrTLS)
		}
		state, _ = session.TLSConnectionState()
		if !state.HandshakeComplete {
			_ = session.Close()
			return nil, ErrTLS
		}
	}
	if c.credentials == nil {
		return session, nil
	}

	_, advertised := session.Extension("AUTH")
	auth := smtpAuth(advertised, state, c.host, *c.credentials)
	if auth == nil {
		_ = c.transport.CloseWithSMTPClient(session)
		return nil, ErrAuthUnsupported
	}
	if err := session.Auth(auth); err != nil {
		_ = session.Close()
		return nil, mailAuthError(err)
	}
	return session, nil
}
