//go:build (!darwin || ios) && !windows && (!linux || android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginnotification

import "github.com/choism4/gouri/internal/port/notifyrust"

type platformTracker struct{}

func configurePlatformNotification(*notifyrust.Notification, string, bool) error { return nil }
func (impNotification) showOrTrack(*shared, func()) error {
	return nil
}
func closeTracked(*shared, func(int32) bool) {}
