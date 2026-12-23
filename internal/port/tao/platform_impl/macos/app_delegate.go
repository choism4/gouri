// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/app_delegate.rs.
package macos

import "github.com/choism4/gouri/internal/port/tao"

type ActivationPolicy int

const (
	Regular ActivationPolicy = iota
	Accessory
	Prohibited
)

type auxiliary struct {
	policy          ActivationPolicy
	visible, ignore bool
	lastShow        *tao.Instant
}

func (l *EventLoop) SetActivationPolicy(p ActivationPolicy) { l.aux.policy = p }
func (l *EventLoop) SetDockVisibility(v bool)               { l.aux.visible = v }
func (l *EventLoop) SetActivateIgnoringOtherApps(v bool)    { l.aux.ignore = v }
