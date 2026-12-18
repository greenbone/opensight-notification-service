// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package checkmailconnectivity

import (
	"strings"
	"testing"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice"
	channels "github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice/mocks"
	notifications "github.com/greenbone/opensight-notification-service/pkg/services/notificationservice/mocks"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestJobReportsMailFailures(t *testing.T) {
	list := channels.NewNotificationChannelService(t)
	check := channels.NewMailChannelService(t)
	notify := notifications.NewNotificationService(t)
	var saved []models.NotificationChannel
	for _, failure := range []error{notificationchannelservice.ErrMailAuth, notificationchannelservice.ErrMailTLS, nil} {
		channel := models.NotificationChannel{Domain: new("smtp.example.com"), IsTlsEnforced: new(true), IsAuthenticationRequired: new(true), Username: new("user"), Password: new("secret")}
		saved = append(saved, channel)
		check.EXPECT().CheckNotificationChannelConnectivity(mock.Anything, channel).Return(failure).Once()
		if failure != nil {
			notify.EXPECT().CreateNotification(mock.Anything, mock.MatchedBy(func(n models.Notification) bool {
				return strings.Contains(n.Detail, failure.Error()) && !strings.Contains(n.Detail, "secret")
			})).Return(models.Notification{}, nil).Once()
		}
	}
	list.EXPECT().ListNotificationChannelsByType(mock.Anything, models.ChannelTypeMail).Return(saved, nil).Once()
	require.NoError(t, NewJob(notify, list, check)())
}

func TestJobReportsIncompleteMailChannel(t *testing.T) {
	list := channels.NewNotificationChannelService(t)
	notify := notifications.NewNotificationService(t)
	check := notificationchannelservice.NewMailChannelService(list, notificationchannelservice.NewMailService(), 1)
	list.EXPECT().ListNotificationChannelsByType(mock.Anything, models.ChannelTypeMail).
		Return([]models.NotificationChannel{{ChannelType: models.ChannelTypeMail}}, nil).Once()
	notify.EXPECT().CreateNotification(mock.Anything, mock.MatchedBy(func(n models.Notification) bool {
		return n.CustomFields["Domain"] == "" && n.CustomFields["Port"] == 0 &&
			strings.Contains(n.Detail, notificationchannelservice.ErrCreateMailClient.Error())
	})).Return(models.Notification{}, nil).Once()
	require.NoError(t, NewJob(notify, list, check)())
}
