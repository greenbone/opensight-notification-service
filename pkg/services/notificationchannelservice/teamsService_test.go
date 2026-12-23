// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"encoding/json"
	"net/http"
	"testing"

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

func TestTeamsWebhookPayload(t *testing.T) {
	for _, tc := range []struct {
		webhook string
		legacy  bool
	}{
		{"https://example.com/webhook/Abc123", true},
		{"https://192.0.2.1/webhook/Abc123", true},
		{"https://[2001:0DB8::10]/webhook/Abc123", true},
		{"https://[::ffff:192.0.2.1]/webhook/Abc123", true},
		{"https://[::1]/workflows/Abc123", false},
		{"https://[::1]:443/webhook/Abc123", false},
		{"https://[::1]/webhook/Abc123?key=value", false},
		{"https://[fe80::1%25lo]/webhook/Abc123", false},
	} {
		t.Run(tc.webhook, func(t *testing.T) {
			var payload map[string]any
			svc := NewTeamsService(&http.Client{
				Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					defer r.Body.Close()
					assert.Equal(t, tc.webhook, r.URL.String())
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						return nil, err
					}
					return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
				}),
			})
			require.NoError(t, svc.SendMessage(tc.webhook, "test message"))
			if tc.legacy {
				assert.Equal(t, map[string]any{"text": "test message"}, payload)
			} else {
				assert.Equal(t, "message", payload["type"])
				assert.NotEmpty(t, payload["attachments"])
			}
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
	for _, host := range []string{"[:::1]", "[192.0.2.1]"} {
		require.Error(t, svc.SendMessage("https://"+host+"/webhook/Abc123", "test message"))
	}
}
