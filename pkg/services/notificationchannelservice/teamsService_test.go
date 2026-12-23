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

	svc := NewTeamsService(&http.Client{
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			gotMethod = r.Method
			gotURL = r.URL.String()
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       http.NoBody,
				Header:     make(http.Header),
			}, nil
		})},
	)

	webhook := "https://example.com:443/workflows/01fa130f2e134641b2cf39d8a710a002"
	err := svc.SendMessage(webhook, "test message")
	require.NoError(t, err)

	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, webhook, gotURL)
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
	for _, hook := range []string{
		"https://chat.example.org/webhook/Abc123",
		"https://192.0.2.1/webhook/Abc123",
		"https://[2001:0DB8::10]/webhook/Abc123",
		"https://[::ffff:192.0.2.1]/webhook/Abc123",
		"https://[2001:0DB8:0000:0000:0000:0000:0000:0010]/webhook/Abc123",
		"https://[2001:db8::10]/workflows/Abc123",
		"https://[2001:db8::10]:443/workflows/Abc123?key=value",
	} {
		save := teamsdto.TeamsNotificationChannelRequest{ChannelName: "chat", WebhookUrl: " " + hook + " "}
		check := teamsdto.TeamsNotificationChannelCheckRequest{WebhookUrl: save.WebhookUrl}
		save.Cleanup()
		check.Cleanup()
		require.Empty(t, save.Validate(), hook)
		require.Empty(t, check.Validate(), hook)
		require.Equal(t, hook, check.WebhookUrl)
		stored := teamsdto.MapTeamsToNotificationChannel(save)
		require.Equal(t, hook, *stored.WebhookUrl)
		require.Equal(t, hook, teamsdto.MapNotificationChannelToTeams(stored).WebhookUrl)
	}
}

func TestIPv6TeamsDelivery(t *testing.T) {
	const host = "[::1]"
	for _, tc := range []struct{ uri, wantJSON string }{
		{"/webhook/Abc123", teamsText},
		{"/workflows/Abc123?key=value", teamsCard},
	} {
		t.Run(tc.uri, func(t *testing.T) {
			client := newIPv6WebhookClient(t, host, tc.uri, tc.wantJSON)
			require.NoError(t, NewTeamsService(client).SendMessage("https://"+host+tc.uri, "test message"))
		})
	}
}

func TestTeamsWebhookPayload(t *testing.T) {
	for _, tc := range []struct {
		webhook  string
		wantJSON string
	}{
		{"https://example.com/webhook/Abc123", teamsText},
		{"https://192.0.2.1/webhook/Abc123", teamsText},
		{"https://[2001:0DB8::10]/webhook/Abc123", teamsText},
		{"https://[::ffff:192.0.2.1]/webhook/Abc123", teamsText},
		{"https://[::1]/workflows/Abc123", teamsCard},
		{"https://[::1]:443/webhook/Abc123", teamsCard},
		{"https://[::1]/webhook/Abc123?key=value", teamsCard},
		{"https://[fe80::1%25lo]/webhook/Abc123", teamsCard},
	} {
		t.Run(tc.webhook, func(t *testing.T) {
			var payload []byte
			svc := NewTeamsService(&http.Client{
				Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					defer func() { assert.NoError(t, r.Body.Close()) }()
					assert.Equal(t, tc.webhook, r.URL.String())
					var err error
					payload, err = io.ReadAll(r.Body)
					if err != nil {
						return nil, err
					}
					return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
				}),
			})
			require.NoError(t, svc.SendMessage(tc.webhook, "test message"))
			assert.JSONEq(t, tc.wantJSON, string(payload))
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
	for _, host := range []string{"[:::1]", "[192.0.2.1]", "[::1", "::1"} {
		hook := "https://" + host + "/webhook/Abc123"
		save := teamsdto.TeamsNotificationChannelRequest{ChannelName: "chat", WebhookUrl: hook}
		check := teamsdto.TeamsNotificationChannelCheckRequest{WebhookUrl: hook}
		save.Cleanup()
		check.Cleanup()
		require.Contains(t, save.Validate(), "webhookUrl", hook)
		require.Contains(t, check.Validate(), "webhookUrl", hook)
		require.Error(t, svc.SendMessage(hook, "test message"), hook)
	}
}
