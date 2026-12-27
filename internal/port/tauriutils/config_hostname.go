// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriutils

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/url"
)

// ValidateAndroidTauriProtocolHostname implements tauri-utils 2.11.1's
// Hostname conversion. Config parsing checks it on desktop platforms too.
func ValidateAndroidTauriProtocolHostname(host string) error {
	reason := androidHostnameReason(host)
	if reason == "" {
		return nil
	}
	raw := host
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	if u, err := url.Parse(raw); err == nil && u.HasHost() {
		suggest := strings.TrimRight(u.HostStr(), ".")
		if androidHostnameReason(suggest) == "" {
			reason += fmt.Sprintf(". Use `%s` instead", suggest)
		}
	}
	return fmt.Errorf("invalid `app > androidTauriProtocolHostname` `%s`: it %s", host, reason)
}

func androidHostnameReason(host string) string {
	switch {
	case len(host) > 253:
		return "must not be longer than 253 characters"
	case strings.HasSuffix(host, "."):
		return "must not end with a dot"
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return "must not be `localhost` or a subdomain of it"
	}
	dot := strings.LastIndexByte(host, '.')
	if dot < 0 {
		return "must have at least two labels, like `app.example.com`"
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return "must have labels of 1 to 63 characters"
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "must only contain lowercase ASCII letters, digits, hyphens and dots, without a scheme, port or path"
			}
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "must not have labels starting or ending with a hyphen"
		}
	}
	tld := host[dot+1:]
	hex, prefixed := strings.CutPrefix(tld, "0x")
	if strings.Trim(tld, "0123456789") == "" || prefixed && strings.Trim(hex, "0123456789abcdef") == "" {
		return "must not be an IP address"
	}
	switch tld {
	case "alt", "arpa", "example", "internal", "invalid", "local", "onion", "test":
		return fmt.Sprintf("must not use the special-use top-level domain `.%s`, which Digital Asset Links can't verify", tld)
	}
	if u, err := url.Parse("https://" + host + "/"); err != nil || u.HostStr() != host {
		return "must be a valid domain name"
	}
	return ""
}
