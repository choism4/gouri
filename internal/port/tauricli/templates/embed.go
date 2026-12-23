// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Package templates embeds the upstream tauri-cli 2.12.6 templates,
// including dotfiles (via `all:`).
package templates

import "embed"

// Mobile holds templates/mobile/{android,ios} verbatim from tauri-cli 2.12.6.
//
//go:embed all:mobile/android all:mobile/ios
var Mobile embed.FS

// Plugin holds templates/plugin verbatim from tauri-cli 2.12.6.
//
//go:embed all:plugin
var Plugin embed.FS
