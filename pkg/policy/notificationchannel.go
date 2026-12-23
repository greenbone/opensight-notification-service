package policy

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
)

const (
	teamsWebhookPattern      = `^https://%s/webhook/[a-zA-Z0-9]+$`
	mattermostWebhookPattern = `^https://%s/hooks/[a-zA-Z0-9]+$`
	ipv6HostPattern          = `\[[a-fA-F0-9:.]+\]`
)

var teamsRegex = regexp.MustCompile(fmt.Sprintf(teamsWebhookPattern, `[\w.-]+`))
var teamsIPv6Regex = regexp.MustCompile(fmt.Sprintf(teamsWebhookPattern, ipv6HostPattern))
var mattermostRegex = regexp.MustCompile(fmt.Sprintf(mattermostWebhookPattern, `[\w.-]+`))
var mattermostIPv6Regex = regexp.MustCompile(fmt.Sprintf(mattermostWebhookPattern, ipv6HostPattern))

func isIPv6Host(u *url.URL) bool {
	ip, err := netip.ParseAddr(u.Hostname())
	return err == nil && ip.Is6()
}

func IsTeamsOldWebhookUrl(webhook string) (bool, error) {
	if webhook == "" {
		return false, errors.New("webhook URL is required")
	}

	u, err := url.Parse(webhook)
	if err != nil {
		return false, fmt.Errorf("invalid URL: %w", err)
	}

	return teamsRegex.MatchString(webhook) || (teamsIPv6Regex.MatchString(webhook) && isIPv6Host(u)), nil
}

func MattermostWebhookUrlPolicy(webhook string) (*url.URL, error) {
	if webhook == "" {
		return nil, errors.New("webhook URL is required")
	}

	u, err := url.Parse(webhook)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}

	if mattermostIPv6Regex.MatchString(webhook) && isIPv6Host(u) {
		return u, nil
	}

	if !mattermostRegex.MatchString(webhook) {
		return nil, errors.New("invalid Mattermost webhook URL")
	}

	return u, nil
}
