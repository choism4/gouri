// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/lib.rs.

// Package tauripluginsingleinstance translates tauri-plugin-single-instance 2.5.5.
package tauripluginsingleinstance

import (
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/internal/port/tauriplugindeeplink"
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
	// DeepLink is the feature deep-link of the crate: tauri-plugin-deep-link gets the arguments before the callback.
	DeepLink bool
	// Semver is the optional semver feature. Incompatible application
	// versions can each have their own instance.
	Semver bool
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
	return platformInit(b.started(), instanceOptions{dbusID: b.dbusID, semver: b.Semver})
}

type instanceOptions struct {
	dbusID *string
	semver bool
}

func (o instanceOptions) suffix(app *tauri.AppHandle) string {
	if !o.semver {
		return ""
	}
	return "_" + SemverCompatString(app.PackageInfo().Version)
}

func before(plugin string, minor, patch uint64) bool {
	v, err := semver.ParseVersion(plugin)
	return err == nil && v.Major == 2 && (v.Minor < minor || v.Minor == minor && v.Patch < patch)
}

// started is what a second instance calls.
func (b *Builder) started() Callback {
	if !b.DeepLink {
		return b.callback
	}
	return func(app *tauri.AppHandle, args []string, cwd string) {
		if links, ok := tauri.TryState[*tauriplugindeeplink.DeepLink](app); ok {
			(*links.Inner()).HandleCLIArguments(args)
		}
		b.callback(app, args, cwd)
	}
}
