// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package policy_test

import (
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/policy"
	"github.com/stretchr/testify/require"
)

func TestIsTeamsOldWebhookUrl(t *testing.T) {
	for _, tc := range []struct {
		name, webhook string
		legacy        bool
		wantError     bool
	}{
		{name: "DNS", webhook: "https://chat.example.org/webhook/Abc123", legacy: true},
		{name: "IPv4", webhook: "https://192.0.2.1/webhook/Abc123", legacy: true},
		{name: "IPv6", webhook: "https://[2001:0DB8::10]/webhook/Abc123", legacy: true},
		{name: "IPv4 mapped", webhook: "https://[::ffff:192.0.2.1]/webhook/Abc123", legacy: true},
		{name: "expanded IPv6", webhook: "https://[2001:0DB8:0000:0000:0000:0000:0000:0010]/webhook/Abc123", legacy: true},
		{name: "workflow", webhook: "https://[::1]/workflows/Abc123"},
		{name: "explicit port", webhook: "https://[::1]:443/webhook/Abc123"},
		{name: "query", webhook: "https://[::1]/webhook/Abc123?key=value"},
		{name: "zone", webhook: "https://[fe80::1%25lo]/webhook/Abc123"},
		{name: "malformed IPv6", webhook: "https://[:::1]/webhook/Abc123", wantError: true},
		{name: "missing closing bracket", webhook: "https://[::1/webhook/Abc123", wantError: true},
		{name: "unbracketed IPv6", webhook: "https://::1/webhook/Abc123", wantError: true},
		{name: "bracketed IPv4", webhook: "https://[192.0.2.1]/webhook/Abc123", wantError: true},
		{name: "empty", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			legacy, err := policy.IsTeamsOldWebhookUrl(tc.webhook)
			if tc.wantError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.legacy, legacy)
		})
	}
}

func TestMattermostWebhookUrlPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, webhook string
		valid         bool
	}{
		{name: "DNS", webhook: "https://chat.example.org/hooks/Abc123", valid: true},
		{name: "IPv4", webhook: "https://192.0.2.1/hooks/Abc123", valid: true},
		{name: "IPv6", webhook: "https://[2001:0DB8::10]/hooks/Abc123", valid: true},
		{name: "IPv4 mapped", webhook: "https://[::ffff:192.0.2.1]/hooks/Abc123", valid: true},
		{name: "existing underscore host rule", webhook: "https://chat_server.example.org/hooks/Abc123", valid: true},
		{name: "HTTP", webhook: "http://[::1]/hooks/A"},
		{name: "explicit port", webhook: "https://[::1]:443/hooks/A"},
		{name: "empty port", webhook: "https://[::1]:/hooks/A"},
		{name: "userinfo", webhook: "https://user@[::1]/hooks/A"},
		{name: "query", webhook: "https://[::1]/hooks/A?key=value"},
		{name: "empty query", webhook: "https://[::1]/hooks/A?"},
		{name: "fragment", webhook: "https://[::1]/hooks/A#section"},
		{name: "empty fragment", webhook: "https://[::1]/hooks/A#"},
		{name: "wrong path", webhook: "https://[::1]/hook/A"},
		{name: "invalid token", webhook: "https://[::1]/hooks/A-"},
		{name: "encoded token", webhook: "https://[::1]/hooks/%41"},
		{name: "malformed IPv6", webhook: "https://[:::1]/hooks/A"},
		{name: "missing closing bracket", webhook: "https://[::1/hooks/A"},
		{name: "unbracketed IPv6", webhook: "https://::1/hooks/A"},
		{name: "bracketed IPv4", webhook: "https://[127.0.0.1]/hooks/A"},
		{name: "zone", webhook: "https://[fe80::1%25lo]/hooks/A"},
		{name: "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := policy.MattermostWebhookUrlPolicy(tc.webhook)
			if !tc.valid {
				require.Error(t, err)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, got)
			require.Equal(t, tc.webhook, got.String())
		})
	}
}
