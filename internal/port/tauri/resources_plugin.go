// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/resources/plugin.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

func webviewScopeTables(invoke ipc.Invoke) (resources.ScopeTables, bool) {
	var scopes resources.ScopeTables
	wv := invoke.Message.Webview()
	if owner, ok := wv.(resourceTableOwner); ok && owner != nil {
		scopes.Webview = owner.ResourcesTable()
	}
	if w, ok := wv.(*Webview); ok && w != nil {
		if w.Window() != nil {
			scopes.Window = w.Window().ResourcesTable()
		}
		if w.AppHandle() != nil {
			scopes.App = w.AppHandle().ResourcesTable()
		}
	}
	if scopes.Webview == nil && scopes.Window == nil && scopes.App == nil {
		_ = invoke.Resolver.Reject(MissingSliceError{"webview resources_table"})
		return scopes, false
	}
	return scopes, true
}

// resourcesPlugin mirrors tauri::resources::plugin::init.
func resourcesPlugin() (*Plugin, error) {
	return &Plugin{
		Name: "resources",
		ExtendAPI: func(invoke ipc.Invoke) bool {
			const plugin = "resources"
			switch invoke.Message.Command() {
			case "close":
				rid, ok := decodeCommandArg[resources.ResourceId](invoke, plugin, "rid")
				if !ok {
					return true
				}
				scopes, ok := webviewScopeTables(invoke)
				if !ok {
					return true
				}
				err := resources.Close(scopes, rid)
				resolveCommandResult(invoke, nil, err)
				return true

			default:
				return false
			}
		},
	}, nil
}
