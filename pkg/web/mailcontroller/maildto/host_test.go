// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package maildto_test

import (
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
	"github.com/stretchr/testify/require"
)

func TestMailRequestsUseSMTPHostPolicy(t *testing.T) {
	const invalidHost = "Enter a valid hostname or IP address. Enter the port separately."
	for _, tc := range []struct {
		name, input, want, wantError string
	}{
		{"IPv6 with whitespace", " 2001:0DB8::10 ", "2001:db8::10", ""},
		{"legacy brackets", "[2001:0DB8::10]", "2001:db8::10", ""},
		{"malformed IPv6", "[::1", "", invalidHost},
		{"empty", "", "", "A mailhub is required."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, want := tc.input, tc.want
			save := maildto.MailNotificationChannelRequest{Domain: input, Port: 2525, ChannelName: "mail", SenderEmailAddress: "a@example.org"}
			check := maildto.CheckMailServerRequest{Domain: input, Port: 2525}
			entity := maildto.CheckMailServerEntityRequest{Domain: input, Port: 2525}
			update := maildto.UpdateMailChannelRequest{MailNotificationChannelRequest: save}
			update.Cleanup()
			save.Cleanup()
			check.Cleanup()
			entity.Cleanup()
			if tc.wantError != "" {
				require.Equal(t, tc.wantError, save.Validate()["domain"], "create")
				require.Equal(t, tc.wantError, update.Validate()["domain"], "update")
				require.Equal(t, tc.wantError, check.Validate()["domain"], "check new")
				require.Equal(t, tc.wantError, entity.Validate()["domain"], "check existing")
				return
			}
			require.Empty(t, update.Validate())
			require.Equal(t, want, *maildto.MapMailToNotificationChannel(update.MailNotificationChannelRequest).Domain)
			require.Empty(t, save.Validate())
			require.Empty(t, check.Validate())
			require.Empty(t, entity.Validate())
			channel := maildto.MapMailToNotificationChannel(save)
			require.Equal(t, want, *channel.Domain)
			require.Equal(t, want, *check.ToModel().Domain)
			require.Equal(t, want, *entity.ToModel().Domain)
			require.Equal(t, want, maildto.MapNotificationChannelToMail(channel).Domain)
		})
	}
}
