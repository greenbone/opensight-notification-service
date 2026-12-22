package policy

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
)

var teamsRegex = regexp.MustCompile(`^https://[\w.-]+/webhook/[a-zA-Z0-9]+$`)

const mattermostWebhookPattern = `^https://%s/hooks/[a-zA-Z0-9]+$`

var mattermostRegex = regexp.MustCompile(fmt.Sprintf(mattermostWebhookPattern, `[\w.-]+`))
var mattermostIPv6Regex = regexp.MustCompile(fmt.Sprintf(mattermostWebhookPattern, `\[[a-fA-F0-9:.]+\]`))

func IsTeamsOldWebhookUrl(webhook string) (bool, error) {
	if webhook == "" {
		return false, errors.New("webhook URL is required")
	}

	_, err := url.Parse(webhook)
	if err != nil {
		return false, fmt.Errorf("invalid URL: %w", err)
	}

	return teamsRegex.MatchString(webhook), nil
}

func MattermostWebhookUrlPolicy(webhook string) (*url.URL, error) {
	if webhook == "" {
		return nil, errors.New("webhook URL is required")
	}

	u, err := url.Parse(webhook)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}

	if mattermostIPv6Regex.MatchString(webhook) {
		if ip, err := netip.ParseAddr(u.Hostname()); err == nil && ip.Is6() {
			return u, nil
		}
	}

	if !mattermostRegex.MatchString(webhook) {
		return nil, errors.New("invalid Mattermost webhook URL")
	}

	return u, nil
}
