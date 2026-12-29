// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tray-icon: the package comment, and the part of objc2 that the other files use.

// Package macos translates src/platform_impl/macos of tray-icon 0.25.1: the NSStatusItem behind a tray
// icon, and the view on top of its button that gets the mouse. Nothing in the runtime uses it yet.
//
// # Ownership
//
// "owned" is a retain that is released exactly once.
//
//	object                created by          owned by                          released
//	--------------------  ------------------  --------------------------------  ------------------------------
//	NSStatusItem          create              TrayIcon.nsStatusItem             SetVisible(false), Close
//	                                          trayTarget.statusItem             dealloc of the TaoTrayTarget
//	                                          each StatusItem                   its Close
//	TaoTrayTarget, view   create              TrayIcon.trayTarget               SetVisible(false), Close
//	                                          the button, its superview         removeFromSuperview
//	trayTarget, Go        create              Backend.targets                   dealloc of the TaoTrayTarget
//	NSMenu of the menu    package muda        trayTarget.menu                   SetMenu, dealloc of the
//	                                                                            TaoTrayTarget
//	                                          NSStatusItem, while it is open    setMenu: nil
//	muda.ContextMenu      its caller          attrs.Menu, an owner of its own   SetMenu, Close
//	trayicon.Icon         its caller          attrs.Icon, an owner of its own   SetIcon…, Close
//	NSImage               each call           nobody after the call; the        end of the call
//	                                          button keeps it
//	button, window,       AppKit              nobody                            not at all; held where code of
//	strings                                                                     the application can run
//
// The status bar does not own the status item: it shows it for as long as somebody else does. So when
// creating fails, releasing the item is enough to take it away.
//
// The strings of the attributes are copies: what the caller does with its pointers later changes nothing.
//
// The status item owns its button, the button owns the view, and the view owns the status item. Upstream
// has the same cycle. Taking the view out of the button breaks it.
//
// trayTarget is the instance variable of upstream. It lives in a map until dealloc.
//
// # Threads
//
// Everything belongs to the main thread. Elsewhere every call is refused with trayicon.ErrNotMainThread and
// does nothing. Only the last Close is not, because there would be nobody left to try again: it leaves the
// release to the main thread. The same holds for StatusItem.Close.
//
// # Reentrancy
//
// The event handler of the application runs inside mouseDown: and the other methods of the view, and a
// menu runs a nested event loop inside performClick:. In both the application can change, hide or close
// the tray icon. So the methods of the view hold the view until they return, and with it the status item.
// As upstream, a click whose handler closed the tray icon goes on with the old status item, and opens its
// menu if there is one.
package macos

// id is an Objective-C object or class, 0 for nil.
type id uintptr

// sel is the name of a selector.
type sel string

type (
	nsPoint struct{ x, y float64 }
	nsSize  struct{ width, height float64 }
	nsRect  struct {
		origin nsPoint
		size   nsSize
	}
)

// appKit is every native call of this package. Arguments are id, sel, bool, int, uint64, float64, nsSize,
// nsRect, string (passed as an NSString) and []byte (passed as NSData).
//
// All calls are made inside pool. What a method returns lives until the end of the pool at least, unless
// it is freed by a later call: retain what is used after a call that can run other code.
type appKit interface {
	isMainThread() bool
	// dispatchMain runs fn on the main thread later. It may be called on any thread, outside of a pool.
	dispatchMain(fn func())
	// pool runs fn in an autorelease pool.
	pool(fn func())

	class(name string) id
	constant(symbol string) id
	retain(id)
	release(id)

	send(to id, s sel, args ...any) id
	sendInt(to id, s sel, args ...any) int
	sendFloat(to id, s sel, args ...any) float64
	sendPoint(to id, s sel, args ...any) nsPoint
	sendSize(to id, s sel, args ...any) nsSize
	sendRect(to id, s sel, args ...any) nsRect

	// superUpdateTrackingAreas is updateTrackingAreas of NSView.
	superUpdateTrackingAreas(view id)
	// mainDisplayPixelsHigh is CGDisplayPixelsHigh(CGMainDisplayID()).
	mainDisplayPixelsHigh() int
}

// classTrayTarget is the class that the implementation of appKit defines, an NSView. Its methods call the
// native* functions of the Backend.
const classTrayTarget = "TaoTrayTarget"
