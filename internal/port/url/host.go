// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.
//
// Translated from url 2.5.9, src/host.rs.

package url

import (
	"math"
	"strconv"
	"strings"
)

// HostKind identifies the variant of a parsed Host.
type HostKind uint8

const (
	HostNone HostKind = iota
	HostDomain
	HostIPv4
	HostIPv6
)

// Host represents the host name of a URL (domain, IPv4, or IPv6).
type Host struct {
	Kind   HostKind
	Domain string
	IPv4   [4]byte
	IPv6   [8]uint16
}

// String formats h matching Rust Display for Host.
func (h Host) String() string {
	switch h.Kind {
	case HostDomain:
		return h.Domain
	case HostIPv4:
		var b strings.Builder
		b.WriteString(strconv.Itoa(int(h.IPv4[0])))
		b.WriteByte('.')
		b.WriteString(strconv.Itoa(int(h.IPv4[1])))
		b.WriteByte('.')
		b.WriteString(strconv.Itoa(int(h.IPv4[2])))
		b.WriteByte('.')
		b.WriteString(strconv.Itoa(int(h.IPv4[3])))
		return b.String()
	case HostIPv6:
		var b strings.Builder
		b.WriteByte('[')
		writeIPv6(&h.IPv6, &b)
		b.WriteByte(']')
		return b.String()
	default:
		return ""
	}
}

func (h Host) isEmptyDomain() bool {
	return h.Kind == HostDomain && h.Domain == ""
}

// ParseHost parses a host: either an IPv6 address in [] brackets or a domain/IPv4.
// https://url.spec.whatwg.org/#host-parsing
func ParseHost(input string) (Host, error) {
	if strings.HasPrefix(input, "[") {
		if !strings.HasSuffix(input, "]") {
			return Host{}, ErrInvalidIPv6Address
		}
		addr, err := parseIPv6Addr(input[1 : len(input)-1])
		if err != nil {
			return Host{}, err
		}
		return Host{Kind: HostIPv6, IPv6: addr}, nil
	}
	decoded := PercentDecode([]byte(input))
	domain, ok := domainToASCIIBytes(decoded, asciiDenyListURL)
	if !ok {
		return Host{}, ErrIdnaError
	}
	if domain == "" {
		return Host{}, ErrEmptyHost
	}
	if endsInANumber(domain) {
		addr, err := parseIPv4Addr(domain)
		if err != nil {
			return Host{}, err
		}
		return Host{Kind: HostIPv4, IPv4: addr}, nil
	}
	return Host{Kind: HostDomain, Domain: domain}, nil
}

// ParseOpaqueHost parses an opaque (non-special) host.
// https://url.spec.whatwg.org/#concept-opaque-host-parser
func ParseOpaqueHost(input string) (Host, error) {
	if strings.HasPrefix(input, "[") {
		if !strings.HasSuffix(input, "]") {
			return Host{}, ErrInvalidIPv6Address
		}
		addr, err := parseIPv6Addr(input[1 : len(input)-1])
		if err != nil {
			return Host{}, err
		}
		return Host{Kind: HostIPv6, IPv6: addr}, nil
	}
	for i := 0; i < len(input); i++ {
		switch input[i] {
		case 0, '\t', '\n', '\r', ' ', '#', '/', ':', '<', '>', '?', '@', '[', '\\', ']', '^', '|':
			return Host{}, ErrInvalidDomainCharacter
		}
	}
	return Host{Kind: HostDomain, Domain: UTF8PercentEncode(input, Controls)}, nil
}

func writeIPv6(pieces *[8]uint16, b *strings.Builder) {
	compressStart, compressEnd := longestZeroSequence(pieces)
	i := 0
	for i < 8 {
		if i == compressStart {
			b.WriteByte(':')
			if i == 0 {
				b.WriteByte(':')
			}
			if compressEnd < 8 {
				i = compressEnd
			} else {
				break
			}
		}
		b.WriteString(strconv.FormatUint(uint64(pieces[i]), 16))
		if i < 7 {
			b.WriteByte(':')
		}
		i++
	}
}

func longestZeroSequence(pieces *[8]uint16) (int, int) {
	longest := -1
	longestLen := -1
	start := -1
	finish := func(end int) {
		if start >= 0 {
			l := end - start
			if l > longestLen {
				longest = start
				longestLen = l
			}
		}
	}
	for i := 0; i < 8; i++ {
		if pieces[i] == 0 {
			if start < 0 {
				start = i
			}
		} else {
			finish(i)
			start = -1
		}
	}
	finish(8)
	if longestLen < 2 {
		return -1, -2
	}
	return longest, longest + longestLen
}

func endsInANumber(input string) bool {
	parts := strings.Split(input, ".")
	last := parts[len(parts)-1]
	if last == "" {
		if len(parts) < 2 {
			return false
		}
		last = parts[len(parts)-2]
	}
	if last != "" {
		allDigit := true
		for i := 0; i < len(last); i++ {
			if last[i] < '0' || last[i] > '9' {
				allDigit = false
				break
			}
		}
		if allDigit {
			return true
		}
	}
	_, _, ok := parseIPv4Number(last)
	return ok
}

