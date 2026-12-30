// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Scalar visitors used by generated Tauri command bindings. The identities
// follow serde_core/src/de/impls.rs, url 2.5.9 and uuid 1.30.0.

package ipc

import (
	"cmp"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func stringArgument(value any, hint string) (string, error) {
	switch hint {
	case "WindowEffect", "ClassicWindowEffect":
		return UnitVariant(value, WindowEffects(hint == "WindowEffect"))
	case "ProgressBarStatus":
		return UnitVariant(value, ProgressBarStatuses())
	case "WindowEffectState":
		return UnitVariant(value, EffectStates())
	case "UserAttentionType":
		return AttentionType(value)
	case "WebviewUrl":
		if text, ok := value.(string); ok {
			return tauriutils.ParseWebviewUrl(text).String(), nil
		}
		if _, err := serdejson.BufferContent(value); err != nil {
			return "", err
		}
		return "", fmt.Errorf("data did not match any variant of untagged enum WebviewUrlDeserializer")
	}
	text, ok := value.(string)
	if !ok {
		return "", InvalidType(value, stringExpectation(hint))
	}
	switch hint {
	case "NaiveDate", "NaiveTime", "NaiveDateTime", "DateTimeLocal", "DateTimeUtc", "DateTimeFixedOffset":
		return chronoArgument(text, hint)
	case "char":
		_, err := rustChar(text)
		return text, err
	case "CursorIcon":
		return tauriruntime.ParseCursorIcon(text).Variant(), nil
	case "SafePathBuf":
		safe, err := path.NewSafePathBuf(text)
		if err != nil {
			return "", err
		}
		return safe.String(), nil
	case "Theme":
		return tauriutils.ParseTheme(text).String(), nil
	case "TitleBarStyle":
		return tauriutils.ParseTitleBarStyle(text).String(), nil
	case "Url":
		parsed, err := url.Parse(text)
		if err != nil {
			return "", fmt.Errorf("%v: %s", err, debugString(text))
		}
		return parsed.String(), nil
	case "Uuid", "UuidBefore120", "Uuid120", "Uuid1230", "Uuid1232":
		return commandUUID(text, hint)
	case "IpAddr", "Ipv4Addr", "Ipv6Addr":
		addr, err := ipArgument(text, hint)
		if err != nil {
			return "", err
		}
		return addr.String(), nil
	case "SocketAddr", "SocketAddrV4", "SocketAddrV6":
		pair, err := socketArgument(text, hint)
		if err != nil {
			return "", err
		}
		return pair.String(), nil
	}
	return text, nil
}

func ipArgument(text, hint string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(text)
	if err != nil || addr.Zone() != "" || hint == "Ipv4Addr" && !addr.Is4() || hint == "Ipv6Addr" && !addr.Is6() {
		return netip.Addr{}, fmt.Errorf("invalid %s syntax", stringExpectation(hint))
	}
	return addr, nil
}

func socketArgument(text, hint string) (netip.AddrPort, error) {
	pair, err := netip.ParseAddrPort(text)
	addr := pair.Addr()
	if err != nil || hint == "SocketAddrV4" && !addr.Is4() || hint == "SocketAddrV6" && !addr.Is6() {
		return netip.AddrPort{}, fmt.Errorf("invalid %s syntax", stringExpectation(hint))
	}
	// SocketAddrV6 accepts a decimal u32 scope, never an interface
	// name. The default scope is omitted from its Display form.
	if zone := addr.Zone(); zone != "" {
		n, err := strconv.ParseUint(zone, 10, 32)
		if err != nil {
			return netip.AddrPort{}, fmt.Errorf("invalid %s syntax", stringExpectation(hint))
		}
		zone = ""
		if n != 0 {
			zone = strconv.FormatUint(n, 10)
		}
		pair = netip.AddrPortFrom(addr.WithZone(zone), pair.Port())
	}
	return pair, nil
}

// SocketAddrV6 compares numeric scope IDs after the address and port.
// netip includes the textual zone in its address comparison.
func compareSocket(a, b netip.AddrPort) int {
	if d := a.Addr().WithZone("").Compare(b.Addr().WithZone("")); d != 0 {
		return d
	}
	if d := cmp.Compare(a.Port(), b.Port()); d != 0 {
		return d
	}
	left, _ := strconv.ParseUint(a.Addr().Zone(), 10, 32)
	right, _ := strconv.ParseUint(b.Addr().Zone(), 10, 32)
	return cmp.Compare(left, right)
}

func stringExpectation(hint string) string {
	switch hint {
	case "NaiveDate":
		return "a formatted date string"
	case "NaiveTime":
		return "a formatted time string"
	case "NaiveDateTime":
		return "a formatted date and time string"
	case "DateTimeLocal", "DateTimeUtc", "DateTimeFixedOffset":
		return "an RFC 3339 formatted date and time string"
	case "char":
		return "a character"
	case "PathBuf", "SafePathBuf":
		return "path string"
	case "Url":
		return "a string representing an URL"
	case "UuidBefore120":
		return "a UUID string"
	case "Uuid", "Uuid120", "Uuid1230", "Uuid1232":
		return "a formatted UUID string"
	case "IpAddr":
		return "IP address"
	case "Ipv4Addr":
		return "IPv4 address"
	case "Ipv6Addr":
		return "IPv6 address"
	case "SocketAddr":
		return "socket address"
	case "SocketAddrV4":
		return "IPv4 socket address"
	case "SocketAddrV6":
		return "IPv6 socket address"
	}
	return "a string"
}

// commandUUID follows the readable Uuid visitor. A UUID can be simple,
// hyphenated, braced or a URN. Wrapped forms require the hyphens.
// Character offsets in uuid's diagnostics count bytes in the input.
func commandUUID(text, visitor string) (string, error) {
	oldChar := visitor == "UuidBefore120" || visitor == "Uuid120"
	oldLength := oldChar || visitor == "Uuid1230"
	const prefix = "UUID parsing failed: "
	if !oldLength && (len(text) == 0 || len(text) > 45) {
		return "", fmt.Errorf(prefix+"invalid length: found %d", len(text))
	}
	raw, offset := text, 0
	if len(text) >= 2 && text[0] == '{' && text[len(text)-1] == '}' {
		raw, offset = text[1:len(text)-1], 1
	} else if len(text) >= 9 && (text[:9] == "urn:uuid:" || visitor == "Uuid" && strings.EqualFold(text[:9], "urn:uuid:")) {
		raw, offset = text[9:], 9
	}
	groups := 1
	for pos, r := range raw {
		switch {
		case r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F':
		case r == '-':
			groups++
		default:
			index := pos + offset
			if oldLength {
				index++
			}
			if oldChar {
				return "", fmt.Errorf(prefix+"invalid character: expected an optional prefix of `urn:uuid:` followed by [0-9a-fA-F-], found `%c` at %d", r, index)
			}
			return "", fmt.Errorf(prefix+"invalid character: found `%c` at %d", r, index)
		}
	}
	if groups == 1 && offset == 0 {
		if len(raw) != 32 {
			if oldLength {
				return "", fmt.Errorf(prefix+"invalid length: expected length 32 for simple format, found %d", len(raw))
			}
			return "", fmt.Errorf(prefix+"invalid length: found %d", len(raw))
		}
		s := strings.ToLower(raw)
		return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
	}
	if groups != 5 {
		return "", fmt.Errorf(prefix+"invalid group count: expected 5, found %d", groups)
	}
	rest := raw
	for i, width := range [...]int{8, 4, 4, 4, 12} {
		group, tail, _ := strings.Cut(rest, "-")
		if len(group) != width {
			return "", fmt.Errorf(prefix+"invalid group length in group %d: expected %d, found %d", i, width, len(group))
		}
		rest = tail
	}
	return strings.ToLower(raw), nil
}
