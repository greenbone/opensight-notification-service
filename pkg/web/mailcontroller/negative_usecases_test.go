package mailcontroller

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/greenbone/opensight-golang-libraries/pkg/httpassert"
	"github.com/greenbone/opensight-notification-service/pkg/translation"
	"github.com/greenbone/opensight-notification-service/pkg/web/iam"
	"github.com/greenbone/opensight-notification-service/pkg/web/integrationTests"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
	"github.com/greenbone/opensight-notification-service/pkg/web/testhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegration_MailController_Negative_Cases(t *testing.T) {
	t.Parallel()

	valid := testhelper.GetValidMailNotificationChannel()

	t.Run("Check if Create/List/Update Mail Notification doesnt return password", func(t *testing.T) {
		router, db := setupTestRouter(t)
		defer db.Close() //nolint:errcheck // Test database cleanup error is not actionable.
		jwt := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)

		request := httpassert.New(t, router)

		var mailId string
		// --- Create ---
		createBody := request.Post("/notification-channel/mail").
			AuthJwt(jwt).
			JsonContentObject(valid).
			Expect().
			StatusCode(http.StatusCreated).
			JsonPath("$.id", httpassert.ExtractTo(&mailId)).
			GetBody()

		assert.NotContains(t, createBody, "password")
		require.NotEmpty(t, mailId)

		// --- List ---
		listBody := request.Get("/notification-channel/mail").
			AuthJwt(jwt).
			Expect().
			StatusCode(http.StatusOK).
			JsonPath("$", httpassert.HasSize(1)).
			GetBody()
		assert.NotContains(t, listBody, "password")

		// --- Update ---
		updated := valid
		updated.Id = mailId
		newName := "updated"
		updated.ChannelName = newName
		updateBody := request.Put("/notification-channel/mail/"+mailId).
			AuthJwt(jwt).
			JsonContentObject(updated).
			Expect().
			StatusCode(http.StatusOK).
			JsonPath("$.channelName", newName).
			GetBody()

		assert.NotContains(t, updateBody, "password")
	})

	t.Run("Do not update password in Update Mail if it passed as nil", func(t *testing.T) {
		router, db := setupTestRouter(t)
		defer db.Close() //nolint:errcheck // Test database cleanup error is not actionable.
		jwt := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)

		request := httpassert.New(t, router)
		var mailId string

		// --- Create ---
		request.Post("/notification-channel/mail").
			AuthJwt(jwt).
			JsonContentObject(valid).
			Expect().
			StatusCode(http.StatusCreated).
			JsonPath("$.id", httpassert.ExtractTo(&mailId))
		require.NotEmpty(t, mailId)

		require.Eventually(t, func() bool {
			var password string
			err := db.QueryRow("SELECT password FROM notification_service.notification_channel WHERE id = $1", mailId).Scan(&password)
			return err == nil && password != ""
		}, 5*time.Second, 100*time.Millisecond)

		// --- Update ---
		updated := valid
		updated.Password = nil
		newName := "updated"
		updated.ChannelName = newName
		request.Put("/notification-channel/mail/"+mailId).
			AuthJwt(jwt).
			JsonContentObject(updated).
			Expect().
			StatusCode(http.StatusOK).
			JsonPath("$.channelName", newName)

		require.Eventually(t, func() bool {
			var password string
			err := db.QueryRow("SELECT password FROM notification_service.notification_channel WHERE id = $1", mailId).Scan(&password)
			return err == nil && password != ""
		}, 5*time.Second, 100*time.Millisecond)
	})

	t.Run("Creating two Mail configs with same name", func(t *testing.T) {
		router, db := setupTestRouter(t)
		defer db.Close() //nolint:errcheck // Test database cleanup error is not actionable.
		jwt := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)

		request := httpassert.New(t, router)
		var mailId string

		// --- Create ---
		request.Post("/notification-channel/mail").
			AuthJwt(jwt).
			JsonContentObject(valid).
			Expect().
			StatusCode(http.StatusCreated).
			JsonPath("$.id", httpassert.ExtractTo(&mailId))
		require.NotEmpty(t, mailId)

		request.Post("/notification-channel/mail").
			AuthJwt(jwt).
			JsonContentObject(valid).
			Expect().
			StatusCode(http.StatusUnprocessableEntity)
	})
}

