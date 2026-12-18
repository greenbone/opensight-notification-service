// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package notificationchannelservice

import (
	"errors"
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	repository "github.com/greenbone/opensight-notification-service/pkg/repository/notificationrepository/mocks"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice/mocks"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
	"github.com/stretchr/testify/require"
)

func TestMailPasswordReuse(t *testing.T) {
	saved := models.NotificationChannel{
		ChannelType: models.ChannelTypeMail, Domain: new("smtp.example.com"), Port: new(587),
		IsTlsEnforced: new(true), IsAuthenticationRequired: new(true), Username: new("user"), Password: new("secret"),
	}
	for _, tc := range []struct {
		name   string
		change func(*models.NotificationChannel)
		want   error
	}{
		{"unchanged", func(*models.NotificationChannel) {}, nil},
		{"TLS downgrade", func(c *models.NotificationChannel) { c.IsTlsEnforced = new(false) }, ErrMailPasswordRequired},
		{"different host", func(c *models.NotificationChannel) { c.Domain = new("other.example.com") }, ErrMailPasswordRequired},
		{"different port", func(c *models.NotificationChannel) { c.Port = new(1025) }, ErrMailPasswordRequired},
		{"different account", func(c *models.NotificationChannel) { c.Username = new("another") }, ErrMailPasswordRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			store := repository.NewNotificationChannelRepository(t)
			channels := NewNotificationChannelService(store)
			mail := mocks.NewMailService(t)
			service := NewMailChannelService(channels, mail, 1)
			edit := saved
			edit.Password = nil
			tc.change(&edit)
			store.EXPECT().GetNotificationChannelByIdAndType(ctx, "id", models.ChannelTypeMail).Return(saved, nil).Once()
			if tc.want == nil {
				mail.EXPECT().ConnectionCheck(ctx, saved).Return(nil).Once()
			}
			require.ErrorIs(t, service.CheckNotificationChannelEntityConnectivity(ctx, "id", edit), tc.want)
		})
	}
}

func TestCreateAuthenticatedMailRequiresPassword(t *testing.T) {
	service := NewMailChannelService(mocks.NewNotificationChannelService(t), mocks.NewMailService(t), 1)
	_, err := service.CreateMailChannel(t.Context(), maildto.MailNotificationChannelRequest{IsAuthenticationRequired: true, Username: new("user")})
	require.ErrorIs(t, err, ErrMailPasswordRequired)
}

func TestMailCheckStopsWhenSavedCredentialsCannotBeRead(t *testing.T) {
	ctx := t.Context()
	store := repository.NewNotificationChannelRepository(t)
	lookupErr := errors.New("channel lookup failed")
	store.EXPECT().GetNotificationChannelByIdAndType(ctx, "id", models.ChannelTypeMail).Return(models.NotificationChannel{}, lookupErr).Once()
	channel := models.NotificationChannel{ChannelType: models.ChannelTypeMail, IsAuthenticationRequired: new(true)}
	err := NewMailChannelService(NewNotificationChannelService(store), mocks.NewMailService(t), 1).CheckNotificationChannelEntityConnectivity(ctx, "id", channel)
	require.ErrorIs(t, err, lookupErr)
}
