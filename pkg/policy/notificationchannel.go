package policy

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var teamsRegex = regexp.MustCompile(`^https://[\w.-]+/webhook/[a-zA-Z0-9]+$`)
var mattermostRegex = regexp.MustCompile(`^https://([a-zA-Z0-9.-]+|\[[a-fA-F0-9:.]+\])/hooks/[a-zA-Z0-9]+$`)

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

	if !mattermostRegex.MatchString(webhook) || !validMattermostHost(u) {
		return nil, errors.New("invalid Mattermost webhook URL")
	}

	return u, nil
}

var dnsLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func validMattermostHost(u *url.URL) bool {
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	if strings.HasPrefix(u.Host, "[") {
		return err == nil && ip.Is6()
	}
	if err == nil {
		return ip.Is4()
	}
	name := strings.TrimSuffix(host, ".")
	if len(name) > 253 || strings.Trim(name, "0123456789.") == "" {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}
