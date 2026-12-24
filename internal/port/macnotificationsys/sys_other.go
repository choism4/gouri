//go:build !darwin || ios

// Copyright Felix Döring, Hendrik Sollich
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Stub for non-macOS targets; mac-notification-sys is cfg(target_os = "macos").

package macnotificationsys

func sysGetBundleIdentifier(string) (string, bool) { return "", false }
func sysSetApplication(string) bool                { return false }
func sysSetupDelegate()                            {}
func sysSendNotification(string, string, string, map[string]string, [16]byte, bool) {
}
