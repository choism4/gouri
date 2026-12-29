// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/mime_type.rs.
// Uses internal/port/infer (translated from infer 0.22.0).

package tauriutils

import (
	"strings"

	"github.com/choism4/gouri/internal/port/infer"
	"github.com/choism4/gouri/internal/port/semver"
)

const mimeTypePlain = "text/plain"

// MimeType represents web-compatible MIME types matching tauri_utils::mime_type::MimeType.
type MimeType uint8

const (
	MimeCss MimeType = iota
	MimeCsv
	MimeHtml
	MimeIco
	MimeJs
	MimeJson
	MimeJsonld
	MimeMp4
	MimeOctetStream
	MimeRtf
	MimeSvg
	MimeTxt
)

// String implements fmt.Stringer matching Display for MimeType.
func (m MimeType) String() string {
	switch m {
	case MimeCss:
		return "text/css"
	case MimeCsv:
		return "text/csv"
	case MimeHtml:
		return "text/html"
	case MimeIco:
		return "image/vnd.microsoft.icon"
	case MimeJs:
		return "text/javascript"
	case MimeJson:
		return "application/json"
	case MimeJsonld:
		return "application/ld+json"
	case MimeMp4:
		return "video/mp4"
	case MimeOctetStream:
		return "application/octet-stream"
	case MimeRtf:
		return "application/rtf"
	case MimeSvg:
		return "image/svg+xml"
	case MimeTxt:
		return mimeTypePlain
	default:
		return "application/octet-stream"
	}
}

func (p MimeParser) suffix(uri string) string {
	idx := strings.LastIndexByte(uri, '.')
	var s string
	if idx < 0 {
		s = uri
	} else {
		s = uri[idx+1:]
	}
	if p.caseSensitive {
		return s
	}
	return asciiLower(s)
}

func asciiLower(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b == nil {
				b = []byte(s)
			}
			b[i] = c + 0x20
		}
	}
	if b == nil {
		return s
	}
	return string(b)
}

func mimeFromKnownExtension(suffix string) (MimeType, bool) {
	switch suffix {
	case "css", "less", "sass", "styl":
		return MimeCss, true
	case "csv":
		return MimeCsv, true
	case "html":
		return MimeHtml, true
	case "ico":
		return MimeIco, true
	case "js", "mjs":
		return MimeJs, true
	case "json":
		return MimeJson, true
	case "jsonld":
		return MimeJsonld, true
	case "mp4":
		return MimeMp4, true
	case "rtf":
		return MimeRtf, true
	case "svg":
		return MimeSvg, true
	case "txt":
		return MimeTxt, true
	default:
		return 0, false
	}
}

func mimeFromSuffix(suffix string, fallback MimeType) MimeType {
	if suffix == "bin" {
		return MimeOctetStream
	}
	if m, ok := mimeFromKnownExtension(suffix); ok {
		return m
	}
	return fallback
}

func (m MimeType) isText() bool {
	switch m {
	case MimeCss, MimeCsv, MimeHtml, MimeJs, MimeJson, MimeJsonld, MimeSvg, MimeTxt:
		return true
	default:
		return false
	}
}

// ParseMimeTypeFromURI mirrors MimeType::parse_from_uri.
func ParseMimeTypeFromURI(uri string) MimeType {
	return ParseMimeTypeFromURIWithFallback(uri, MimeHtml)
}

// ParseMimeTypeFromURIWithFallback mirrors MimeType::parse_from_uri_with_fallback.
func ParseMimeTypeFromURIWithFallback(uri string, fallback MimeType) MimeType {
	return mimeFromSuffix(MimeParser{}.suffix(uri), fallback)
}

// ParseMimeType mirrors MimeType::parse.
func ParseMimeType(content []byte, uri string) string {
	return ParseMimeTypeWithFallback(content, uri, MimeHtml)
}

// ParseMimeTypeWithFallback mirrors MimeType::parse_with_fallback.
func ParseMimeTypeWithFallback(content []byte, uri string, fallback MimeType) string {
	return MimeParser{}.parse(content, uri, fallback)
}

// MimeParser follows the tauri-utils version resolved by the source app.
// Use the zero value for current behavior without a Cargo.lock.
type MimeParser struct {
	caseSensitive bool
	sniffText     bool
	detector      infer.Version
}

func MimeParserForVersion(version string) MimeParser {
	v, err := semver.ParseVersion(version)
	if err != nil {
		return MimeParser{}
	}
	before := func(minor, patch uint64) bool {
		return v.Compare(semver.Version{Major: 2, Minor: minor, Patch: patch}) < 0
	}
	p := MimeParser{caseSensitive: before(10, 3), sniffText: before(10, 4)}
	// tauri-utils depends on infer ^0.16, ^0.19 and ^0.22 respectively.
	switch {
	case before(2, 0):
		p.detector = infer.V016
	case before(10, 0):
		p.detector = infer.V019
	}
	return p
}

// Parse mirrors MimeType::parse for the selected release.
func (p MimeParser) Parse(content []byte, uri string) string {
	return p.parse(content, uri, MimeHtml)
}

func (p MimeParser) parse(content []byte, uri string, fallback MimeType) string {
	suffix := p.suffix(uri)
	if p.sniffText {
		// Before 2.10.4 only a literal .svg extension bypassed infer.
		if suffix == "svg" && len(uri) > len(suffix) {
			return MimeSvg.String()
		}
	} else if m, ok := mimeFromKnownExtension(suffix); ok && m.isText() {
		return m.String()
	}
	if typ, ok := p.detector.Get(content); ok && typ.MimeType != mimeTypePlain {
		return typ.MimeType
	}
	return mimeFromSuffix(suffix, fallback).String()
}
