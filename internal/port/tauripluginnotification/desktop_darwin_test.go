//go:build darwin && !ios

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginnotification

import (
	"errors"
	"testing"
)

// In development there is no bundle whose identifier the notification centre knows.
func TestBundleIdentifier(t *testing.T) {
	real := setApplication
	defer func() { setApplication = real }()
	var got string
	// It fails for every notification after the first, which is no reason not to show one.
	setApplication = func(id string) error { got = id; return errors.New("already set") }
	for _, c := range []struct {
		dev  bool
		want string
	}{{true, "com.apple.Terminal"}, {false, "com.example.app"}} {
		n, err := impNotification{identifier: "com.example.app", isDev: c.dev}.build()
		if err != nil || n == nil || got != c.want {
			t.Errorf("dev = %v: %q, %v, want %q", c.dev, got, err, c.want)
		}
	}
}

// stubApplication keeps the process its own bundle identifier.
func stubApplication(t *testing.T) {
	real := setApplication
	t.Cleanup(func() { setApplication = real })
	setApplication = func(string) error { return nil }
}
