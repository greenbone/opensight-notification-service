// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package policy

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// SMTPHost normalizes standalone IPv6 literals, including legacy bracketed
// values. Keep DNS and IPv4 validation unchanged and invalid records visible.
func SMTPHost(host string) (string, error) {
	if !strings.ContainsAny(host, ":[]") {
		return host, nil
	}
	literal := host
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		literal = host[1 : len(host)-1]
	}
	ip, err := netip.ParseAddr(literal)
	if err != nil || !ip.Is6() || ip.Zone() != "" {
		return host, errors.New("invalid IPv6 mail server host")
	}
	// netip prints mapped addresses with dotted decimal octets.
	if ip.Is4In6() {
		b := ip.As16()
		return fmt.Sprintf("::ffff:%x:%x", uint16(b[12])<<8|uint16(b[13]), uint16(b[14])<<8|uint16(b[15])), nil
	}
	return ip.String(), nil
}
