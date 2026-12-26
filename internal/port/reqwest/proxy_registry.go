// Copyright (c) 2023-2025 Sean McArthur
// SPDX-License-Identifier: MIT
//
// Translated from hyper-util 0.1.22, src/client/proxy/win.rs, without the registry, so that every system can test it.

package reqwest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
)

// addRegistry takes the values ProxyServer and ProxyOverride of the Internet Settings, or nil for one that is missing.
func (p *proxies) addRegistry(server, override *string) {
	if server != nil {
		parsed := parseProxyServer(*server)
		for _, x := range []struct{ to, from *string }{{&p.http, &parsed.http}, {&p.https, &parsed.https}, {&p.all, &parsed.all}} {
			if *x.to == "" {
				*x.to = *x.from
			}
		}
	}
	if override != nil && p.no == "" {
		p.no = normalizeProxyOverride(*override)
	}
}

func parseProxyServer(setting string) (p proxies) {
	for proxy := range strings.SplitSeq(setting, ";") {
		if proxy = strings.TrimSpace(proxy); proxy == "" {
			continue
		}
		schema, authority, ok := strings.Cut(proxy, "=")
		if !ok {
			p.all = proxy
			continue
		}
		to := map[string]*string{"http": &p.http, "https": &p.https, "socks": &p.all}[schema]
		if to == nil {
			continue // ignore for now
		}
		*to = ""
		if a, err := http.ParseAuthority(authority); err == nil {
			*to = schema + "://" + a.String() + "/"
		}
	}
	return p
}

func normalizeProxyOverride(value string) string {
	entries := strings.Split(value, ";")
	for i, entry := range entries {
		entries[i] = strings.TrimSpace(entry)
		if network := ipv4WildcardToCIDR(entries[i]); network != "" {
			entries[i] = network
		}
	}
	return strings.ReplaceAll(strings.Join(entries, ","), "*.", "")
}

// ipv4WildcardToCIDR makes 192.168.0.0/16 of 192.168.*, and nothing of what is no such pattern.
func ipv4WildcardToCIDR(value string) string {
	parts := strings.Split(value, ".")
	wildcard := slices.Index(parts, "*")
	if wildcard < 1 || wildcard > 3 || slices.ContainsFunc(parts[wildcard:], func(p string) bool { return p != "*" }) {
		return ""
	}
	var octets [4]uint64
	for i, part := range parts[:wildcard] {
		n, err := strconv.ParseUint(strings.TrimPrefix(part, "+"), 10, 8)
		if err != nil {
			return ""
		}
		octets[i] = n
	}
	return fmt.Sprintf("%d.%d.%d.%d/%d", octets[0], octets[1], octets[2], octets[3], wildcard*8)
}
