// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package smtpclient

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/textproto"
	"strings"

	"github.com/wneessen/go-mail"
)

var (
	ErrAuthRequired      = errors.New("SMTP authentication required")
	ErrAuthTemporary     = errors.New("SMTP authentication temporarily unavailable")
	ErrDisconnected      = errors.New("SMTP connection interrupted")
	ErrTemporary         = errors.New("SMTP service temporarily unavailable")
	ErrSenderRejected    = errors.New("SMTP sender rejected")
	ErrAuth              = errors.New("SMTP authentication failed")
	ErrAuthUnsupported   = errors.New("no compatible SMTP authentication method")
	ErrDNS               = errors.New("mail server hostname resolution failed")
	ErrTimeout           = errors.New("mail server connection timed out")
	ErrTLS               = errors.New("mail server TLS negotiation failed")
	ErrSMTP              = errors.New("SMTP handshake failed")
	ErrServerUnreachable = errors.New("mail server is unreachable")
)

func mailConnectionError(err error) error {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return ErrDNS
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return ErrTimeout
	}
	if e, ok := errors.AsType[*net.OpError](err); ok {
		if e.Op == "dial" {
			return ErrServerUnreachable
		}
		if e.Op == "read" || e.Op == "write" {
			return ErrDisconnected
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return ErrDisconnected
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return ErrTLS
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return ErrTLS
	}
	// SMTP status 454 indicates temporary TLS unavailability during STARTTLS.
	if e, ok := errors.AsType[*textproto.Error](err); ok && e.Code == 454 {
		return ErrTLS
	}
	if strings.HasPrefix(err.Error(), "STARTTLS mode set to:") ||
		strings.HasPrefix(err.Error(), "tls:") || strings.HasPrefix(err.Error(), "remote error: tls:") {
		return ErrTLS
	}
	return ErrSMTP
}

func senderError(err error) error {
	reply, ok := errors.AsType[*textproto.Error](err)
	if !ok {
		return errors.Join(err, mailConnectionError(err))
	}
	switch {
	case reply.Code >= 400 && reply.Code < 500:
		return errors.Join(err, ErrTemporary)
	case reply.Code == 530 && strings.Contains(strings.ToUpper(reply.Msg), "STARTTLS"):
		return errors.Join(err, ErrTLS)
	case reply.Code == 530:
		return errors.Join(err, ErrAuthRequired)
	default:
		return errors.Join(err, ErrSenderRejected)
	}
}

func mailAuthError(err error) error {
	// A transport timeout is not evidence that the relay rejected credentials.
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return errors.Join(err, ErrTimeout)
	}
	reply, ok := errors.AsType[*textproto.Error](err)
	if !ok {
		return errors.Join(err, mailConnectionError(err))
	}
	if reply.Code >= 400 && reply.Code < 500 {
		return errors.Join(err, ErrAuthTemporary)
	}
	if reply.Code == 538 || (reply.Code == 530 && strings.Contains(strings.ToUpper(reply.Msg), "STARTTLS")) {
		return errors.Join(err, ErrTLS)
	}
	return errors.Join(err, ErrAuth)
}

// IsPermanentRejection reports whether the relay rejected delivery with a 5xx status.
func IsPermanentRejection(err error) bool {
	send, ok := errors.AsType[*mail.SendError](err)
	return ok && send.ErrorCode() >= 500 && send.ErrorCode() < 600
}
