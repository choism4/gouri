// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The bundles are unmodified crates/tauri/scripts/bundle.global.js files
// from Tauri's release tags (Apache-2.0 OR MIT). See bundle_global_test.go
// for the tags and SHA-256 of the uncompressed scripts.

package tauri

import (
	"compress/gzip"
	"io"
	"sync"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func appHandleFromInvoke(invoke ipc.Invoke) *AppHandle {
	wv := invoke.Message.Webview()
	if owner, ok := wv.(interface{ AppHandle() *AppHandle }); ok && owner != nil {
		return owner.AppHandle()
	}
	return nil
}

func coreCommandBefore(invoke ipc.Invoke, minor uint64) bool {
	return appHandleFromInvoke(invoke).CoreBefore(minor)
}

// CoreBefore reports whether a locked Tauri 2 project predates a
// particular minor release. An unlocked project uses current behavior.
func (app *AppHandle) CoreBefore(minor uint64) bool {
	if app == nil || app.manager() == nil || app.manager().context == nil {
		return false
	}
	return coreBefore(app.manager().context.TauriCrateVersion, minor)
}

func coreBefore(version string, minor uint64) bool {
	v, err := semver.ParseVersion(version)
	return err == nil && v.Major == 2 && v.Minor < minor
}

func coreAtLeast13Patch1(crateVersion string) bool {
	v, err := semver.ParseVersion(crateVersion)
	return err == nil && v.Major == 2 && v.Compare(semver.Version{Major: 2, Minor: 13, Patch: 1}) >= 0
}

func coreAtLeast13(crateVersion string) bool {
	v, err := semver.ParseVersion(crateVersion)
	return err == nil && v.Major == 2 && v.Minor >= 13
}

// Store each distinct older script once. Only inflate the one used by the
// app, and share it across the app's windows.
func archivedGlobal(release string) func() string {
	return sync.OnceValue(func() string {
		file, err := scripts.Open("scripts/global/" + release + ".js.gz")
		if err != nil {
			panic(err)
		}
		defer file.Close()
		reader, err := gzip.NewReader(file)
		if err != nil {
			panic(err)
		}
		defer reader.Close()
		data, err := io.ReadAll(reader)
		if err != nil {
			panic(err)
		}
		return string(data)
	})
}

// Descending release boundaries. The core bundle sometimes changes in
// patch releases even when the exported names stay the same.
var globalScriptsByVersion = []struct {
	minor, patch uint64
	load         func() string
}{
	{13, 0, sync.OnceValue(func() string { return script("bundle.global.2.13") })},
	{12, 6, GlobalTauriScript},
	{12, 3, archivedGlobal("2.12.3")},
	{12, 2, archivedGlobal("2.12.2")},
	{12, 0, archivedGlobal("2.12.0")},
	{11, 0, archivedGlobal("2.11.0")},
	{9, 4, archivedGlobal("2.9.4")},
	{9, 0, archivedGlobal("2.9.0")},
	{8, 0, archivedGlobal("2.8.0")},
	{7, 0, archivedGlobal("2.7.0")},
	{6, 0, archivedGlobal("2.6.0")},
	{5, 0, archivedGlobal("2.5.0")},
	{4, 0, archivedGlobal("2.4.0")},
	{3, 0, archivedGlobal("2.3.0")},
	{2, 0, archivedGlobal("2.2.0")},
	{1, 1, archivedGlobal("2.1.1")},
	{1, 0, archivedGlobal("2.1.0")},
	{0, 5, archivedGlobal("2.0.5")},
	{0, 0, archivedGlobal("2.0.0")},
}

// GlobalTauriScriptForVersion selects the upstream global API belonging to
// the imported crate. Keep the legacy bundle for projects without a lock,
// consistent with the fallback for app.tauri_version.
func GlobalTauriScriptForVersion(crateVersion string) string {
	v, err := semver.ParseVersion(crateVersion)
	if err == nil && v.Major == 2 {
		for _, entry := range globalScriptsByVersion {
			if v.Minor > entry.minor || v.Minor == entry.minor && v.Patch >= entry.patch {
				return entry.load()
			}
		}
	}
	return GlobalTauriScript()
}

// GlobalTauriScript returns the unchanged scripts/bundle.global.js from tauri 2.12.7.
func GlobalTauriScript() string { return currentGlobalScript() }

var currentGlobalScript = sync.OnceValue(func() string { return script("bundle.global") })

// GlobalTauriScriptSHA256 is the pinned SHA-256 of tauri 2.12.7 scripts/bundle.global.js.
const GlobalTauriScriptSHA256 = "9d930033a51fa4880268bbc2504f73e2575e23854537a0f8bbe07d423c35e3e6"

func channelFormatForVersion(version string) ipc.ChannelFormat {
	v, err := semver.ParseVersion(version)
	switch {
	case err != nil || v.Major != 2:
		return ipc.ChannelBuffers
	case v.Minor < 5:
		return ipc.ChannelIDs
	case v.Minor == 5 && v.Patch == 0:
		return ipc.ChannelArrays
	default:
		return ipc.ChannelBuffers
	}
}

// ChannelFormat applies to imported npm guests and window.__TAURI__ alike.
func (w *Webview) ChannelFormat() ipc.ChannelFormat {
	if w != nil && w.app != nil && w.manager() != nil {
		return w.manager().channelWire
	}
	return ipc.ChannelBuffers
}

func (w *Webview) usesCore13() bool {
	if w == nil {
		return false
	}
	ctx := w.manager().context
	return ctx != nil && coreAtLeast13(ctx.TauriCrateVersion)
}
