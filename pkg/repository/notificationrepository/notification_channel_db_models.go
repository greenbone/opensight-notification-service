package notificationrepository

import (
	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/policy"
)

var empty = notificationChannelRow{}

type notificationChannelRow struct {
	Id                       string  `db:"id"`
	CreatedAt                string  `db:"created_at"`
	UpdatedAt                *string `db:"updated_at"`
	ChannelType              string  `db:"channel_type"`
	ChannelName              string  `db:"channel_name"`
	WebhookUrl               *string `db:"webhook_url"`
	Description              *string `db:"description"`
	Domain                   *string `db:"domain"`
	Port                     *int    `db:"port"`
	IsAuthenticationRequired *bool   `db:"is_authentication_required"`
	IsTlsEnforced            *bool   `db:"is_tls_enforced"`
	Username                 *string `db:"username"`
	Password                 *string `db:"password"`
	MaxEmailAttachmentSizeMb *int    `db:"max_email_attachment_size_mb"`
	MaxEmailIncludeSizeMb    *int    `db:"max_email_include_size_mb"`
	SenderEmailAddress       *string `db:"sender_email_address"`
}

func (r notificationChannelRow) ToModel() models.NotificationChannel {
	if r.ChannelType == string(models.ChannelTypeMail) && r.Domain != nil {
		host, _ := policy.SMTPHost(*r.Domain)
		r.Domain = &host
	}
	return models.NotificationChannel{
		Id:                       r.Id,
		CreatedAt:                r.CreatedAt,
		UpdatedAt:                r.UpdatedAt,
		ChannelType:              models.ChannelType(r.ChannelType),
		ChannelName:              r.ChannelName,
		WebhookUrl:               r.WebhookUrl,
		Description:              r.Description,
		Domain:                   r.Domain,
		Port:                     r.Port,
		IsAuthenticationRequired: r.IsAuthenticationRequired,
		IsTlsEnforced:            r.IsTlsEnforced,
		Username:                 r.Username,
		Password:                 r.Password,
		MaxEmailAttachmentSizeMb: r.MaxEmailAttachmentSizeMb,
		MaxEmailIncludeSizeMb:    r.MaxEmailIncludeSizeMb,
		SenderEmailAddress:       r.SenderEmailAddress,
	}
}

// Helper function to map model to DB row struct
func toNotificationChannelRow(in models.NotificationChannel) notificationChannelRow {
	return notificationChannelRow{
		Id:                       in.Id,
		CreatedAt:                in.CreatedAt,
		UpdatedAt:                in.UpdatedAt,
		ChannelType:              string(in.ChannelType),
		ChannelName:              in.ChannelName,
		WebhookUrl:               in.WebhookUrl,
		Description:              in.Description,
		Domain:                   in.Domain,
		Port:                     in.Port,
		IsAuthenticationRequired: in.IsAuthenticationRequired,
		IsTlsEnforced:            in.IsTlsEnforced,
		Username:                 in.Username,
		Password:                 in.Password,
		MaxEmailAttachmentSizeMb: in.MaxEmailAttachmentSizeMb,
		MaxEmailIncludeSizeMb:    in.MaxEmailIncludeSizeMb,
		SenderEmailAddress:       in.SenderEmailAddress,
	}
}
