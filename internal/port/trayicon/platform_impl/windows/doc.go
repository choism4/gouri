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
// not refused: it leaves the icon in the data of its window (trayUserData.pending), and the thread of the
// window takes it from there, once. A posted message sees to that, and if Windows does not take one, a sent
// one (SendNotifyMessageW). But whatever comes first does it: any message for the window, or its end. If
// Windows takes neither, the next message for any tray icon of that thread does it, or the next icon that
// is made there. While that thread lives and handles no message, nothing can, as no other may destroy the
// window. If the thread has ended before Close, its window is gone and Close does the rest where it is
// called, also when that is a new thread with the number of the old one. The menu does not know that and
// asks Windows to take its subclass from the number, which finds none there. If the thread ends after Close
// but before it handles a message, the icon stays in the taskbar until the mouse passes over it, and the
// HICON and the menu until the process ends; upstream has no Close on another thread.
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
//	                             of the window                      data of the window, and one for each
//	                                                                call that gives the handle to the shell
//	Menu                         TrayIcon, an Rc                    TrayIcon, an owner of its own
//	HMENU of the popup           the menu; the window has the       the same, replaced by SetMenu. While it
//	                             number                             is shown, the menu has one more owner.
//	Subclass 200 of the menu     TrayIcon attaches and detaches     the same
//	Timer 6007                   the window                         the window
//
// # Reentrancy
//
// Shell_NotifyIconW and SendMessageW run window procedures before they return, and TrackPopupMenu runs a
// message loop. An event handler runs inside the window procedure and may close the icon or change
// anything. No lock is held in a system call or a handler. After a handler, the query for the place, the
// delete of a restart, SetForegroundWindow and TrackPopupMenu the code looks whether the icon is still
// there (trayUserData.open), and before TrackPopupMenu also whether it still has that menu. From the
// beginning of Close no message is an event any more. An icon that is closed inside its own method, such as ShowMenu, is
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
//   - WM_NCCREATE is only accepted in the thread that is making a window, and its address is not read. Upstream
//     reads the address in every such message.
//   - The window procedure stops if the icon was closed inside an event or a system call. Upstream reads the
//     data that is freed by then, and may open the menu, or add an icon without a window.
//   - A menu that was taken from the icon while its window came to the foreground is not shown. Upstream gives
//     Windows its number, which may be that of another menu by then.
//   - Messages that come inside of Close do nothing. Upstream sends events of an icon that nobody has any more,
//     and adds it again when the taskbar starts at that moment.
//   - When the window is gone, nothing is sent to its number, which may be that of another window. Upstream
//     sends it. What the shell is told is the same.
//   - When no window can be made, the icon and the menu are given up. Upstream leaks them.
//   - A menu that is closed or being changed is refused with an error by NewTrayIcon and SetMenu, and by
//     SetMenu also when it is the old one. Nothing has changed then. ShowMenu and Close have no error to
//     return and log it. Upstream panics.
//   - An ordinary panic in a handler does not leave the window procedure; it is logged. A nil pointer in a
//     handler may end the process instead, see Callbacks in port/ARCHITECTURE.md.
package windows
