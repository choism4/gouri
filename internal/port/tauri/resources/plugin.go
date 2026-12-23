// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/resources/plugin.rs.

package resources

// Close mirrors the `plugin:resources|close` command in src/resources/plugin.rs:
// searches webview, then window, then app handle resource tables in that exact
// order, returning the final *BadResourceIdError if none holds rid.
func Close(scopes ScopeTables, rid ResourceId) error {
	var err error = &BadResourceIdError{ID: rid}
	if scopes.Webview != nil {
		err = scopes.Webview.Close(rid)
		if err == nil {
			return nil
		}
	}
	if scopes.Window != nil {
		err = scopes.Window.Close(rid)
		if err == nil {
			return nil
		}
	}
	if scopes.App != nil {
		err = scopes.App.Close(rid)
		if err == nil {
			return nil
		}
	}
	return err
}
