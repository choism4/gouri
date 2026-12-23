// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/event_loop.rs.
// Only new/run entry guards and UIApplicationMain handoff. I2 owns the loop.
package ios

import "sync/atomic"

type Bootstrap struct{ started atomic.Bool }

type Host interface {
	IsMainThread() bool
	Prepare()
	SharedApplication() ID
	WillLaunch()
}

func (b *Bootstrap) Run(h Host, strings NSStringRust, api Frameworks) {
	AssertMainThread(h.IsMainThread(), "EventLoop can only be created on the main thread on iOS")
	if !b.started.CompareAndSwap(false, true) {
		panic("Only one EventLoop is supported on iOS")
	}
	h.Prepare()
	if h.SharedApplication() != 0 {
		panic("EventLoop cannot run after UIApplicationMain")
	}
	h.WillLaunch()
	delegate := strings.InitStr(strings.Alloc(), "AppDelegate")
	api.UIApplicationMain(0, 0, 0, delegate)
	panic("UIApplicationMain returned")
}
