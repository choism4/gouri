// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/updater.rs, for phones.

//go:build ios || android || (!darwin && !windows && !linux)

package tauripluginupdater

func (u *Update) installInner([]byte) error { return ErrUnsupportedOs }
