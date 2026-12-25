//go:build (!darwin || ios) && !windows && (!linux || android)

// Copyright (c) 2017 Hendrik Sollich
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package notifyrust

// NotificationHandle is a stub handle on unsupported platforms.
type NotificationHandle struct{}

func showNotification(*Notification) (*NotificationHandle, error) {
	return nil, Error{Kind: ErrorKindImplementationMissing}
}

func (*NotificationHandle) WaitForAction(fn func(string))                    { fn("__closed") }
func (*NotificationHandle) WaitForResponse(func(NotificationResponse)) error { return nil }
func (*NotificationHandle) OnClose(func(CloseReason))                        {}
func (*NotificationHandle) Close()                                           {}
