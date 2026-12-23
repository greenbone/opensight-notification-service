// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"io"
	"net/http"
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/web/teamscontroller/teamsdto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendTeamsMessage(t *testing.T) {
	var gotMethod, gotURL string
	var gotBody []byte

	svc := NewTeamsService(&http.Client{
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			gotMethod = r.Method
			gotURL = r.URL.String()
			defer func() { assert.NoError(t, r.Body.Close()) }()
			var err error
			gotBody, err = io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       http.NoBody,
				Header:     make(http.Header),
			}, nil
		})},
	)

	webhook := "https://example.com/workflows/01fa130f2e134641b2cf39d8a710a002"
	err := svc.SendMessage(webhook, "test message")
	require.NoError(t, err)

	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, webhook, gotURL)
	assert.JSONEq(t, teamsCard, string(gotBody))
}

const teamsText = `{"text":"test message"}`
const teamsCard = `{
 "type":"message",
 "attachments":[{
   "contentType":"application/vnd.microsoft.card.adaptive",
   "content":{
     "$schema":"http://adaptivecards.io/schemas/adaptive-card.json",
     "type":"AdaptiveCard",
     "version":"1.2",
     "body":[{"type":"TextBlock","text":"test message","wrap":true}]
   }
 }]
}`

func TestTeamsDestination(t *testing.T) {
	const hook = "https://[2001:db8::10]:443/workflows/Abc123?key=value"
	save := teamsdto.TeamsNotificationChannelRequest{ChannelName: "chat", WebhookUrl: " " + hook + " "}
	check := teamsdto.TeamsNotificationChannelCheckRequest{WebhookUrl: save.WebhookUrl}
	save.Cleanup()
	check.Cleanup()
	require.Empty(t, save.Validate())
	require.Empty(t, check.Validate())
	require.Equal(t, hook, check.WebhookUrl)
	stored := teamsdto.MapTeamsToNotificationChannel(save)
	require.NotNil(t, stored.WebhookUrl)
	require.Equal(t, hook, *stored.WebhookUrl)
	require.Equal(t, hook, teamsdto.MapNotificationChannelToTeams(stored).WebhookUrl)
}

func TestIPv6TeamsDelivery(t *testing.T) {
	const host = "[::1]"
	for _, tc := range []struct{ uri, wantJSON string }{
		{"/webhook/Abc123", teamsText},
		{"/webhook/Abc123?key=value", teamsCard},
	} {
		t.Run(tc.uri, func(t *testing.T) {
			client := newIPv6WebhookClient(t, host, tc.uri, tc.wantJSON)
			require.NoError(t, NewTeamsService(client).SendMessage("https://"+host+tc.uri, "test message"))
		})
	}
}

func TestTeamsInvalidIPLiteral(t *testing.T) {
	svc := NewTeamsService(&http.Client{
		Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected request for invalid IP literal")
			return nil, nil
		}),
	})
	const hook = "https://[::1/webhook/Abc123"
	save := teamsdto.TeamsNotificationChannelRequest{ChannelName: "chat", WebhookUrl: hook}
	check := teamsdto.TeamsNotificationChannelCheckRequest{WebhookUrl: hook}
	save.Cleanup()
	check.Cleanup()
	require.Contains(t, save.Validate(), "webhookUrl")
	require.Contains(t, check.Validate(), "webhookUrl")
	require.ErrorContains(t, svc.SendMessage(hook, "test message"), "failed to validate teams webhook url")
}
