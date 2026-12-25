// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/lib.rs.

// Package tauripluginsingleinstance translates tauri-plugin-single-instance 2.5.5.
package tauripluginsingleinstance

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

// Callback mirrors SingleInstanceCallback<R>.
type Callback func(app *tauri.AppHandle, args []string, cwd string)

type instanceLockID struct {
	rid resources.ResourceId
}

// Init mirrors tauri_plugin_single_instance::init.
func Init(cb Callback) *tauri.Plugin {
	return NewBuilder().Callback(cb).Build()
}

// Destroy mirrors tauri_plugin_single_instance::destroy.
func Destroy(app *tauri.AppHandle) {
	if app == nil {
		return
	}
	if lock, ok := tauri.TryState[instanceLockID](app); ok {
		_ = app.ResourcesTable().Close(lock.Inner().rid)
	}
}

func manageInstanceLock(app *tauri.AppHandle, lock resources.Resource) {
	rid := app.ResourcesTable().Add(lock)
	tauri.Manage(app, instanceLockID{rid: rid})
}

// Builder mirrors crate::Builder.
type Builder struct {
	callback Callback
	dbusID   *string
}

// NewBuilder mirrors Builder::new.
func NewBuilder() *Builder {
	return &Builder{
		callback: func(*tauri.AppHandle, []string, string) {},
	}
}

// Callback mirrors Builder::callback.
func (b *Builder) Callback(cb Callback) *Builder {
	if cb != nil {
		b.callback = cb
	}
	return b
}

// DBusID mirrors Builder::dbus_id (used on Linux).
func (b *Builder) DBusID(id string) *Builder {
	b.dbusID = &id
	return b
}

// Build mirrors Builder::build.
func (b *Builder) Build() *tauri.Plugin {
	cb := b.callback
	if cb == nil {
		cb = func(*tauri.AppHandle, []string, string) {}
	}
	return platformInit(cb, b.dbusID)
}
