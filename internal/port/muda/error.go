// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/error.rs.

package muda

import "errors"

// Sentinel errors returned by muda matching Error variants in src/error.rs.
var (
	// ErrNotAChildOfThisMenu is Error::NotAChildOfThisMenu.
	ErrNotAChildOfThisMenu = errors.New("This menu item is not a child of this `Menu` or `Submenu`")
	// ErrWouldCreateCycle is Error::WouldCreateCycle. It is also where the platform code that is attaching
	// a submenu tries to attach the parent to it, directly or further down.
	ErrWouldCreateCycle = errors.New("Adding this submenu would create a cycle; a submenu cannot contain itself")
	// ErrNotInitialized is Error::NotInitialized (Windows / GTK).
	ErrNotInitialized = errors.New("This menu has not been initialized")
	// ErrAlreadyInitialized is Error::AlreadyInitialized (Windows / GTK).
	ErrAlreadyInitialized = errors.New("This menu has already been initialized")
	// ErrGtkWindowWithoutApplication is Error::GtkWindowWithoutApplication (GTK).
	ErrGtkWindowWithoutApplication = errors.New("Gtk Window doesn't have an application")
	// ErrUnsupportedGtkContainer is Error::UnsupportedGtkContainer (GTK).
	ErrUnsupportedGtkContainer = errors.New("Unsupported GTK container type")
)

// Errors with no counterpart in src/error.rs, for calls that Rust refuses to compile or that make
// upstream panic. A call that returns one of them has changed nothing.
var (
	// ErrClosed means that the menu, or the item given to it, was used after Close.
	ErrClosed = errors.New("This menu or menu item was closed")
	// ErrInvalidPosition is where upstream panics in Vec::insert, after the native insertion.
	ErrInvalidPosition = errors.New("The position is past the end of this `Menu` or `Submenu`")
	// ErrBusy is where upstream panics with a BorrowMutError: the platform code that adds or removes
	// an item changes the same menu again, or something changes it inside of its WithPlatform.
	ErrBusy = errors.New("This `Menu` or `Submenu` is being shown or changed already")
)
