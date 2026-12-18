package models

import "strings"

type NotificationChannel struct {
	Id                       string      `json:"id" readonly:"true"`
	CreatedAt                string      `json:"createdAt" readonly:"true"`
	UpdatedAt                *string     `json:"updatedAt,omitempty"`
	ChannelType              ChannelType `json:"channelType" binding:"required"`
	ChannelName              string      `json:"channelName" binding:"required"`
	WebhookUrl               *string     `json:"webhookUrl,omitempty"`
	Description              *string     `json:"description,omitempty"`
	Domain                   *string     `json:"domain,omitempty"`
	Port                     *int        `json:"port,omitempty"`
	IsAuthenticationRequired *bool       `json:"isAuthenticationRequired,omitempty"`
	IsTlsEnforced            *bool       `json:"isTlsEnforced,omitempty"`
	Username                 *string     `json:"username,omitempty"`
	Password                 *string     `json:"password,omitempty"`
	MaxEmailAttachmentSizeMb *int        `json:"maxEmailAttachmentSizeMb,omitempty"`
	MaxEmailIncludeSizeMb    *int        `json:"maxEmailIncludeSizeMb,omitempty"`
	SenderEmailAddress       *string     `json:"senderEmailAddress,omitempty"`
}

func (channel NotificationChannel) NeedsMailPassword() bool {
	return channel.IsAuthenticationRequired != nil && *channel.IsAuthenticationRequired &&
		channel.Password == nil
}

// CanReuseMailPassword prevents credential reuse across endpoints, accounts or TLS downgrades.
func (saved NotificationChannel) CanReuseMailPassword(requested NotificationChannel) bool {
	return saved.IsAuthenticationRequired != nil && *saved.IsAuthenticationRequired &&
		saved.Password != nil && strings.TrimSpace(*saved.Password) != "" &&
		(saved.IsTlsEnforced == nil || !*saved.IsTlsEnforced || (requested.IsTlsEnforced != nil && *requested.IsTlsEnforced)) &&
		saved.Domain != nil && requested.Domain != nil && strings.EqualFold(*saved.Domain, *requested.Domain) &&
		saved.Port != nil && requested.Port != nil && *saved.Port == *requested.Port &&
		saved.Username != nil && requested.Username != nil && *saved.Username == *requested.Username
}
