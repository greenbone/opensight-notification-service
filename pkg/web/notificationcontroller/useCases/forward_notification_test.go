// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package usecases

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/greenbone/keycloak-client-golang/auth"
	"github.com/greenbone/opensight-golang-libraries/pkg/httpassert"
	"github.com/greenbone/opensight-notification-service/pkg/jobs/checkmailconnectivity"
	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/repository/notificationrepository"
	"github.com/greenbone/opensight-notification-service/pkg/repository/originrepository"
	"github.com/greenbone/opensight-notification-service/pkg/repository/rulerepository"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice/mocks"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationservice"
	"github.com/greenbone/opensight-notification-service/pkg/services/ruleservice"
	"github.com/greenbone/opensight-notification-service/pkg/web/errmap"
	"github.com/greenbone/opensight-notification-service/pkg/web/iam"
	"github.com/greenbone/opensight-notification-service/pkg/web/integrationTests"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
	"github.com/greenbone/opensight-notification-service/pkg/web/notificationcontroller"
	"github.com/greenbone/opensight-notification-service/pkg/web/rulecontroller"
	"github.com/greenbone/opensight-notification-service/pkg/web/testhelper"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T, mail notificationchannelservice.MailService) (
	*gin.Engine,
	*sqlx.DB,
	func() error,
) {
	// setup repositories
	channelRepo, db := testhelper.SetupNotificationChannelTestEnv(t)
	notificationRepo, err := notificationrepository.NewNotificationRepository(db)
	require.NoError(t, err)
	ruleRepo, err := rulerepository.NewRuleRepository(db)
	require.NoError(t, err)
	originRepo, err := originrepository.NewOriginRepository(db)
	require.NoError(t, err)

	// setup services
	ruleLimit := 100
	channelService := notificationchannelservice.NewNotificationChannelService(channelRepo)
	mailLimit := 10
	mailChannelService := notificationchannelservice.NewMailChannelService(channelService, mail, mailLimit)
	ruleService, err := ruleservice.NewRuleService(ruleRepo, channelRepo, originRepo, ruleLimit)
	require.NoError(t, err)

	notificationSvc := notificationservice.NewNotificationService(
		notificationRepo,
		ruleService,
		channelService,
		mail,
		nil,
		nil,
	)

	registry := errmap.NewRegistry()
	router := testhelper.NewTestWebEngine(registry)
	authMiddleware, err := auth.NewGinAuthMiddleware(integrationTests.NewTestJwtParser())
	require.NoError(t, err)

	mailcontroller.NewMailController(router, channelService, mailChannelService, authMiddleware, registry)
	rulecontroller.NewRuleController(router, ruleService, authMiddleware, registry)
	notificationcontroller.AddNotificationController(router, notificationSvc, authMiddleware)

	return router, db, checkmailconnectivity.NewJob(notificationSvc, channelService, mailChannelService)
}

func TestForwardNotification(t *testing.T) {
	mockMailService := mocks.NewMailService(t)
	router, _, _ := setup(t, mockMailService)

	// notification that should trigger a rule
	notification := models.Notification{
		Timestamp:   time.Now().Format(time.RFC3339Nano),
		Origin:      "Test Origin",
		OriginClass: "test-service/test-task",
		Title:       "Test title",
		Detail:      "This is a test notification that should be forwarded via email",
		Level:       "info",
	}

	// create mail channel
	mailChannel := testhelper.GetValidMailNotificationChannel()
	var mailChannelID string
	httpassert.New(t, router).
		Post("/notification-channel/mail").
		JsonContentObject(mailChannel).
		AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
		Expect().
		StatusCode(http.StatusCreated).
		JsonPath("$.id", httpassert.ExtractTo(&mailChannelID))
	require.NotEmpty(t, mailChannelID)

	// create rule
	var ruleID string
	httpassert.New(t, router).
		Post("/rules").
		JsonContent(fmt.Sprintf(`
			{
				"name": "Test Forwarding Rule",
				"trigger": {
					"levels": ["info", "warning", "error", "urgent"],
					"origins": [{
						"class": "%s"
					}]
				},
				"action": {
					"channel": {
						"id": "%s",
						"type": "mail"
					},
					"recipient": " a@example.com ,   b@example.com "
				},
				"active": true
			}`, models.OriginAllClass, mailChannelID),
		).
		AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)).
		Expect().
		StatusCode(http.StatusCreated).
		JsonPath("$.id", httpassert.ExtractTo(&ruleID))
	require.NotEmpty(t, ruleID)

	expectedRecipients := []string{"a@example.com", "b@example.com"}

	// configure mock
	notificationReceived := make(chan string, len(expectedRecipients))
	expectMessageFromRecipient := func(recipient string) {
		mockMailService.EXPECT().SendMail(
			mock.Anything,
			mock.Anything,
			recipient,
			mock.MatchedBy(func(subject string) bool {
				return strings.Contains(subject, notification.Title)
			}),
			mock.MatchedBy(func(body string) bool {
				return strings.Contains(body, notification.Detail)
			}),
		).RunAndReturn(func(ctx context.Context, channel models.NotificationChannel, recipient, subject, htmlBody string) error {
			notificationReceived <- recipient
			return nil
		}).Times(1)
	}
	for _, recipient := range expectedRecipients {
		expectMessageFromRecipient(recipient)
	}

	// create notification that should trigger the rule and be forwarded to all recipients
	httpassert.New(t, router).
		Post("/notifications").
		JsonContentObject(notification).
		AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.Notification)).
		Expect().
		StatusCode(http.StatusCreated)

	// Wait for both notifications to be forwarded or timeout
	var receivedRecipients []string
	timeout := time.After(2 * time.Second)
	for range len(expectedRecipients) {
		select {
		case recipient := <-notificationReceived:
			receivedRecipients = append(receivedRecipients, recipient)
		case <-timeout:
			t.Fatalf("Timeout waiting for notification to be forwarded. Received %d/%d notifications to: %v",
				len(receivedRecipients),
				len(expectedRecipients),
				receivedRecipients,
			)
		}
	}

	require.ElementsMatch(t, expectedRecipients, receivedRecipients)
}

