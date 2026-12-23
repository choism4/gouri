// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in muda: the package comment, and the part of objc2 that the other files use.

// Package macos translates src/platform_impl/macos of muda 0.20.0: the NSMenu and NSMenuItem side of
// menus. Nothing in the runtime uses it yet.
//
// # Instances
//
// An NSMenuItem can be in one NSMenu only, and an NSMenu can be the submenu of one item only. An item of
// muda can be in many menus. So every parent NSMenu gets instances of its own, filed under the number of
// that NSMenu. A submenu that is in two menus has three NSMenus: one per parent, and one for use as a
// context menu.
//
// # Ownership
//
// "owned" is a retain that is released exactly once.
//
//	object                  created by             owned by                              released
//	----------------------  ---------------------  ------------------------------------  ----------------------------------
//	NSMenu of a Menu,       NewMenu, NewSubmenu    its nsMenuRef in the native object    Close of the native object
//	context NSMenu                                 NSApplication, while it is the menu   Destroy clears that slot first
//	                                               bar
//	NSMenu per parent of    createNSSubmenu        an nsMenuRef in nsMenus[parent]       removal from the parent, or
//	a submenu                                                                            Destroy of the parent
//	                                               its NSMenuItem                        with that item
//	                                               NSApplication, as Windows or Help     Destroy of the submenu clears the
//	                                               menu                                  slot
//	Services NSMenu         createNSPredefinedItem its NSMenuItem                        with that item
//	                                               NSApplication                         removal of the item, or the next
//	                                                                                     Services item
//	MudaMenuDelegate        newNsMenuRef           each nsMenuRef, together with the     with the nsMenuRef
//	                                               NSMenu. The NSMenu points back
//	                                               weakly
//	NSMenuItem              createNS…              nsMenuItems[parent]                   removal from the parent, or
//	                                                                                     Destroy of the parent
//	                                               the NSMenu it is in                   removeItemAtIndex:, or with it
//	*PlatformMenuItem       NewMenuItem,           the muda item                         its last Close
//	                        NewSubmenu             the muda children lists               removal, or Close of the parent
//	                                               owners[NSMenuItem], if the item       dealloc of that NSMenuItem
//	                                               answers clicks itself
//	NSImage, strings, font  each call              nobody after the call; the menu       end of the call
//	                                               item keeps what it needs
//
// An NSMenuItem that answers clicks is its own target. A target is not retained, so there is no cycle in
// Objective-C. There is one through Go: the PlatformMenuItem owns its instances, and each instance owns
// the PlatformMenuItem. Removal breaks it. Upstream has the same cycle through an instance variable. Here
// the entry in owners takes the place of that variable, and dealloc removes it.
//
// The state of a menu item is never owned from here. The action of a click has a weak reference. So a
// click on an NSMenuItem that AppKit still shows after its item was closed sends the event, and changes
// no state.
//
// # Threads
//
// Everything belongs to the main thread. Only DispatchOnMainThread may be called from elsewhere. Creating
// a native object off the main thread panics as upstream, because the constructors of muda return no
// error; attaching there is an error.
//
// # Reentrancy
//
// addItem:, removeItemAtIndex:, setTitle: and the like post notifications before they return, a context
// menu runs a nested event loop, and a click calls the event handler of the application. Upstream panics
// if such code changes the item that is being worked on, because it is borrowed. Here
//
//   - attaching an item that is just being attached, or whose children are just changing, fails with
//     muda.ErrBusy;
//   - a child that is removed from a submenu while an instance of that submenu is being created is
//     removed from the new instance as well, before that is among the instances of the submenu;
//   - an instance that was removed meanwhile gets no new children;
//   - if one of the instances of a new child cannot be created, because such code changed the child, the
//     others are taken back, so that the child is in none of the menus as it is not in the list;
//   - setters hold every instance until they are done. An instance that is just being created keeps the
//     text, icon and so on that it was started with.
package macos

// id is an Objective-C object or class, 0 for nil.
type id uintptr

// sel is the name of a selector, empty for none.
type sel string

type (
	nsPoint struct{ x, y float64 }
	nsSize  struct{ width, height float64 }
	nsRect  struct {
		origin nsPoint
		size   nsSize
	}
	nsRange struct{ location, length int }
)

// appKit is every native call of this package. Arguments are id, sel, bool, int, uint64, float64, nsSize,
// nsPoint, nsRange, string (passed as an NSString) and []byte (passed as NSData).
//
// All calls but dispatchMain are made inside pool. What a method returns lives until the end of the pool
// at least, unless it is freed by a later call: retain what is used after a call that can run other code.
type appKit interface {
	isMainThread() bool
	// dispatchMain runs fn on the main thread later.
	dispatchMain(fn func())
	// pool runs fn in an autorelease pool.
	pool(fn func())

	class(name string) id
	// constant is the value of an exported NSString constant.
	constant(symbol string) id
	retain(id)
	release(id)
	goString(id) (string, bool)

	send(to id, s sel, args ...any) id
	sendBool(to id, s sel, args ...any) bool
	sendInt(to id, s sel, args ...any) int
	sendFloat(to id, s sel, args ...any) float64
	sendPoint(to id, s sel, args ...any) nsPoint
	sendSize(to id, s sel, args ...any) nsSize
	sendRect(to id, s sel, args ...any) nsRect
}

// The two classes that the implementation of appKit defines. Their methods call the native* functions of
// the Backend.
const (
	classMenuItem     = "MudaMenuItem"
	classMenuDelegate = "MudaMenuDelegate"
)

// Names of the methods of classMenuItem.
const (
	selCustomAction         sel = "customAction:"
	selCustomShowAboutPanel sel = "customShowAboutPanel:"
)
