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
	// ErrWouldCreateCycle is Error::WouldCreateCycle.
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
