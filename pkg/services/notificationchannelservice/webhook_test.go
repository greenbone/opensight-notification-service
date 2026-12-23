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
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newIPv6WebhookClient(t *testing.T, host, uri, wantJSON string) *http.Client {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, host, r.Host)
		assert.Equal(t, uri, r.RequestURI)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, wantJSON, string(body))
		w.WriteHeader(http.StatusNoContent)
	}))
	require.NoError(t, server.Listener.Close())
	listener, err := net.Listen("tcp6", "[::1]:0")
	require.NoError(t, err)
	server.Listener = listener
	server.StartTLS()
	t.Cleanup(func() {
		server.Close()
		assert.Equal(t, int32(1), requests.Load(), "expected one webhook delivery")
	})
	client := server.Client()
	// Route HTTPS to the ephemeral test port without changing the URL or TLS identity.
	client.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		assert.Equal(t, host+":443", addr)
		return (&net.Dialer{}).DialContext(ctx, "tcp6", listener.Addr().String())
	}
	return client
}