func TestIntegration_MailCredentialChanges(t *testing.T) {
	router, db := setupTestRouter(t)
	defer db.Close() //nolint:errcheck // Test database cleanup error is not actionable.
	jwt := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)
	request := httpassert.New(t, router)
	channel := testhelper.GetValidMailNotificationChannel()
	channel.Password = nil
	path := "/notification-channel/mail"
	request.Post(path).AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusUnprocessableEntity)
	channel.Password = new("secret")
	channel.Port = 1025
	channel.MaxEmailIncludeSizeMb = new(1000)
	channel.MaxEmailAttachmentSizeMb = new(0)
	request.Post(path).AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusBadRequest)
	channel.MaxEmailAttachmentSizeMb = nil
	var id string
	request.Post(path).AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusCreated).
		JsonPath("$.id", httpassert.ExtractTo(&id)).JsonPath("$.port", float64(1025)).JsonPath("$.maxEmailIncludeSizeMb", float64(1000))
	path += "/" + id
	channel.Password = nil
	channel.Domain = "different.example.com"
	request.Post(path+"/check").AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusUnprocessableEntity).
		JsonPath("$.title", "Enter the SMTP password for this server and username.")
	request.Put(path).AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusUnprocessableEntity)
	channel.Password = new("replacement")
	request.Put(path).AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusOK)
	channel.IsAuthenticationRequired = false
	channel.Password = nil
	request.Put(path).AuthJwt(jwt).JsonContentObject(channel).Expect().StatusCode(http.StatusOK)
	var cleared bool
	require.NoError(t, db.QueryRow("SELECT username IS NULL AND password IS NULL FROM notification_service.notification_channel WHERE id = $1", id).Scan(&cleared))
	require.True(t, cleared)
}

func TestLegacyMailLimitsRoundTrip(t *testing.T) {
	router, db := setupTestRouter(t)
	defer func() { _ = db.Close() }()
	jwt := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)
	client := httpassert.New(t, router)
	const path = "/notification-channel/mail"
	var id string
	client.Post(path).AuthJwt(jwt).JsonContentObject(testhelper.GetValidMailNotificationChannel()).Expect().StatusCode(http.StatusCreated).JsonPath("$.id", httpassert.ExtractTo(&id))
	_, err := db.Exec("UPDATE notification_service.notification_channel SET max_email_attachment_size_mb=-1,max_email_include_size_mb=0 WHERE id=$1", id)
	require.NoError(t, err)

	// A form loaded from main sends the original limits back when editing another field.
	legacy := testhelper.GetValidMailNotificationChannel()
	legacy.Id, legacy.Password, legacy.ChannelName = id, nil, "old form"
	legacy.MaxEmailAttachmentSizeMb, legacy.MaxEmailIncludeSizeMb = new(-1), new(0)
	client.Put(path + "/" + id).AuthJwt(jwt).JsonContentObject(legacy).Expect().StatusCode(http.StatusOK)
	legacy.MaxEmailAttachmentSizeMb, legacy.MaxEmailIncludeSizeMb = new(0), new(-1)
	client.Put(path+"/"+id).AuthJwt(jwt).JsonContentObject(legacy).Expect().StatusCode(http.StatusBadRequest).
		JsonPath("$.errors.maxEmailAttachmentSizeMb", translation.InvalidMailSize).
		JsonPath("$.errors.maxEmailIncludeSizeMb", translation.InvalidMailSize)

	// A form loaded from this version omits unset limits.
	body := client.Get(path).AuthJwt(jwt).Expect().StatusCode(http.StatusOK).GetBody()
	var channels []maildto.MailNotificationChannelRequest
	require.NoError(t, json.Unmarshal([]byte(body), &channels))
	require.Len(t, channels, 1)
	edit := channels[0]
	require.Equal(t, "old form", edit.ChannelName)
	require.Nil(t, edit.MaxEmailAttachmentSizeMb)
	require.Nil(t, edit.MaxEmailIncludeSizeMb)
	edit.ChannelName = "renamed"
	client.Put(path + "/" + id).AuthJwt(jwt).JsonContentObject(edit).Expect().StatusCode(http.StatusOK)
	// Even when providing a fresh password, an edit can't restore stale invalid limits.
	legacy.Password = new("replacement")
	legacy.MaxEmailAttachmentSizeMb, legacy.MaxEmailIncludeSizeMb = new(-1), new(0)
	client.Put(path + "/" + id).AuthJwt(jwt).JsonContentObject(legacy).Expect().StatusCode(http.StatusBadRequest)
}

func TestMissingSavedMailPasswordCanBeReplaced(t *testing.T) {
	router, db := setupTestRouter(t)
	defer func() { _ = db.Close() }()
	jwt := integrationTests.CreateJwtTokenWithRole(iam.NotificationAdmin)
	client := httpassert.New(t, router)
	const path = "/notification-channel/mail"
	var id string
	edit := testhelper.GetValidMailNotificationChannel()
	client.Post(path).AuthJwt(jwt).JsonContentObject(edit).Expect().StatusCode(http.StatusCreated).
		JsonPath("$.id", httpassert.ExtractTo(&id))

	// Main allowed authentication to be enabled without a stored password.
	_, err := db.Exec("UPDATE notification_service.notification_channel SET password=NULL WHERE id=$1", id)
	require.NoError(t, err)
	edit.Password = nil
	client.Post(path + "/" + id + "/check").AuthJwt(jwt).JsonContentObject(edit).Expect().StatusCode(http.StatusUnprocessableEntity)
	client.Put(path + "/" + id).AuthJwt(jwt).JsonContentObject(edit).Expect().StatusCode(http.StatusUnprocessableEntity)
	edit.Password = new("replacement")
	client.Put(path + "/" + id).AuthJwt(jwt).JsonContentObject(edit).Expect().StatusCode(http.StatusOK)
	edit.Password = nil
	client.Put(path + "/" + id).AuthJwt(jwt).JsonContentObject(edit).Expect().StatusCode(http.StatusOK)
}
