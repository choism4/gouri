// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/commands.rs.

package tauripluginopener

import (
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func (o *Opener) resolveScope(app *tauri.AppHandle, i ipc.Invoke) (Scope, error) {
	s := Scope{RequireLiteralLeadingDot: o.requireLiteralLeadingDot}
	if app == nil || app.Authority() == nil {
		return s, nil
	}
	pluginName := "opener"
	decode := DecodeScopeEntry(app)
	cmdScope, err := ipc.ResolveCommandScope(app.Authority(), i.ACL, decode)
	if err != nil {
		return Scope{}, err
	}
	globScope, err := ipc.ResolveGlobalScope(app.Authority(), &pluginName, decode)
	if err != nil {
		return Scope{}, err
	}
	for _, e := range cmdScope.Allows() {
		if e != nil {
			s.Allowed = append(s.Allowed, *e)
		}
	}
	for _, e := range globScope.Allows() {
		if e != nil {
			s.Allowed = append(s.Allowed, *e)
		}
	}
	for _, e := range cmdScope.Denies() {
		if e != nil {
			s.Denied = append(s.Denied, *e)
		}
	}
	for _, e := range globScope.Denies() {
		if e != nil {
			s.Denied = append(s.Denied, *e)
		}
	}
	return s, nil
}

func (o *Opener) extendAPI() tauri.InvokeHandler {
	return func(i ipc.Invoke) bool {
		cmd := i.Message.Command()
		switch cmd {
		case "open_url", "open_path", "reveal_item_in_dir":
		default:
			return false
		}
		i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
			var app *tauri.AppHandle
			if w, ok := i.Message.Webview().(*tauri.Webview); ok && w != nil {
				app = w.AppHandle()
			}
			item := ipc.CommandItem{Name: cmd, Message: &i.Message}
			arg := func(key string, dst any) *ipc.InvokeError {
				item.Key = key
				return ipc.CommandArgFromJSON(item, dst)
			}
			fail := func(err error) (ipc.InvokeResponseBody, *ipc.InvokeError) {
				e := ipc.InvokeErrorFromString(err.Error())
				return ipc.InvokeResponseBody{}, &e
			}
			okBody := func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
				b, err := ipc.MarshalIpcResponse(nil)
				if err != nil {
					return fail(err)
				}
				return b, nil
			}
			switch cmd {
			case "open_url":
				var url string
				if err := arg("url", &url); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
				var with *string
				if err := arg("with", &with); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
				sc, err := o.resolveScope(app, i)
				if err != nil {
					return fail(err)
				}
				if sc.IsURLAllowed(url, with) {
					if err := o.OpenURL(url, with); err != nil {
						return fail(err)
					}
					return okBody()
				}
				return fail(errForbiddenURL(url, with))

			case "open_path":
				var p string
				if err := arg("path", &p); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
				var with *string
				if err := arg("with", &with); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
				sc, err := o.resolveScope(app, i)
				if err != nil {
					return fail(err)
				}
				allowed, err := sc.IsPathAllowed(app, p, with)
				if err != nil {
					return fail(err)
				}
				if allowed {
					if err := o.OpenPath(p, with); err != nil {
						return fail(err)
					}
					return okBody()
				}
				return fail(errForbiddenPath(p, with))

			case "reveal_item_in_dir":
				var version string
				if app != nil {
					version = app.PluginVersion("opener")
				}
				paths, invalid := revealPaths(item, version)
				if invalid != nil {
					return ipc.InvokeResponseBody{}, invalid
				}
				if err := RevealItemsInDir(paths); err != nil {
					return fail(err)
				}
				return okBody()
			}
			return ipc.InvokeResponseBody{}, nil
		})
		return true
	}
}

// Version 2.5 introduced a vector of paths. Deserialize only the argument
// named by that version, even when a caller supplies both forms.
func revealPaths(item ipc.CommandItem, version string) ([]string, *ipc.InvokeError) {
	if v, err := semver.ParseVersion(version); err == nil && v.Major == 2 && v.Minor < 5 {
		item.Key = "path"
		var path plugincommand.PathBuf
		if err := ipc.CommandArgFromJSON(item, &path); err != nil {
			return nil, err
		}
		return []string{string(path)}, nil
	}
	item.Key = "paths"
	var paths []plugincommand.PathBuf
	if err := ipc.CommandArgFromJSON(item, &paths); err != nil {
		return nil, err
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = string(p)
	}
	return out, nil
}
