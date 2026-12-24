//go:build !windows

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package winrtnotification

func isNewerThanWindows81() bool { return true }
