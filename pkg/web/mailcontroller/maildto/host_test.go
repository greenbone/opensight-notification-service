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
	for input, want := range map[string]string{
		" 2001:0DB8::10 ": "2001:db8::10",
		"[2001:0DB8::10]": "2001:db8::10",
		"[::1":            "",
	} {
		t.Run(input, func(t *testing.T) {
			save := maildto.MailNotificationChannelRequest{Domain: input, Port: 2525, ChannelName: "mail", SenderEmailAddress: "a@example.org"}
			check := maildto.CheckMailServerRequest{Domain: input, Port: 2525}
			entity := maildto.CheckMailServerEntityRequest{Domain: input, Port: 2525}
			update := maildto.UpdateMailChannelRequest{MailNotificationChannelRequest: save}
			update.Cleanup()
			save.Cleanup()
			check.Cleanup()
			entity.Cleanup()
			if want == "" {
				require.Contains(t, update.Validate(), "domain")
				require.Contains(t, save.Validate(), "domain")
				require.Contains(t, check.Validate(), "domain")
				require.Contains(t, entity.Validate(), "domain")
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
