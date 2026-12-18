// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package mailcontroller

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/greenbone/keycloak-client-golang/auth"
	"github.com/greenbone/opensight-golang-libraries/pkg/httpassert"
	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice/mocks"
	"github.com/greenbone/opensight-notification-service/pkg/web/errmap"
	"github.com/greenbone/opensight-notification-service/pkg/web/iam"
	"github.com/greenbone/opensight-notification-service/pkg/web/integrationTests"
	"github.com/greenbone/opensight-notification-service/pkg/web/testhelper"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T) (*gin.Engine, *mocks.MailChannelService) {
	registry := errmap.NewRegistry()
	engine := testhelper.NewTestWebEngine(registry)

	notificationChannelServicer := mocks.NewMailChannelService(t)

	authMiddleware, err := auth.NewGinAuthMiddleware(integrationTests.NewTestJwtParser())
	require.NoError(t, err)

	AddCheckMailServerController(engine, notificationChannelServicer, authMiddleware, registry)
	return engine, notificationChannelServicer
}

func TestCheckMailServer(t *testing.T) {
	t.Run("mail server check is successful", func(t *testing.T) {
		engine, notificationChannelServicer := setup(t)

		notificationChannelServicer.EXPECT().CheckNotificationChannelConnectivity(mock.Anything, mock.Anything).
			Return(nil)

		httpassert.New(t, engine).
			Post("/notification-channel/mail/check").
			Content(`{
				"domain": "example.com",
				"port": 123,
				"isAuthenticationRequired": true,
				"isTlsEnforced": false,
				"username": "testUser",
				"password": "123"
			}`).
			AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
			Expect().
			StatusCode(http.StatusNoContent).
			NoContent()
	})

	t.Run("none request body", func(t *testing.T) {
		engine, _ := setup(t)

		httpassert.New(t, engine).
			Post("/notification-channel/mail/check").
			Content(`-`).
			AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
			Expect().
			StatusCode(http.StatusBadRequest).
			Json(`{
				"type": "greenbone/validation-error",
				"title": "unable to parse the request",
				"details":"error parsing body"
			}`)
	})

	t.Run("minimal required fields", func(t *testing.T) {
		engine, _ := setup(t)

		httpassert.New(t, engine).
			Post("/notification-channel/mail/check").
			Content(`{}`).
			AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
			Expect().
			StatusCode(http.StatusBadRequest).
			Json(`{
				"type": "greenbone/validation-error",
				"title": "",
				"errors": {
					"domain": "A mailhub is required.",
					"port": "A port is required."
				}
			}`)
	})

	t.Run("username and password are required if isAuthenticationRequired is true", func(t *testing.T) {
		engine, _ := setup(t)

		httpassert.New(t, engine).
			Post("/notification-channel/mail/check").
			Content(`{
				"domain": "example.com",
				"port": 123,
				"isAuthenticationRequired": true,
				"isTlsEnforced": false,
				"username": "",
				"password": ""
			}`).
			AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
			Expect().
			StatusCode(http.StatusBadRequest).
			Json(`{
				"type": "greenbone/validation-error",
				"title": "",
				"errors": {
					"username": "A username is required.",
					"password": "A password is required."
				}
			}`)
	})

	for _, tc := range []struct {
		err   error
		title string
	}{
		{notificationchannelservice.ErrMailServerUnreachable, "Server is unreachable"},
		{notificationchannelservice.ErrMailAuthRequired, "SMTP authentication is required. Enable SMTP authentication and enter your credentials."},
		{notificationchannelservice.ErrMailAuthTemporary, "SMTP authentication is temporarily unavailable. Try again later."},
		{notificationchannelservice.ErrMailDisconnected, "The SMTP connection was interrupted. Try again later."},
		{notificationchannelservice.ErrMailTemporary, "SMTP service is temporarily unavailable. Try again later."},
		{notificationchannelservice.ErrMailSenderRejected, "The SMTP server rejected the sender address. Check the address and sending permissions."},
		{notificationchannelservice.ErrMailAuth, "SMTP authentication failed. Check your username and password."},
		{notificationchannelservice.ErrMailAuthUnsupported, "No compatible SMTP authentication method. Check the server and TLS settings."},
		{notificationchannelservice.ErrMailDNS, "Could not resolve the SMTP server hostname"},
		{notificationchannelservice.ErrMailTimeout, "SMTP connection timed out"},
		{notificationchannelservice.ErrMailTLS, "SMTP TLS negotiation failed"},
		{notificationchannelservice.ErrMailSMTP, "SMTP handshake failed"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			engine, notificationChannelServicer := setup(t)

			notificationChannelServicer.EXPECT().CheckNotificationChannelConnectivity(mock.Anything, mock.Anything).
				Return(errors.Join(errors.New("internal details"), tc.err))

			httpassert.New(t, engine).
				Post("/notification-channel/mail/check").
				Content(`{
				"domain": "example.com",
				"port": 123,
				"isAuthenticationRequired": false,
				"isTlsEnforced": false
			}`).
				AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
				Expect().
				StatusCode(http.StatusUnprocessableEntity).
				Json(fmt.Sprintf(`{
				"type": "greenbone/generic-error",
				"title": %q
			}`, tc.title))
		})
	}
}

