// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Package windows translates the Windows backend of muda 0.20.0: menu bars, context menus, their items,
// accelerators, icons and the dark menu bar. The runtime does not use it yet.
//
// NewBackend gives the backend for the shared package. What muda has on Windows only, such as
// Menu::init_for_hwnd, are functions here (items.go). Every system call goes through Sys, so all files
// but sys_windows.go compile and are tested on every system.
//
// # Ownership
//
// Everything belongs to the thread that made it. The owner in this table is who releases the object, and
// "gone" means that Windows has destroyed it first.
//
//	Object                         Owner upstream                    Owner here, and what releases it
//	-----------------------------  --------------------------------  ------------------------------------------
//	HMENU of the bar and of the    PlatformMenu, PlatformMenuItem    container, one per handle. Close destroys
//	popup, for menu and submenu    (destroy_containers in Drop)      it, after taking out rows that are left.
//	                                                                 It has a tag in its MENUINFO, so that
//	                                                                 a gone one is known and not passed on.
//	Menu bar on a window           hwnds: HashMap<HWND, WindowState> windowSet of window. Leaves with
//	                                                                 RemoveForHwnd, Close, or the window.
//	Window                         nobody: the HWND is kept as a     window, counted by the places that store
//	                               number                            it. Never destroyed here, only watched.
//	Subclasses 200 and 202 of a    subclassed_windows, dwRefData is  subclassedWindows. dwRefData is a number
//	window, and their data         the address of the menu           that is never used twice; after Close it
//	                                                                 leads nowhere and messages pass.
//	Subclass that watches          (none)                            window; the last release removes it,
//	                                                                 or Windows with the window.
//	HACCEL                         AcceleratorTable, an Rc in the    acceleratorTable, counted the same way.
//	                               menu and every item below it      Replaced on every change.
//	HBITMAP of an icon             Owned<HBITMAP> in the item        ownedBitmap in the item. Replaced after
//	                                                                 all rows show the new one; deleted with
//	                                                                 the item, which its menus keep alive.
//	HICON                          Arc<RaiiIcon>                     muda.Icon counts; Close destroys it.
//	HBRUSH, two                    thread_local, until the thread    the process, never released
//	                               ends
//	DC and memory DC               the function                      the function. Quirk: hwndDPI keeps the
//	                                                                 one it takes on Windows 8 and older.
//	Command id                     COUNTER, from 1000, never used    the same. That of a submenu is the number
//	                               again                             of its HMENU.
//	Item in a menu                 children: Vec<Rc<RefCell<..>>>    children, a muda.PlatformItemRef each
//	Menu in an item                parents: the HMENU, and a Weak    parents: the container, and the windowSet,
//	                               to the windows of the menu        which is empty after the menu is closed
//	State of an item, on a click   Weak in MenuItemAction            the same
//	Window of the about dialog     nobody                            window, kept until the window is gone
//
// What happens to them:
//
//   - An item is removed: both rows go, the menu bars are redrawn, the item forgets the two menus and
//     leaves the accelerator tables it is in through no other menu. Then the menu gives up its owner, and
//     that may be the last one.
//   - A menu is closed: it leaves its windows, then the subclasses go, the accelerator tables of the items,
//     the rows, the parents of the items, and last the two menus. Submenus in it live on.
//   - Something is closed from inside a callback, in a message that one of the calls here sends: a menu
//     that is running a method stays in memory until that returns (muda.Menu.WithPlatform and the owners
//     of the shared package). After every call that can send a message the code looks again whether the
//     window and the menu are still there. The subclass procedure looks the menu up again by its number.
//   - A window is destroyed first: Windows destroys the menu that is its bar at that moment and the menus of
//     the submenus in it, which are the ones that open in the popup menu and in every other menu. But of a
//     menu that a row or another window still has, only the number is gone, and the menus in it live until
//     that row or window lets go. Nobody can keep a list of that from outside, so container.alive asks
//     Windows, each time. A hidden menu bar survives. Upstream keeps the dead handles; its calls with them
//     fail, and those are left out here. What can be observed is the same: the menu can be put on another
//     window without an error, and nothing is shown.
//   - Windows gives a number to something else later: nothing is found by a number alone. A window is only
//     what is watched under the number now. A menu is only used if it has the tag. The number of a dead
//     submenu still finds its row in other menus, so no new menu here gets that number while the submenu
//     exists (newContainer), and the submenu is attached again as an ordinary row, which is what Windows
//     makes of a dead handle.
//
// # Reentrancy
//
// SetMenu, DrawMenuBar, SendMessageW, ShowWindow, SetForegroundWindow and TrackPopupMenu run window
// procedures before they return, and TrackPopupMenu runs a message loop. DrawMenuBar is the last step
// wherever upstream has it earlier (attach_item), so that a handler finds the change complete. A
// change of an item that is being changed is ErrBusy (PlatformItemRef.WithMut), and a click on such a
// check item does nothing. No lock is held in any system call.
//
// # Departures
//
// Each is where upstream uses memory or handles after their end, or panics:
//
//   - Handles that Windows has destroyed are not used, see above. Upstream reaches the new owner of the
//     number: another window gets its messages, another menu its rows.
//   - The menu is found from the subclass by a number, not by its address, so a message after Close is safe.
//   - A menu that is destroyed takes out rows that RemoveMenu left behind, as DestroyMenu would destroy a
//     submenu that is still in use elsewhere.
//   - InitForHwnd fails for a window that does not take the subclass that watches it, one of another thread
//     for example. It could not be told from the next window with its number. If only the subclass with the
//     menu is refused, it does what upstream does: the menu is shown, and its items do nothing.
//   - Upstream has no tags, so nothing can go wrong with them. Here a menu that does not take its tag is
//     not made (ErrMenuNotMarked). While Windows does not tell the tag of a menu that is there, attaching,
//     showing and a new icon fail (ErrMenuNotChecked), other changes leave that menu out and log it, and a
//     closed menu is destroyed when the next one is made. The bitmap of a row that could not be removed
//     lives as long as that menu.
//   - A click on a check item that is being changed does nothing and is logged. On another item it sends the
//     event. Upstream panics for both, for the other one if the busy item comes first in the menu.
//   - The AND mask of an icon with a width of 1 is made as long as CreateIcon reads it. Upstream lets it read
//     past the end.
//   - A panic in a handler does not leave the window procedure; it is logged and the message passes on.
//     That does not hold for a nil pointer in a handler: Windows reports it on the stack of the goroutine,
//     and Go 1.26 ends the process if there is too little room below. This was seen on a Windows runner.
//   - Of two items with the same accelerator the older one gets it. Upstream leaves it to a HashMap.
//   - The brushes live as long as the process.
package windows
