package maildto

import (
	"math"
	"net/mail"
	"strings"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/policy"
	"github.com/greenbone/opensight-notification-service/pkg/translation"
	"github.com/rs/zerolog/log"
)

// CheckMailServerRequest check mail server request
type CheckMailServerRequest struct {
	Domain string `json:"domain"`
	// Optional envelope sender to check with MAIL FROM. Omit to skip sender verification.
	SenderEmailAddress       string `json:"senderEmailAddress,omitempty"`
	Port                     int    `json:"port" minimum:"1" maximum:"65535"`
	IsAuthenticationRequired bool   `json:"isAuthenticationRequired" default:"false"`
	IsTlsEnforced            bool   `json:"isTlsEnforced" default:"false"`
	Username                 string `json:"username"`
	Password                 string `json:"password"`
}

func (v CheckMailServerRequest) ToModel() models.NotificationChannel {
	return models.NotificationChannel{
		Domain:                   &v.Domain,
		SenderEmailAddress:       &v.SenderEmailAddress,
		Port:                     &v.Port,
		IsAuthenticationRequired: &v.IsAuthenticationRequired,
		IsTlsEnforced:            &v.IsTlsEnforced,
		Username:                 &v.Username,
		Password:                 &v.Password,
	}
}

func (r *CheckMailServerRequest) Cleanup() {
	r.Domain = cleanMailHost(r.Domain)
}

func (v CheckMailServerRequest) Validate() models.ValidationErrors {
	errors := make(models.ValidationErrors)

	validateMailHost(v.Domain, errors)
	validateMailPort(v.Port, errors)

	if v.IsAuthenticationRequired {
		if strings.TrimSpace(v.Username) == "" {
			errors["username"] = translation.UsernameIsRequired
		}
		if strings.TrimSpace(v.Password) == "" {
			errors["password"] = translation.PasswordIsRequired
		}
	}

	return errors
}

// CheckMailServerEntityRequest check mail server entity request
type CheckMailServerEntityRequest struct {
	Domain string `json:"domain"`
	// Optional envelope sender to check with MAIL FROM. Omit to skip sender verification.
	SenderEmailAddress       string `json:"senderEmailAddress,omitempty"`
	Port                     int    `json:"port" minimum:"1" maximum:"65535"`
	IsAuthenticationRequired bool   `json:"isAuthenticationRequired" default:"false"`
	IsTlsEnforced            bool   `json:"isTlsEnforced" default:"false"`
	Username                 string `json:"username"`
	// Omit or send an empty string to reuse a saved password for the same endpoint and account without disabling TLS.
	Password *string `json:"password"`
}

func (v CheckMailServerEntityRequest) ToModel() models.NotificationChannel {
	return models.NotificationChannel{
		Domain:                   &v.Domain,
		SenderEmailAddress:       &v.SenderEmailAddress,
		Port:                     &v.Port,
		IsAuthenticationRequired: &v.IsAuthenticationRequired,
		IsTlsEnforced:            &v.IsTlsEnforced,
		Username:                 &v.Username,
		Password:                 v.Password,
	}
}

func (r *CheckMailServerEntityRequest) Cleanup() {
	// Older clients used an empty password to request reuse on a saved check.
	if r.Password != nil && *r.Password == "" {
		r.Password = nil
	}
	r.Domain = cleanMailHost(r.Domain)
}

func (v CheckMailServerEntityRequest) Validate() models.ValidationErrors {
	errs := make(models.ValidationErrors)

	validateMailHost(v.Domain, errs)
	validateMailPort(v.Port, errs)

	if v.IsAuthenticationRequired {
		if v.Password != nil && strings.TrimSpace(*v.Password) == "" {
			errs["password"] = translation.PasswordIsRequired
		}
		if strings.TrimSpace(v.Username) == "" {
			errs["username"] = translation.UsernameIsRequired
		}
	}

	return errs
}

