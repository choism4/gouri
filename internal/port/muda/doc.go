// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The package comment. The code of src/lib.rs that is not re-exports is in state_cell.go and platform_impl.go.

// Package muda translates the platform-independent part of muda 0.20.0: accelerators, identifiers,
// events, icons, items, menus, builders, context menus and snapshots. The native side is behind
// PlatformBackend and comes with later slices.
//
// # Ownership
//
// Rust drops a value when its variable ends. Go does not, so what owns something has a Close method.
// This holds for menus, items, icons, states, snapshots and builders alike:
//
//   - A handle is one owner. A plain Go copy of it is the same owner, closed together with it. Clone
//     makes another one.
//   - What an owner points to is released with the last owner, once. That can be later than the Close of
//     the item: a snapshot, a queued action or the parent menu may hold an owner too.
//   - A function never takes over the handle it is given. It makes its own owner if it keeps something.
//     A handle that a function returns belongs to the caller.
//   - The exception is a builder: the items given to a SubmenuBuilder are borrowed until Build, as
//     upstream. Keep them open until then. An icon given to a builder is owned by it as usual.
//   - Closing twice does nothing. A closed handle can be used, but does nothing: getters return the zero
//     value, Clone returns nil, and functions with an error return ErrClosed. It does not reach the
//     native side. Only the identifier stays readable: ID still returns it.
//   - A handle closed by a call from its own backend stays alive until that call returns.
//
// # Borrows
//
// Native calls can run code of the application, which then finds a menu or an item half changed. Upstream
// has the native side in a RefCell and panics when that code changes it too. Here every setter, and adding
// and removing a child, returns ErrBusy instead and has changed nothing:
//
//   - A setter borrows its item for its whole run.
//   - Adding or removing a child borrows the menu, the child and everything in the child, before it starts.
//   - While a menu is shown, it is borrowed, its items are not. See Menu.WithPlatform.
//
// So a native copy of an item is made and filed between two setters, never during one, and all copies have
// the same text, state and icon. Getters have no error and work in between; they tell what is there at that
// moment. A check item that is clicked while it is borrowed stays as it is, and that is logged.
//
// # Threads
//
// Menus, items and icons belong to the thread that made them, as their Rust types are not Send. Snapshots
// and the event receivers may be used from any goroutine. What the last snapshot leaves behind is
// released on the owner thread.
package muda
