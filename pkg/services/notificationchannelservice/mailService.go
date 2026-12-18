// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"context"
	"errors"
	"strings"

	"github.com/greenbone/opensight-notification-service/pkg/helper"
	"github.com/greenbone/opensight-notification-service/pkg/helper/smtpclient"
	"github.com/greenbone/opensight-notification-service/pkg/models"
)

var (
	ErrMailAuthRequired      = smtpclient.ErrAuthRequired
	ErrMailAuthTemporary     = smtpclient.ErrAuthTemporary
	ErrMailDisconnected      = smtpclient.ErrDisconnected
	ErrMailTemporary         = smtpclient.ErrTemporary
	ErrMailSenderRejected    = smtpclient.ErrSenderRejected
	ErrMailAuth              = smtpclient.ErrAuth
	ErrMailAuthUnsupported   = smtpclient.ErrAuthUnsupported
	ErrMailTooLarge          = errors.New("email exceeds the configured size limit")
	ErrAttachmentsTooLarge   = errors.New("attachments exceed the configured size limit")
	ErrMailDNS               = smtpclient.ErrDNS
	ErrMailTimeout           = smtpclient.ErrTimeout
	ErrMailTLS               = smtpclient.ErrTLS
	ErrMailSMTP              = smtpclient.ErrSMTP
	ErrCreateMailClient      = errors.New("failed to create mail client")
	ErrMailServerUnreachable = smtpclient.ErrServerUnreachable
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

type mailService struct{}

func NewMailService() MailService { return &mailService{} }

func newSMTPClient(channel models.NotificationChannel) (*smtpclient.Client, error) {
	cfg := smtpclient.Config{
		Host:       helper.SafeDereference(channel.Domain),
		Port:       helper.SafeDereference(channel.Port),
		RequireTLS: helper.SafeDereference(channel.IsTlsEnforced),
	}
	if helper.SafeDereference(channel.IsAuthenticationRequired) {
		username, password := helper.SafeDereference(channel.Username), helper.SafeDereference(channel.Password)
		if strings.TrimSpace(username) == "" || strings.TrimSpace(password) == "" {
			return nil, ErrMailAuth
		}
		cfg.Credentials = &smtpclient.Credentials{Username: username, Password: password}
	}
	client, err := smtpclient.New(cfg)
	if err != nil {
		return nil, errors.Join(err, ErrCreateMailClient)
	}
	return client, nil
}

func (m *mailService) ConnectionCheck(ctx context.Context, channel models.NotificationChannel) error {
	client, err := newSMTPClient(channel)
	if err != nil {
		return err
	}
	return client.Check(ctx, helper.SafeDereference(channel.SenderEmailAddress))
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
	client, err := newSMTPClient(mailServer)
	if err != nil {
		return err
	}

	html := strings.ReplaceAll(body, "\n", "<br>")
	message, err := smtpclient.NewHTMLMessage(helper.SafeDereference(mailServer.SenderEmailAddress), receiver, subject, html)
	if err != nil {
		return errors.Join(err, ErrCreatingMailMessage)
	}
	if err := checkMailSize(message, mailServer); err != nil {
		return err
	}
	if err := client.Send(ctx, message); err != nil {
		return errors.Join(err, ErrSendingEmail)
	}
	return nil
}

type messageSizes interface {
	AttachmentSize() (int64, error)
	EncodedSize() (int64, error)
}

// The form uses decimal units (1 GB = 1000 MB). Count attachments before
// encoding and the entire MIME message after encoding. Legacy channels
// may store a non-positive value for an unset limit.
func checkMailSize(message messageSizes, channel models.NotificationChannel) error {
	const megabyte = 1_000_000
	if limit := channel.MaxEmailAttachmentSizeMb; limit != nil && *limit > 0 {
		total, err := message.AttachmentSize()
		if err != nil {
			return errors.Join(ErrCreatingMailMessage, err)
		}
		if total > int64(*limit)*megabyte {
			return ErrAttachmentsTooLarge
		}
	}
	if limit := channel.MaxEmailIncludeSizeMb; limit != nil && *limit > 0 {
		size, err := message.EncodedSize()
		if err != nil {
			return errors.Join(ErrCreatingMailMessage, err)
		}
		if size > int64(*limit)*megabyte {
			return ErrMailTooLarge
		}
	}
	return nil
}

// IsPermanentMailError identifies failures that retrying the same message cannot resolve.
func IsPermanentMailError(err error) bool {
	return smtpclient.IsPermanentRejection(err) || errors.Is(err, ErrMailTooLarge) || errors.Is(err, ErrAttachmentsTooLarge) ||
		errors.Is(err, ErrMailAuth) || errors.Is(err, ErrMailAuthUnsupported) ||
		errors.Is(err, ErrCreatingMailMessage) || errors.Is(err, ErrCreateMailClient)
}
