package urlpattern

import (
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"strconv"
	"strings"
)

// This file is the WHATWG URL host parser for special schemes (the url
// crate's Host::parse that tauri-plugin-http matches scopes against): IPv4
// addresses in any number form become dotted decimal, IPv6 addresses are
// compressed, and domains are lowercased. A scope check and the request
// must both use the result, or 0x7f.1 would pass a deny on 127.0.0.1.
//
// Two rules go beyond WHATWG (and so beyond upstream), because both forms
// reach the same peer as the plain one: a domain loses its trailing dots
// ("localhost." is "localhost"), and an IPv4-mapped IPv6 address becomes
// the IPv4 address ("[::ffff:7f00:1]" is "127.0.0.1").

var errInvalidHost = errors.New("invalid host")

// forbiddenDomainCodePoint is the WHATWG set: forbidden host code points,
// C0 controls, % and U+007F.
func forbiddenDomainCodePoint(r rune) bool {
	if r <= 0x1f || r == 0x7f || r == '%' {
		return true
	}
	return strings.ContainsRune("\x00\t\n\r #/:<>?@[\\]^| ", r)
}

// ParseSpecialHost parses the host of a special-scheme URL. input is the
// host with percent escapes already decoded; it may be "[...]" for IPv6.
func ParseSpecialHost(input string) (string, error) {
	if strings.HasPrefix(input, "[") {
		if !strings.HasSuffix(input, "]") || len(input) < 3 {
			return "", fmt.Errorf("%w: %q", errInvalidHost, input)
		}
		addr, err := parseIPv6(input[1 : len(input)-1])
		if err != nil {
			return "", err
		}
		if a := netip.AddrFrom16(addr); a.Is4In6() {
			v4 := a.Unmap().As4()
			return fmt.Sprintf("%d.%d.%d.%d", v4[0], v4[1], v4[2], v4[3]), nil
		}
		return "[" + serializeIPv6(addr) + "]", nil
	}
	if input == "" {
		return "", fmt.Errorf("%w: empty host", errInvalidHost)
	}
	for _, r := range input {
		if r > 0x7f {
			// Full UTS #46 mapping is not implemented; punycode hosts work.
			return "", fmt.Errorf("%w: non-ASCII host %q: use its punycode form", errInvalidHost, input)
		}
		if forbiddenDomainCodePoint(r) {
			return "", fmt.Errorf("%w: %q", errInvalidHost, input)
		}
	}
	domain := strings.ToLower(input)
	if endsInANumber(domain) {
		v, err := parseIPv4(domain)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d.%d.%d.%d", byte(v>>24), byte(v>>16), byte(v>>8), byte(v)), nil
	}
	if trimmed := strings.TrimRight(domain, "."); trimmed != "" {
		domain = trimmed
	} else {
		return "", fmt.Errorf("%w: %q", errInvalidHost, input)
	}
	return domain, nil
}

func splitIPv4Parts(s string) []string {
	parts := strings.Split(s, ".")
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// endsInANumber is the WHATWG "ends in a number checker".
func endsInANumber(s string) bool {
	parts := splitIPv4Parts(s)
	last := parts[len(parts)-1]
	if last == "" {
		return false
	}
	allDigits := true
	for _, r := range last {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return true
	}
	_, err := parseIPv4Number(last)
	return err == nil
}

// parseIPv4Number accepts decimal, 0x hexadecimal and 0-prefixed octal.
func parseIPv4Number(s string) (*big.Int, error) {
	if s == "" {
		return nil, errInvalidHost
	}
	radix := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		radix, s = 16, s[2:]
	case len(s) >= 2 && s[0] == '0':
		radix, s = 8, s[1:]
	}
	if s == "" {
		return big.NewInt(0), nil
	}
	for _, r := range s {
		var ok bool
		switch radix {
		case 10:
			ok = r >= '0' && r <= '9'
		case 8:
			ok = r >= '0' && r <= '7'
		case 16:
			ok = (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		}
		if !ok {
			return nil, errInvalidHost
		}
	}
	n, ok := new(big.Int).SetString(s, radix)
	if !ok {
		return nil, errInvalidHost
	}
	return n, nil
}

// parseIPv4 is the WHATWG IPv4 parser.
func parseIPv4(s string) (uint32, error) {
	parts := splitIPv4Parts(s)
	if len(parts) > 4 {
		return 0, fmt.Errorf("%w: IPv4 address %q has too many parts", errInvalidHost, s)
	}
	nums := make([]*big.Int, len(parts))
	for i, p := range parts {
		n, err := parseIPv4Number(p)
		if err != nil {
			return 0, fmt.Errorf("%w: IPv4 address %q", errInvalidHost, s)
		}
		nums[i] = n
	}
	b255 := big.NewInt(255)
	for _, n := range nums[:len(nums)-1] {
		if n.Cmp(b255) > 0 {
			return 0, fmt.Errorf("%w: IPv4 address %q is out of range", errInvalidHost, s)
		}
	}
	last := nums[len(nums)-1]
	limit := new(big.Int).Lsh(big.NewInt(1), uint(8*(5-len(nums))))
	if last.Cmp(limit) >= 0 {
		return 0, fmt.Errorf("%w: IPv4 address %q is out of range", errInvalidHost, s)
	}
	v := last.Uint64()
	for i, n := range nums[:len(nums)-1] {
		v += n.Uint64() << (8 * (3 - i))
	}
	return uint32(v), nil
}

// parseIPv6 accepts what the WHATWG IPv6 parser accepts: hex pieces of up to
// four digits, one "::", and a trailing dotted-decimal IPv4 part.
func parseIPv6(s string) ([16]byte, error) {
	var zero [16]byte
	if s == "" || strings.ContainsAny(s, "%") {
		return zero, fmt.Errorf("%w: IPv6 address [%s]", errInvalidHost, s)
	}
	for _, r := range s {
		if !(r == ':' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return zero, fmt.Errorf("%w: IPv6 address [%s]", errInvalidHost, s)
		}
	}
	addr, err := netip.ParseAddr(s)
	if err != nil || !addr.Is6() || addr.Zone() != "" {
		return zero, fmt.Errorf("%w: IPv6 address [%s]", errInvalidHost, s)
	}
	return addr.As16(), nil
}

// serializeIPv6 is the WHATWG IPv6 serializer: lowercase hex without
// leading zeros, the first longest run of two or more zero pieces as "::",
// and no dotted IPv4 form.
func serializeIPv6(a [16]byte) string {
	var pieces [8]uint16
	for i := range pieces {
		pieces[i] = uint16(a[2*i])<<8 | uint16(a[2*i+1])
	}
	bestStart, bestLen := -1, 1
	for i := 0; i < 8; {
		if pieces[i] != 0 {
			i++
			continue
		}
		j := i
		for j < 8 && pieces[j] == 0 {
			j++
		}
		if j-i > bestLen {
			bestStart, bestLen = i, j-i
		}
		i = j
	}
	var b strings.Builder
	for i := 0; i < 8; i++ {
		if i == bestStart {
			if i == 0 {
				b.WriteString("::")
			} else {
				b.WriteString(":")
			}
			i += bestLen - 1
			continue
		}
		b.WriteString(strconv.FormatUint(uint64(pieces[i]), 16))
		if i != 7 {
			b.WriteString(":")
		}
	}
	return b.String()
}
