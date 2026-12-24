//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (Windows).

package tauripluginnotification

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/notifyrust"
)

type platformTracker struct{}

func configurePlatformNotification(n *notifyrust.Notification, identifier string, _ bool) error {
	exe, err := os.Executable()
	if err != nil {
		return Error{Cause: err}
	}
	currDir := filepath.Dir(exe)
	sep := string(os.PathSeparator)
	// Set System.AppUserModel.ID only when running the installed app, matching desktop.rs.
	if !strings.HasSuffix(currDir, sep+"target"+sep+"debug") &&
		!strings.HasSuffix(currDir, sep+"target"+sep+"release") {
		n.AppID(identifier)
	}
	return nil
}

func (imp impNotification) showOrTrack(s *shared, _ int32, data any, report bool, _ func()) error {
	n, err := imp.build()
	if err != nil {
		return err
	}
	if report {
		go waitForAction(n, s, data)
		return nil
	}
	go func() {
		h, serr := n.Show()
		if serr == nil && h != nil {
			h.Close()
		}
	}()
	return nil
}

func waitForAction(n *notifyrust.Notification, s *shared, data any) {
	h, err := n.Show()
	if err != nil || h == nil {
		return
	}
	_ = h.WaitForResponse(func(resp notifyrust.NotificationResponse) {
		var action string
		switch resp.Kind {
		case notifyrust.NotificationResponseDefault:
			action = "tap"
		case notifyrust.NotificationResponseAction:
			action = resp.Value
		default:
			return
		}
		s.dispatch(performedPayload(action, data))
	})
}

func closeTracked(*shared, []int32) {}
