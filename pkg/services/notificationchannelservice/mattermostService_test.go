// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/web/mattermostcontroller/mattermostdto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendMattermostMessage(t *testing.T) {
	var gotMethod, gotURL string

	svc := &MattermostService{
		transport: &http.Client{
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				gotMethod = r.Method
				gotURL = r.URL.String()
				return &http.Response{
					StatusCode: http.StatusNoContent,
					Body:       http.NoBody,
					Header:     make(http.Header),
				}, nil
			})},
	}

	webhook := "https://example.com:443/workflows/01fa130f2e134641b2cf39d8a710a002"
	err := svc.SendMessage(webhook, "test message")
	require.NoError(t, err)

	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, webhook, gotURL)
}

func TestMattermostDestination(t *testing.T) {
	for _, host := range []string{"chat.example.org", "192.0.2.1", "[2001:0DB8::10]", "[::ffff:192.0.2.1]"} {
		hook := "https://" + host + "/hooks/Abc123"
		save := mattermostdto.MattermostNotificationChannelRequest{ChannelName: "chat", WebhookUrl: hook}
		save.Cleanup()
		require.Empty(t, save.Validate(), hook)
		stored := mattermostdto.MapMattermostToNotificationChannel(save)
		require.Equal(t, hook, *stored.WebhookUrl)
		require.Equal(t, hook, mattermostdto.MapNotificationChannelToMattermost(stored).WebhookUrl)
	}
	for _, hook := range []string{
		"http://[::1]/hooks/A", "https://[::1]:443/hooks/A", "https://[::1]:/hooks/A", "https://user@[::1]/hooks/A",
		"https://[::1]/hooks/A?", "https://[::1]/hooks/A#", "https://[::1]/hooks/A-", "https://[::1]/hooks/%41", "https://[::1]/hook/A",
		"https://[:::1]/hooks/A", "https://[::1/hooks/A", "https://::1/hooks/A", "https://[127.0.0.1]/hooks/A",
		"https://[fe80::1%25lo]/hooks/A", "https://bad..example/hooks/A", "https://999.1.1.1/hooks/A", "https://-bad.com/hooks/A",
	} {
		require.Contains(t, (&mattermostdto.MattermostNotificationChannelCheckRequest{WebhookUrl: hook}).Validate(), "webhookUrl", hook)
	}
}

func TestIPv6MattermostDelivery(t *testing.T) {
	const host = "[0000:0000:0000:0000:0000:0000:0000:0001]"
	check := mattermostdto.MattermostNotificationChannelCheckRequest{WebhookUrl: "https://" + host + "/hooks/Abc123"}
	require.Empty(t, check.Validate())
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, host, r.Host)
		assert.Equal(t, "/hooks/Abc123", r.RequestURI)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"text":"IPv6 test"}`, string(body))
		w.WriteHeader(http.StatusNoContent)
	}))
	require.NoError(t, server.Listener.Close())
	listener, err := net.Listen("tcp6", "[::1]:0")
	require.NoError(t, err)
	server.Listener = listener
	server.StartTLS()
	defer server.Close()
	client := server.Client()
	// Route HTTPS to the ephemeral test port without changing the URL or TLS identity.
	client.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		assert.Equal(t, host+":443", addr)
		return (&net.Dialer{}).DialContext(ctx, "tcp6", listener.Addr().String())
	}
	require.NoError(t, NewMattermostService(client).SendMessage(check.WebhookUrl, "IPv6 test"))
}
