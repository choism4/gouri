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
// # Threads
//
// Menus, items and icons belong to the thread that made them, as their Rust types are not Send. Snapshots
// and the event receivers may be used from any goroutine. What the last snapshot leaves behind is
// released on the owner thread.
package muda
