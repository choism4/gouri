// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/custom_protocol_workaround.rs.
//
// Upstream compiles this module under #[cfg(any(target_os = "windows", target_os = "android"))].
// This Go translation has no build tag so shared code and cross-platform tests
// can use it on every system.

package wry

import "strings"

// - WebView2 supports non-standard protocols only on Windows 10+, so we have to use a workaround.
//   See https://github.com/MicrosoftEdge/WebView2Feedback/issues/73
// - On Android, there's no API for registering custom protocols, so this workaround is also used.
//
// The process looks like this:
//
// 1. Use ApplyURIWorkAround to convert the URI we want to navigate to
// 2. Intercept http(s) requests, test the request URI against IsWorkAroundURI,
//    if it matches, we apply RevertURIWorkAround to the URI and feed it to the custom protocol handler

// IsWorkAroundURI reports whether uri is a work around URI for this protocol
// which starts with "{httpOrHTTPS}://{protocol}.".
//
// Matching is a literal, case-sensitive prefix check, matching upstream's
// strip_prefix chain.
func IsWorkAroundURI(uri, httpOrHTTPS, protocol string) bool {
	rest, ok := strings.CutPrefix(uri, httpOrHTTPS)
	if !ok {
		return false
	}
	rest, ok = strings.CutPrefix(rest, "://")
	if !ok {
		return false
	}
	rest, ok = strings.CutPrefix(rest, protocol)
	if !ok {
		return false
	}
	_, ok = strings.CutPrefix(rest, ".")
	return ok
}

// ApplyURIWorkAround converts "{protocol}://localhost/abc" to
// "{httpOrHTTPS}://{protocol}.localhost/abc".
//
// Upstream quirk: uses str::replace (ReplaceAll), so every occurrence of
// "{protocol}://" in uri is replaced, not only a leading scheme prefix.
func ApplyURIWorkAround(uri, httpOrHTTPS, protocol string) string {
	return strings.ReplaceAll(
		uri,
		OriginalURIPrefix(protocol),
		WorkAroundURIPrefix(httpOrHTTPS, protocol),
	)
}

// RevertURIWorkAround converts "{httpOrHTTPS}://{protocol}.localhost/abc" back
// to "{protocol}://localhost/abc".
//
// Upstream quirk: uses str::replace (ReplaceAll), so every occurrence of
// "{httpOrHTTPS}://{protocol}." in uri is replaced, not only a leading prefix.
func RevertURIWorkAround(uri, httpOrHTTPS, protocol string) string {
	return strings.ReplaceAll(
		uri,
		WorkAroundURIPrefix(httpOrHTTPS, protocol),
		OriginalURIPrefix(protocol),
	)
}

// OriginalURIPrefix returns "{protocol}://".
func OriginalURIPrefix(protocol string) string {
	return protocol + "://"
}

// WorkAroundURIPrefix returns "{httpOrHTTPS}://{protocol}.".
func WorkAroundURIPrefix(httpOrHTTPS, protocol string) string {
	return httpOrHTTPS + "://" + protocol + "."
}
