// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package maildto

import (
	"math"
	"strconv"
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/translation"
	"github.com/stretchr/testify/require"
)

func TestMailPortValidation(t *testing.T) {
	for port, want := range map[int]string{
		-1: translation.InvalidMailPort, 0: translation.PortIsRequired, 1: "", 1025: "", 65535: "", 65536: translation.InvalidMailPort,
	} {
		require.Equal(t, want, CheckMailServerRequest{Port: port}.Validate()["port"], "new check port %d", port)
		require.Equal(t, want, CheckMailServerEntityRequest{Port: port}.Validate()["port"], "saved check port %d", port)
		require.Equal(t, want, MailNotificationChannelRequest{Port: port}.Validate()["port"], "save port %d", port)
	}
}

func TestMailCredentialValidation(t *testing.T) {
	edit := CheckMailServerEntityRequest{Domain: "localhost", Port: 1025, Username: "user", IsAuthenticationRequired: true}
	require.Empty(t, edit.Validate())
	require.Nil(t, edit.ToModel().Password)
	edit.Password = new("")
	edit.Cleanup()
	require.Nil(t, edit.ToModel().Password)
	for _, blank := range []string{"", "   "} {
		edit.Password = &blank
		require.Equal(t, translation.PasswordIsRequired, edit.Validate()["password"])
		create := CheckMailServerRequest{IsAuthenticationRequired: true, Username: blank, Password: blank}
		require.Equal(t, translation.UsernameIsRequired, create.Validate()["username"])
		require.Equal(t, translation.PasswordIsRequired, create.Validate()["password"])
		save := MailNotificationChannelRequest{IsAuthenticationRequired: true, Username: &blank, Password: &blank}
		require.Equal(t, translation.UsernameIsRequired, save.Validate()["username"])
		require.Equal(t, translation.PasswordIsRequired, save.Validate()["password"])
	}
}

func TestMailRequestCleanupAndLimits(t *testing.T) {
	request := MailNotificationChannelRequest{
		Domain: " localhost ", Port: 1025, ChannelName: " mail ", SenderEmailAddress: " sender@example.com ",
		Username: new("stale"), Password: new("stale"), MaxEmailAttachmentSizeMb: new(0), MaxEmailIncludeSizeMb: new(-1),
	}
	request.Cleanup()
	require.Nil(t, request.Username)
	require.Nil(t, request.Password)
	require.Equal(t, "localhost", request.Domain)
	require.Equal(t, "sender@example.com", request.SenderEmailAddress)
	errs := request.Validate()
	require.Equal(t, translation.InvalidMailSize, errs["maxEmailAttachmentSizeMb"])
	require.Equal(t, translation.InvalidMailSize, errs["maxEmailIncludeSizeMb"])
	request.MaxEmailAttachmentSizeMb = nil
	request.MaxEmailIncludeSizeMb = new(1000)
	require.Empty(t, request.Validate())
}

func TestConnectionChecksForwardSender(t *testing.T) {
	const sender = "sender@example.com"
	create := CheckMailServerRequest{SenderEmailAddress: sender}
	edit := CheckMailServerEntityRequest{SenderEmailAddress: sender}
	require.Equal(t, sender, *create.ToModel().SenderEmailAddress)
	require.Equal(t, sender, *edit.ToModel().SenderEmailAddress)
}

func TestMailSizeInt32Boundary(t *testing.T) {
	request := MailNotificationChannelRequest{Domain: "localhost", Port: 25, ChannelName: "mail", SenderEmailAddress: "sender@example.com",
		MaxEmailIncludeSizeMb: new(math.MaxInt32), MaxEmailAttachmentSizeMb: new(math.MaxInt32)}
	require.Empty(t, request.Validate())
	if strconv.IntSize > 32 {
		limit := math.MaxInt32
		limit++
		request.MaxEmailIncludeSizeMb = &limit
		request.MaxEmailAttachmentSizeMb = &limit
		require.Equal(t, translation.InvalidMailSize, request.Validate()["maxEmailIncludeSizeMb"])
		require.Equal(t, translation.InvalidMailSize, request.Validate()["maxEmailAttachmentSizeMb"])
	}
}
