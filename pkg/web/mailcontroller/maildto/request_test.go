// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package maildto

import (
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