func TestCheckMailServerStalledAuth(t *testing.T) {
	for _, tc := range []struct{ name, path string }{
		{"unsaved", "/notification-channel/mail/check"},
		{"saved", "/notification-channel/mail/mail-id-1/check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer func() { _ = listener.Close() }()
			authCommand := make(chan string, 1)
			go func() {
				defer close(authCommand)
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				server := textproto.NewConn(conn)
				_ = server.PrintfLine("220 localhost")
				if line, _ := server.ReadLine(); !strings.HasPrefix(line, "EHLO ") {
					return
				}
				_ = server.PrintfLine("250-localhost\r\n250 AUTH CRAM-MD5")
				line, _ := server.ReadLine()
				authCommand <- line
				// Withhold the AUTH response until the client times out and disconnects.
				_, _ = server.ReadLine()
			}()

			registry := errmap.NewRegistry()
			engine := testhelper.NewTestWebEngine(registry)
			middleware, err := auth.NewGinAuthMiddleware(integrationTests.NewTestJwtParser())
			require.NoError(t, err)
			store := mocks.NewNotificationChannelService(t)
			service := notificationchannelservice.NewMailChannelService(store, notificationchannelservice.NewMailService(), 1)
			AddCheckMailServerController(engine, service, middleware, registry)
			NewMailController(engine, store, service, middleware, registry)
			if tc.name == "saved" {
				store.EXPECT().GetNotificationChannelByIdAndType(mock.Anything, "mail-id-1", models.ChannelTypeMail).
					Return(getValidNotificationChannel(), nil).Once()
			}
			httpassert.New(t, engine).Post(tc.path).
				Content(fmt.Sprintf(`{"domain":"127.0.0.1","port":%d,"isAuthenticationRequired":true,"username":"user","password":"pass"}`, listener.Addr().(*net.TCPAddr).Port)).
				AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
				Expect().StatusCode(http.StatusUnprocessableEntity).
				JsonPath("$.title", "SMTP connection timed out")
			require.Equal(t, "AUTH CRAM-MD5", <-authCommand)
		})
	}
}

func TestCheckMailServer_Permissions(t *testing.T) {
	t.Parallel()

	var endpoints = []struct {
		name   string
		method string
		path   string
	}{
		{"Create mail channel", http.MethodPost, "/notification-channel/mail/check"},
	}

	tests := []struct {
		role      string
		wantAllow bool
	}{
		// ensure this is the same as in iam/roles.go
		{iam.OsiViewer, false},
		{iam.OsiUser, false},
		{iam.OsiAdmin, true},
		{iam.NotificationAdmin, true},
		{iam.Notification, false},
	}

	for _, tt := range tests {
		for _, ep := range endpoints {
			t.Run(ep.name+" as "+tt.role, func(t *testing.T) {
				t.Parallel()

				router, notificationChannelServicer := setup(t)
				notificationChannelServicer.EXPECT().CheckNotificationChannelConnectivity(mock.Anything, mock.Anything).Maybe().Return(nil)

				req, _ := http.NewRequest(ep.method, ep.path, strings.NewReader(`{"domain":"example.com","port":123}`))
				req.Header.Set("Authorization", "Bearer "+integrationTests.CreateJwtTokenWithRole(tt.role))

				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)

				if tt.wantAllow {
					require.NotEqual(t, http.StatusUnauthorized, w.Code)
					require.NotEqual(t, http.StatusForbidden, w.Code)
				} else {
					require.Equal(t, http.StatusForbidden, w.Code)
				}
			})
		}
	}
}