// These are the encrypted "user" and "pass" written by main (ae6c41f) with
// SetupNotificationChannelTestEnv's test key. Keep the fixture independent of
// the current writer so an incompatible encryption change breaks this test.
func TestDeployedMailWorkflow(t *testing.T) {
	const (
		username = "ENCV2:Mk6EovNFycnwgLOtvgsleCyk3/jLY3f//NvrtIZLghA="
		password = "ENCV2:aoAdZJG243ytohXLxlWIYzeR25MZWQzFnQcrGXKViXY="
		path     = "/notification-channel/mail"
	)
	for _, tls := range []bool{false, true} {
		t.Run(fmt.Sprintf("TLS=%t", tls), func(t *testing.T) {
			mail := mocks.NewMailService(t)
			router, db, checkConnectivity := setup(t, mail)
			var id string
			require.NoError(t, db.Get(&id, `INSERT INTO notification_service.notification_channel
				(channel_type, channel_name, domain, port, sender_email_address,
				 is_authentication_required, is_tls_enforced, username, password,
				 max_email_attachment_size_mb, max_email_include_size_mb)
				VALUES ('mail', 'mail1', 'example.com', 25, 'sender@example.com',
				        true, $1, $2, $3, -1, 0) RETURNING id`, tls, username, password))
			_, err := db.Exec(`INSERT INTO notification_service.rules
				(name, trigger_origins, trigger_levels, action_channel_id, action_recipient, active)
				VALUES ('existing rule', ARRAY[$1], ARRAY['info'], $2, 'recipient@example.com', true)`, models.OriginAllClass, id)
			require.NoError(t, err)

			client := httpassert.New(t, router)
			admin := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)
			body := client.Get(path).AuthJwt(admin).Expect().StatusCode(http.StatusOK).GetBody()
			require.NotContains(t, body, "password")
			var channels []maildto.MailNotificationChannelRequest
			require.NoError(t, json.Unmarshal([]byte(body), &channels))
			require.Len(t, channels, 1)
			edit := channels[0]
			require.Equal(t, id, edit.Id)
			require.Equal(t, tls, edit.IsTlsEnforced)
			require.Equal(t, new("user"), edit.Username)
			require.Nil(t, edit.MaxEmailAttachmentSizeMb)
			require.Nil(t, edit.MaxEmailIncludeSizeMb)

			// Saved connection checks and the scheduled job use the same credentials and TLS flag.
			matches := mock.MatchedBy(func(c models.NotificationChannel) bool {
				return c.Domain != nil && *c.Domain == "example.com" && c.Port != nil && *c.Port == 25 &&
					c.IsTlsEnforced != nil && *c.IsTlsEnforced == tls &&
					c.IsAuthenticationRequired != nil && *c.IsAuthenticationRequired &&
					c.Username != nil && *c.Username == "user" && c.Password != nil && *c.Password == "pass" &&
					c.SenderEmailAddress != nil && *c.SenderEmailAddress == "sender@example.com"
			})
			mail.EXPECT().ConnectionCheck(mock.Anything, matches).Return(nil).Twice()
			client.Post(path + "/" + id + "/check").AuthJwt(admin).JsonContentObject(edit).Expect().StatusCode(http.StatusNoContent)
			edit.ChannelName = "renamed"
			client.Put(path + "/" + id).AuthJwt(admin).JsonContentObject(edit).Expect().StatusCode(http.StatusOK)
			var preserved bool
			require.NoError(t, db.Get(&preserved, `SELECT is_tls_enforced = $1 AND password = $2
				FROM notification_service.notification_channel WHERE id = $3`, tls, password, id))
			require.True(t, preserved)
			require.NoError(t, checkConnectivity())

			// The existing rule must still resolve the edited channel by ID.
			sent := make(chan models.NotificationChannel, 1)
			mail.EXPECT().SendMail(mock.Anything, matches, "recipient@example.com", mock.Anything, "test body").
				Run(func(_ context.Context, c models.NotificationChannel, _, _, _ string) { sent <- c }).
				Return(nil).Once()
			client.Post("/notifications").AuthJwt(integrationTests.CreateJwtTokenWithRole(iam.Notification)).
				JsonContentObject(models.Notification{
					Timestamp: time.Now().Format(time.RFC3339Nano), Origin: "Test Origin", OriginClass: "test-service/test-task",
					Title: "Test title", Detail: "test body", Level: "info",
				}).Expect().StatusCode(http.StatusCreated)
			select {
			case c := <-sent:
				require.Equal(t, id, c.Id)
				require.Equal(t, edit.ChannelName, c.ChannelName)
			case <-time.After(5 * time.Second):
				t.Fatal("no mail received for the existing rule")
			}
		})
	}
}
