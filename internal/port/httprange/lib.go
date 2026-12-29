// Copyright (c) 2016 Luka Zakrajšek
// SPDX-License-Identifier: MIT
//
// Translated from http-range 0.1.7, src/lib.rs.
//
// Package httprange translates http_range::HttpRange and HttpRangeParseError
// verbatim for use by internal/port/tauri/protocol/asset.go.

package httprange

import (
	"bytes"
	"errors"
	"math"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

const prefixLen = 6

func hasBytesUnit(header []byte) bool {
	if len(header) < prefixLen {
		return false
	}
	return ((header[0] | 0x20) == 'b') &&
		((header[1] | 0x20) == 'y') &&
		((header[2] | 0x20) == 't') &&
		((header[3] | 0x20) == 'e') &&
		((header[4] | 0x20) == 's') &&
		(header[5] == '=')
}

// ErrInvalidRange mirrors HttpRangeParseError::InvalidRange.
var ErrInvalidRange = errors.New("invalid range")

// ErrNoOverlap mirrors HttpRangeParseError::NoOverlap.
var ErrNoOverlap = errors.New("no overlap")

// HttpRange mirrors http_range::HttpRange.
type HttpRange struct {
	Start  uint64
	Length uint64
}

// Parser selects the unit spelling used by the source http-range crate.
// The zero value accepts a case-insensitive bytes unit.
type Parser struct{ exactUnit bool }

func ForVersion(version string) Parser {
	v, err := semver.ParseVersion(version)
	return Parser{exactUnit: err == nil && v.Compare(semver.Version{Minor: 1, Patch: 6}) < 0}
}

// Parse applies the selected unit rule before parsing the byte positions.
func (p Parser) Parse(header string, size uint64) ([]HttpRange, error) {
	if p.exactUnit && header != "" && !strings.HasPrefix(header, "bytes=") {
		return nil, ErrInvalidRange
	}
	return Parse(header, size)
}

// Parse mirrors HttpRange::parse.
func Parse(header string, size uint64) ([]HttpRange, error) {
	return ParseBytes([]byte(header), size)
}

// ParseBytes mirrors HttpRange::parse_bytes.
func ParseBytes(header []byte, size uint64) ([]HttpRange, error) {
	if len(header) == 0 {
		return []HttpRange{}, nil
	}
	if !hasBytesUnit(header) {
		return nil, ErrInvalidRange
	}

	noOverlap := false
	var ranges []HttpRange
	for _, part := range bytes.Split(header[prefixLen:], []byte{','}) {
		ra := trimSpaceTab(part)
		if len(ra) == 0 {
			continue
		}
		r, ok, err := parseSingleRange(ra, size)
		if err != nil {
			return nil, err
		}
		if !ok {
			noOverlap = true
			continue
		}
		ranges = append(ranges, r)
	}
	if noOverlap && len(ranges) == 0 {
		return nil, ErrNoOverlap
	}
	if ranges == nil {
		return []HttpRange{}, nil
	}
	return ranges, nil
}

func parseSingleRange(b []byte, size uint64) (HttpRange, bool, error) {
	idx := bytes.IndexByte(b, '-')
	if idx < 0 {
		return HttpRange{}, false, ErrInvalidRange
	}
	startBytes := trimSpaceTab(b[:idx])
	endBytes := trimSpaceTab(b[idx+1:])

	if len(startBytes) == 0 {
		if len(endBytes) == 0 || endBytes[0] == '-' {
			return HttpRange{}, false, ErrInvalidRange
		}
		length, ok := parseUint64Strict(endBytes)
		if !ok {
			return HttpRange{}, false, ErrInvalidRange
		}
		if length == 0 {
			return HttpRange{}, false, nil
		}
		if length > size {
			length = size
		}
		return HttpRange{Start: size - length, Length: length}, true, nil
	}

	start, ok := parseUint64Strict(startBytes)
	if !ok {
		return HttpRange{}, false, ErrInvalidRange
	}
	if start >= size {
		return HttpRange{}, false, nil
	}
	var length uint64
	if len(endBytes) == 0 {
		length = size - start
	} else {
		end, ok := parseUint64Strict(endBytes)
		if !ok {
			return HttpRange{}, false, ErrInvalidRange
		}
		if start > end {
			return HttpRange{}, false, ErrInvalidRange
		}
		if end >= size {
			end = size - 1
		}
		length = end - start + 1
	}
	return HttpRange{Start: start, Length: length}, true, nil
}

// trimSpaceTab mirrors http-range's SliceExt::trim (ONLY ' ' and '\t').
func trimSpaceTab(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t') {
		end--
	}
	return b[start:end]
}

// parseUint64Strict mirrors http-range's SliceExt::parse_u64 (ASCII digits only, checked overflow).
func parseUint64Strict(b []byte) (uint64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	var res uint64
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		if res > math.MaxUint64/10 {
			return 0, false
		}
		res *= 10
		d := uint64(c - '0')
		if res > math.MaxUint64-d {
			return 0, false
		}
		res += d
	}
	return res, true
}
