//go:build windows

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginnotification

import "testing"

// stubApplication has nothing to replace: the AppUserModelID is a field of the notification here.
func stubApplication(*testing.T) {}