// MailNotificationChannelRequest mail notification channel request
type MailNotificationChannelRequest struct {
	Id                       string  `json:"id" readonly:"true"`
	ChannelName              string  `json:"channelName"`
	Domain                   string  `json:"domain"`
	Port                     int     `json:"port" minimum:"1" maximum:"65535"`
	IsAuthenticationRequired bool    `json:"isAuthenticationRequired" default:"false"`
	IsTlsEnforced            bool    `json:"isTlsEnforced" default:"false"`
	Username                 *string `json:"username,omitempty"`
	// Required for authenticated creation, endpoint or account changes and TLS downgrades. Omit to keep the saved password on other edits.
	Password                 *string `json:"password,omitempty"`
	MaxEmailAttachmentSizeMb *int    `json:"maxEmailAttachmentSizeMb,omitempty" minimum:"1" maximum:"2147483647"`
	MaxEmailIncludeSizeMb    *int    `json:"maxEmailIncludeSizeMb,omitempty" minimum:"1" maximum:"2147483647"`
	SenderEmailAddress       string  `json:"senderEmailAddress"`
}

func (r *MailNotificationChannelRequest) Cleanup() {
	r.Domain = cleanMailHost(r.Domain)
	r.SenderEmailAddress = strings.TrimSpace(r.SenderEmailAddress)
	r.ChannelName = strings.TrimSpace(r.ChannelName)
	if !r.IsAuthenticationRequired {
		r.Username, r.Password = nil, nil
	}
}

func (r MailNotificationChannelRequest) Validate() models.ValidationErrors {
	errMap := make(models.ValidationErrors)

	validateMailHost(r.Domain, errMap)

	validateMailPort(r.Port, errMap)

	if r.SenderEmailAddress == "" {
		errMap["senderEmailAddress"] = translation.MailSenderIsRequired
	}

	_, err := mail.ParseAddress(r.SenderEmailAddress)
	if err != nil && !strings.Contains(err.Error(), "mail: no address") {
		log.Info().Msgf("unable to parse email address %s", err.Error())
		errMap["senderEmailAddress"] = translation.ValidEmailSenderIsRequired
	}

	if r.IsAuthenticationRequired && (r.Username == nil || strings.TrimSpace(*r.Username) == "") {
		errMap["username"] = translation.UsernameIsRequired
	}
	if r.IsAuthenticationRequired && r.Password != nil && strings.TrimSpace(*r.Password) == "" {
		errMap["password"] = translation.PasswordIsRequired
	}
	for field, limit := range map[string]*int{
		"maxEmailAttachmentSizeMb": r.MaxEmailAttachmentSizeMb,
		"maxEmailIncludeSizeMb":    r.MaxEmailIncludeSizeMb,
	} {
		if limit != nil && (*limit < 1 || *limit > math.MaxInt32) {
			errMap[field] = translation.InvalidMailSize
		}
	}

	if r.ChannelName == "" {
		errMap["channelName"] = translation.ChannelNameIsRequired
	}

	return errMap
}

type UpdateMailChannelRequest struct {
	MailNotificationChannelRequest
}

func (r UpdateMailChannelRequest) Validate() models.ValidationErrors {
	// Validate a copy. The repository checks non-positive limits against the
	// locked row, since an older list response may still contain those values.
	r.MaxEmailAttachmentSizeMb = positiveLimit(r.MaxEmailAttachmentSizeMb)
	r.MaxEmailIncludeSizeMb = positiveLimit(r.MaxEmailIncludeSizeMb)
	return r.MailNotificationChannelRequest.Validate()
}

func validateMailPort(port int, errs models.ValidationErrors) {
	if port == 0 {
		errs["port"] = translation.PortIsRequired
	} else if port < 1 || port > 65535 {
		errs["port"] = translation.InvalidMailPort
	}
}

func cleanMailHost(value string) string {
	// SMTPHost preserves malformed input for validateMailHost.
	host, _ := policy.SMTPHost(strings.TrimSpace(value))
	return host
}

func validateMailHost(host string, errs models.ValidationErrors) {
	if host == "" {
		errs["domain"] = translation.MailhubIsRequired
	} else if _, err := policy.SMTPHost(host); err != nil {
		errs["domain"] = translation.InvalidMailHost
	}
}
