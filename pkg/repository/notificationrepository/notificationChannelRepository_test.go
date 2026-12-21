// SPDX-FileCopyrightText: 2025 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationrepository

import (
	"context"
	"testing"
	"time"

	"github.com/greenbone/opensight-notification-service/pkg/config"
	"github.com/greenbone/opensight-notification-service/pkg/errs"
	"github.com/greenbone/opensight-notification-service/pkg/helper"
	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/pgtesting"
	"github.com/greenbone/opensight-notification-service/pkg/security"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTestRepo(t *testing.T) (context.Context, NotificationChannelRepository) {
	encryptMgr := security.NewEncryptManager()
	encryptMgr.UpdateKeys(config.DatabaseEncryptionKey{
		Password:     "password",
		PasswordSalt: "password-salt-should-no-be-short-fyi",
	})

	db := pgtesting.NewDB(t)
	repo, err := NewNotificationChannelRepository(db, encryptMgr)
	require.NoError(t, err)
	ctx := context.Background()
	return ctx, repo
}

func Test_NotificationChannelRepository_CRUD(t *testing.T) {
	ctx, repo := setupTestRepo(t)

	// Create
	channelIn := models.NotificationChannel{
		ChannelType:              models.ChannelTypeMail,
		ChannelName:              "Test Channel",
		WebhookUrl:               nil,
		Domain:                   helper.ToPtr("example.com"),
		Port:                     helper.ToPtr(587),
		IsAuthenticationRequired: helper.ToPtr(true),
		IsTlsEnforced:            helper.ToPtr(true),
		Username:                 helper.ToPtr("user"),
		Password:                 helper.ToPtr("pass"),
		MaxEmailAttachmentSizeMb: helper.ToPtr(10),
		MaxEmailIncludeSizeMb:    helper.ToPtr(5),
		SenderEmailAddress:       helper.ToPtr("sender@example.com"),
	}

	created, err := repo.CreateNotificationChannel(ctx, channelIn)
	require.NoError(t, err)
	assert.NotEmpty(t, created.Id)
	assert.Equal(t, channelIn.ChannelType, created.ChannelType)
	assert.Equal(t, channelIn.ChannelName, created.ChannelName)

	// List by type
	listed, err := repo.ListNotificationChannelsByType(ctx, "mail")
	require.NoError(t, err)
	assert.Len(t, listed, 1)
	assert.Equal(t, created.Id, listed[0].Id)

	// Update
	updatedIn := created
	updatedIn.ChannelName = "Updated Channel"
	updated, err := repo.UpdateNotificationChannel(ctx, created.Id, updatedIn)
	require.NoError(t, err)
	assert.Equal(t, "Updated Channel", updated.ChannelName)

	// Disabling authentication must clear the previously encrypted password.
	updated.IsAuthenticationRequired = new(false)
	updated.Username, updated.Password = nil, nil
	_, err = repo.UpdateNotificationChannel(ctx, created.Id, updated)
	require.NoError(t, err)
	stored, err := repo.GetNotificationChannelById(ctx, created.Id)
	require.NoError(t, err)
	require.Nil(t, stored.Password)
	require.Nil(t, stored.Username)

	// Delete
	err = repo.DeleteNotificationChannel(ctx, created.Id)
	require.NoError(t, err)

	// List after delete
	listedAfterDelete, err := repo.ListNotificationChannelsByType(ctx, "mail")
	require.NoError(t, err)
	assert.Len(t, listedAfterDelete, 0)
}

func Test_NotificationChannelRepository_CreateWithMissingRequiredFields(t *testing.T) {
	ctx, repo := setupTestRepo(t)
	invalidChannel := models.NotificationChannel{}
	_, err := repo.CreateNotificationChannel(ctx, invalidChannel)
	assert.Error(t, err, "expected error for missing required fields")
}

func Test_NotificationChannelRepository_GetNonExistentChannelByID(t *testing.T) {
	ctx, repo := setupTestRepo(t)
	nonExistentId := "00000000-0000-0000-0000-000000000000"
	_, err := repo.GetNotificationChannelById(ctx, nonExistentId)
	assert.ErrorIs(t, err, errs.ErrItemNotFound)
}

func Test_NotificationChannelRepository_GetNonExistentChannelByIDAndType(t *testing.T) {
	ctx, repo := setupTestRepo(t)
	nonExistentId := "00000000-0000-0000-0000-000000000000"
	_, err := repo.GetNotificationChannelByIdAndType(ctx, nonExistentId, models.ChannelTypeMail)
	assert.ErrorIs(t, err, errs.ErrItemNotFound)
}

func Test_NotificationChannelRepository_UpdateNonExistentChannel(t *testing.T) {
	ctx, repo := setupTestRepo(t)
	nonExistentId := "00000000-0000-0000-0000-000000000000"
	_, err := repo.UpdateNotificationChannel(ctx, nonExistentId, models.NotificationChannel{
		ChannelType: "mail",
	})
	assert.Error(t, err, "expected error for updating non-existent channel")
}

func Test_NotificationChannelRepository_DeleteNonExistentChannel(t *testing.T) {
	ctx, repo := setupTestRepo(t)
	nonExistentId := "00000000-0000-0000-0000-000000000000"
	err := repo.DeleteNotificationChannel(ctx, nonExistentId)
	assert.NoError(t, err, "deleting non-existent channel should not error")
}

func Test_NotificationChannelRepository_ListWithNonExistentChannelType(t *testing.T) {
	ctx, repo := setupTestRepo(t)
	listed, err := repo.ListNotificationChannelsByType(ctx, "nonexistent-type")
	assert.NoError(t, err)
	assert.Len(t, listed, 0, "expected no channels for unknown type")
}

func TestMailPasswordReuseWaitsForConcurrentUpdate(t *testing.T) {
	ctx, store := setupTestRepo(t)
	repo := store.(*notificationChannelRepository)
	original, err := repo.CreateNotificationChannel(ctx, models.NotificationChannel{
		ChannelType: models.ChannelTypeMail, ChannelName: "mail", Domain: new("original.example.com"), Port: new(587),
		IsAuthenticationRequired: new(true), IsTlsEnforced: new(true), Username: new("user"), Password: new("first"),
	})
	require.NoError(t, err)
	edit := original
	edit.Password = nil
	edit.IsTlsEnforced = new(false)
	_, err = repo.UpdateNotificationChannel(ctx, original.Id, edit)
	require.ErrorIs(t, err, errs.ErrMailPasswordRequired)
	edit.IsTlsEnforced = new(true)
	edit.Username = new("another")
	_, err = repo.UpdateNotificationChannel(ctx, original.Id, edit)
	require.ErrorIs(t, err, errs.ErrMailPasswordRequired)
	edit.Username = original.Username
	edit.Port = new(25)
	_, err = repo.UpdateNotificationChannel(ctx, original.Id, edit)
	require.ErrorIs(t, err, errs.ErrMailPasswordRequired)
	edit.Port = original.Port
	_, err = repo.UpdateNotificationChannel(ctx, original.Id, edit)
	require.NoError(t, err)

	// Hold a replacement endpoint and password uncommitted while a rename starts.
	tx, err := repo.client.BeginTxx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var pid int
	require.NoError(t, tx.Get(&pid, "SELECT pg_backend_pid()"))
	replacement, err := repo.encrypt(notificationChannelRow{Password: new("second")})
	require.NoError(t, err)
	_, err = tx.Exec("UPDATE notification_service.notification_channel SET domain=$1,password=$2 WHERE id=$3", "replacement.example.com", replacement.Password, original.Id)
	require.NoError(t, err)
	edit.ChannelName = "rename"
	done := make(chan error, 1)
	go func() {
		_, err := repo.UpdateNotificationChannel(ctx, original.Id, edit)
		done <- err
	}()
	require.Eventually(t, func() bool {
		var blocked bool
		err := repo.client.Get(&blocked, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))", pid)
		return err == nil && blocked
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit())
	require.ErrorIs(t, <-done, errs.ErrMailPasswordRequired)
	saved, err := repo.GetNotificationChannelById(ctx, original.Id)
	require.NoError(t, err)
	require.Equal(t, "replacement.example.com", *saved.Domain)
	require.Equal(t, "second", *saved.Password)
}

func TestLegacySMTPRead(t *testing.T) {
	row := notificationChannelRow{ChannelType: string(models.ChannelTypeMail), Domain: new("[2001:0DB8::10]"), Port: new(587), Username: new("user"), Password: new("saved"), IsAuthenticationRequired: new(true)}
	saved := row.ToModel()
	require.Equal(t, "2001:db8::10", *saved.Domain)
	edit := saved
	edit.Password = nil
	edit.Domain = new("2001:db8::10")
	require.True(t, saved.CanReuseMailPassword(edit))
	edit.Domain = new("2001:db8::11")
	require.False(t, saved.CanReuseMailPassword(edit))
	require.Equal(t, "[2001:0DB8::10]", *row.Domain)
}
