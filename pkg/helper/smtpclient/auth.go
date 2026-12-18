// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package smtpclient

import (
	"crypto/tls"
	"slices"
	"strings"

	"github.com/wneessen/go-mail"
	"github.com/wneessen/go-mail/smtp"
)

// Credentials enables SMTP authentication when supplied in Config.
type Credentials struct {
	Username, Password string
}

// Keep go-mail's SCRAM preference. On encrypted sessions prefer PLAIN and
// LOGIN over NTLM when no NT domain is configured.
func smtpAuth(advertised string, state tls.ConnectionState, host string, credentials Credentials) smtp.Auth {
	methods := strings.Fields(strings.ToUpper(advertised))
	offers := func(method mail.SMTPAuthType) bool { return slices.Contains(methods, string(method)) }
	user, password := credentials.Username, credentials.Password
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
		return smtp.PlainAuth("", user, password, host, false)
	case state.HandshakeComplete && offers(mail.SMTPAuthLogin):
		return smtp.LoginAuth(user, password, host, false)
	case offers(mail.SMTPAuthNTLM):
		return smtp.NTLMAuth(user, password, "")
	case offers(mail.SMTPAuthCramMD5):
		return smtp.CRAMMD5Auth(user, password)
	default:
		return nil
	}
}
