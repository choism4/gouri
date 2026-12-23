// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Package windows translates the Windows backend of tray-icon 0.25.1. The runtime does not use it yet.
//
// NewBackend gives the backend for the shared package. What tray-icon has on Windows only, such as
// Icon::from_path, is in lib.go. Every system call goes through Sys, so all files but sys_windows.go
// compile and are tested on every system.
//
// # Ownership
//
// Everything belongs to the thread that made it, which has to dispatch messages. On another one all calls
// are ErrNotMainThread and do nothing (CheckThread); Rust has a type there that is not Send. Only Close is
// not refused: it posts a message, and the window closes the icon on its own thread.
//
//	Object                       Owner upstream                     Owner here, and what releases it
//	---------------------------  ---------------------------------  ---------------------------------------
//	Hidden window                TrayIcon; DestroyWindow in Drop    the same, in Close. When someone else
//	                                                                destroyed it, trayUserData.gone is set
//	                                                                and nothing is sent to its number.
//	Icon of the taskbar          TrayIcon; NIM_DELETE in Drop       the same. The shell has its own copy of
//	                                                                the HICON and the tooltip.
//	TrayUserData                 the window, by address, until      the window, by a number that is never
//	                             WM_DESTROY                         used twice, until WM_DESTROY
//	Icon, menu and tooltip on    a Box, by address, which the       a number, which the window procedure
//	their way to the window      window procedure frees             takes; the sender gives up what is left
//	HICON                        Arc<RaiiIcon>, one in the data     trayicon.Icon counts; one owner in the
//	                             of the window                      data of the window
//	Menu                         TrayIcon, an Rc                    TrayIcon, an owner of its own
//	HMENU of the popup           the menu; the window has the       the same, replaced by SetMenu
//	                             number
//	Subclass 200 of the menu     TrayIcon attaches and detaches     the same
//	Timer 6007                   the window                         the window
//
// # Reentrancy
//
// Shell_NotifyIconW and SendMessageW run window procedures before they return, and TrackPopupMenu runs a
// message loop. An event handler runs inside the window procedure and may close the icon or change
// anything. No lock is held in a system call or a handler. After a handler the window procedure looks
// whether the icon is still there. An icon that is closed inside its own method, such as ShowMenu, is
// kept in memory until that returns (trayicon.TrayIcon); its menu ends with the window, and the calls
// after it reach a window that does not exist.
//
// # Departures
//
// Each is where upstream uses memory or handles after their end, or panics:
//
//   - The AND mask of an icon with a width of 1 is made as long as CreateIcon reads it. Upstream lets it
//     read past the end.
//   - Messages bring numbers and not addresses. A message from someone else, or a second one with the same
//     number, does nothing. Upstream reads and frees whatever address it has.
//   - After an event the window procedure stops if the handler has closed the icon. Upstream reads the data
//     that is freed by then, and may open the menu.
//   - When the window is gone, nothing is sent to its number, which may be that of another window. Upstream
//     sends it. What the shell is told is the same.
//   - When no window can be made, the icon and the menu are given up. Upstream leaks them.
//   - A menu that is closed or being changed is refused with an error by NewTrayIcon and SetMenu, and by
//     SetMenu also when it is the old one. Nothing has changed then. ShowMenu and Close have no error to
//     return and log it. Upstream panics.
//   - A panic in a handler does not leave the window procedure; it is logged. For a nil pointer that does
//     not hold on every computer, see Callbacks in port/ARCHITECTURE.md.
package windows
