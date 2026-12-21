package maildto

import (
	"github.com/greenbone/opensight-notification-service/pkg/helper"
	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/policy"
)

func positiveLimit(value *int) *int {
	if value != nil && *value > 0 {
		return value
	}
	return nil
}

// MapNotificationChannelToMail maps NotificationChannel to MailNotificationChannelResponse.
func MapNotificationChannelToMail(channel models.NotificationChannel) MailNotificationChannelResponse {
	domain, _ := policy.SMTPHost(helper.SafeDereference(channel.Domain))
	return MailNotificationChannelResponse{
		Id:                       channel.Id,
		ChannelName:              channel.ChannelName,
		Domain:                   domain,
		Port:                     helper.SafeDereference(channel.Port),
		IsAuthenticationRequired: helper.SafeDereference(channel.IsAuthenticationRequired),
		IsTlsEnforced:            helper.SafeDereference(channel.IsTlsEnforced),
		Username:                 channel.Username,
		MaxEmailAttachmentSizeMb: positiveLimit(channel.MaxEmailAttachmentSizeMb),
		MaxEmailIncludeSizeMb:    positiveLimit(channel.MaxEmailIncludeSizeMb),
		SenderEmailAddress:       helper.SafeDereference(channel.SenderEmailAddress),
	}
}

func MapMailToNotificationChannel(mail MailNotificationChannelRequest) models.NotificationChannel {
	return models.NotificationChannel{
		ChannelType:              models.ChannelTypeMail,
		Id:                       mail.Id,
		ChannelName:              mail.ChannelName,
		Domain:                   &mail.Domain,
		Port:                     &mail.Port,
		IsAuthenticationRequired: &mail.IsAuthenticationRequired,
		IsTlsEnforced:            &mail.IsTlsEnforced,
		Username:                 mail.Username,
		Password:                 mail.Password,
		MaxEmailAttachmentSizeMb: mail.MaxEmailAttachmentSizeMb,
		MaxEmailIncludeSizeMb:    mail.MaxEmailIncludeSizeMb,
		SenderEmailAddress:       &mail.SenderEmailAddress,
	}
}

// MapNotificationChannelsToMail maps a slice of NotificationChannel to MailNotificationChannelRequest.
func MapNotificationChannelsToMail(channels []models.NotificationChannel) []MailNotificationChannelResponse {
	mailChannels := make([]MailNotificationChannelResponse, 0, len(channels))
	for _, ch := range channels {
		mailChannels = append(mailChannels, MapNotificationChannelToMail(ch))
	}
	return mailChannels
}
