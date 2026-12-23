// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package policy_test

import (
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/policy"
	"github.com/stretchr/testify/require"
)

func TestSMTPHost(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"DNS", "smtp.example.org", "smtp.example.org"},
		{"IPv4", "192.168.1.10", "192.168.1.10"},
		{"expanded IPv6", "2001:db8:0000:0000:0000:0000:0000:0010", "2001:db8::10"},
		{"uppercase IPv6", "2001:0DB8::10", "2001:db8::10"},
		{"legacy brackets", "[2001:0DB8::10]", "2001:db8::10"},
		{"leftmost zero run wins ties", "2001:db8:0:0:1:0:0:1", "2001:db8::1:0:0:1"},
		{"IPv4 mapped", "::ffff:192.0.2.1", "::ffff:c000:201"},
		{"IPv4 compatible", "::192.0.2.1", "::c000:201"},
		{"loopback", "::1", "::1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := policy.SMTPHost(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			normalized, err := policy.SMTPHost(got)
			require.NoError(t, err)
			require.Equal(t, got, normalized)
		})
	}
}

func TestSMTPHostPreservesInvalidInput(t *testing.T) {
	for _, input := range []string{
		":::1", "[::1", "::1]", "[[::1]]",
		"smtp.example.org:587", "192.168.1.10:587", "[2001:db8::1]:587",
		"fe80::1%eth0", "[smtp.example.org]", "::ffff:999.2.3.4",
	} {
		t.Run(input, func(t *testing.T) {
			got, err := policy.SMTPHost(input)
			require.EqualError(t, err, "invalid mail server host")
			require.Equal(t, input, got, "malformed stored values must remain visible for editing")
		})
	}
}
