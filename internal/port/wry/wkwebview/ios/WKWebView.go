// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/ios/WKWebView.rs.
// The external method declarations bind through the SDK's WKWebView in
// webkit_ios.m. Only selectors wry calls cross the Go boundary.
package ios

type WKMediaPlaybackState int

const (
	PlaybackNone WKMediaPlaybackState = iota
	Playing
	Paused
	Suspended
)

type WKMediaCaptureState int

const (
	CaptureNone WKMediaCaptureState = iota
	Active
	Muted
)

type WKFullscreenState int

const (
	NotInFullscreen WKFullscreenState = iota
	EnteringFullscreen
	InFullscreen
	ExitingFullscreen
)

// WKWebView is borrowed for the duration of an input accessory callback.
type WKWebView uintptr

type UIViewAutoresizing uint

const (
	FlexibleWidth  UIViewAutoresizing = 1 << 1
	FlexibleHeight UIViewAutoresizing = 1 << 4
)