// parseIPv4Number mirrors url-2.5.9 parse_ipv4number.
// Returns (value, overflow, ok).
func parseIPv4Number(input string) (uint32, bool, bool) {
	if input == "" {
		return 0, false, false
	}
	var r uint32 = 10
	if strings.HasPrefix(input, "0x") || strings.HasPrefix(input, "0X") {
		input = input[2:]
		r = 16
	} else if len(input) >= 2 && input[0] == '0' {
		input = input[1:]
		r = 8
	}
	if input == "" {
		return 0, false, true
	}
	for i := 0; i < len(input); i++ {
		c := input[i]
		switch r {
		case 8:
			if c < '0' || c > '7' {
				return 0, false, false
			}
		case 10:
			if c < '0' || c > '9' {
				return 0, false, false
			}
		case 16:
			if !isASCIIHexDigit(c) {
				return 0, false, false
			}
		}
	}
	v, err := strconv.ParseUint(input, int(r), 32)
	if err != nil {
		// Overflow (syntax already validated above).
		return 0, true, true
	}
	return uint32(v), false, true
}

func isASCIIHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'F') || (b >= 'a' && b <= 'f')
}

func parseIPv4Addr(input string) ([4]byte, error) {
	parts := strings.Split(input, ".")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return [4]byte{}, ErrInvalidIPv4Address
	}
	if len(parts) == 0 {
		return [4]byte{}, ErrInvalidIPv4Address
	}
	numbers := make([]uint32, 0, len(parts))
	for _, part := range parts {
		n, overflow, ok := parseIPv4Number(part)
		if !ok || overflow {
			return [4]byte{}, ErrInvalidIPv4Address
		}
		numbers = append(numbers, n)
	}
	ipv4 := numbers[len(numbers)-1]
	numbers = numbers[:len(numbers)-1]
	if ipv4 > (math.MaxUint32 >> (8 * uint32(len(numbers)))) {
		return [4]byte{}, ErrInvalidIPv4Address
	}
	for _, n := range numbers {
		if n > 255 {
			return [4]byte{}, ErrInvalidIPv4Address
		}
	}
	for i, n := range numbers {
		ipv4 += n << (8 * (3 - uint32(i)))
	}
	return [4]byte{byte(ipv4 >> 24), byte(ipv4 >> 16), byte(ipv4 >> 8), byte(ipv4)}, nil
}

func parseIPv6Addr(input string) ([8]uint16, error) {
	length := len(input)
	if length < 2 {
		return [8]uint16{}, ErrInvalidIPv6Address
	}
	var pieces [8]uint16
	isIPv4 := false
	piecePointer := 0
	compressPointer := -1
	i := 0

	if input[0] == ':' {
		if input[1] != ':' {
			return [8]uint16{}, ErrInvalidIPv6Address
		}
		i = 2
		piecePointer = 1
		compressPointer = 1
	}

	for i < length {
		if piecePointer == 8 {
			return [8]uint16{}, ErrInvalidIPv6Address
		}
		if input[i] == ':' {
			if compressPointer >= 0 {
				return [8]uint16{}, ErrInvalidIPv6Address
			}
			i++
			piecePointer++
			compressPointer = piecePointer
			continue
		}
		start := i
		end := start + 4
		if end > length {
			end = length
		}
		var value uint16
		for i < end {
			d, ok := fromHexDigit(input[i])
			if !ok {
				break
			}
			value = value*0x10 + uint16(d)
			i++
		}
		if i < length {
			switch input[i] {
			case '.':
				if i == start {
					return [8]uint16{}, ErrInvalidIPv6Address
				}
				i = start
				if piecePointer > 6 {
					return [8]uint16{}, ErrInvalidIPv6Address
				}
				isIPv4 = true
			case ':':
				i++
				if i == length {
					return [8]uint16{}, ErrInvalidIPv6Address
				}
			default:
				return [8]uint16{}, ErrInvalidIPv6Address
			}
		}
		if isIPv4 {
			break
		}
		pieces[piecePointer] = value
		piecePointer++
	}

	if isIPv4 {
		if piecePointer > 6 {
			return [8]uint16{}, ErrInvalidIPv6Address
		}
		numbersSeen := 0
		for i < length {
			if numbersSeen > 0 {
				if numbersSeen < 4 && i < length && input[i] == '.' {
					i++
				} else {
					return [8]uint16{}, ErrInvalidIPv6Address
				}
			}
			ipv4Piece := -1
			for i < length {
				c := input[i]
				if c < '0' || c > '9' {
					break
				}
				digit := int(c - '0')
				if ipv4Piece == -1 {
					ipv4Piece = digit
				} else if ipv4Piece == 0 {
					return [8]uint16{}, ErrInvalidIPv6Address
				} else {
					ipv4Piece = ipv4Piece*10 + digit
					if ipv4Piece > 255 {
						return [8]uint16{}, ErrInvalidIPv6Address
					}
				}
				i++
			}
			if ipv4Piece < 0 {
				return [8]uint16{}, ErrInvalidIPv6Address
			}
			pieces[piecePointer] = pieces[piecePointer]*0x100 + uint16(ipv4Piece)
			numbersSeen++
			if numbersSeen == 2 || numbersSeen == 4 {
				piecePointer++
			}
		}
		if numbersSeen != 4 {
			return [8]uint16{}, ErrInvalidIPv6Address
		}
	}

	if i < length {
		return [8]uint16{}, ErrInvalidIPv6Address
	}

	if compressPointer >= 0 {
		swaps := piecePointer - compressPointer
		piecePointer = 7
		for swaps > 0 {
			j := compressPointer + swaps - 1
			pieces[piecePointer], pieces[j] = pieces[j], pieces[piecePointer]
			swaps--
			piecePointer--
		}
	} else if piecePointer != 8 {
		return [8]uint16{}, ErrInvalidIPv6Address
	}
	return pieces, nil
}
