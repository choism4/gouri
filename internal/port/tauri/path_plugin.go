// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/path/plugin.rs.

package tauri

import (
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

func pathPlugin() (*Plugin, error) {
	if runtime.GOOS != "android" && runtime.GOOS != "ios" {
		return nil, MissingSliceError{"path/plugin.rs"}
	}
	return mobilePathPlugin(runtime.GOOS), nil
}

// Mobile setup must register PathPlugin before the first directory call.
// As in path/plugin.rs, iOS uses the application resolver directly.
func invalidBaseDirectoryError(dir uint16, goos string) *ipc.InvokeError {
	expected := "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23"
	if goos == "android" {
		expected = "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"
	}
	e := ipc.InvokeErrorFromString(fmt.Sprintf("invalid args `directory` for command `resolve_directory`: invalid value: %d, expected one of: %s", dir, expected))
	return &e
}

func mobilePathPlugin(os string) *Plugin {
	var resolver *path.PathResolver
	p := &Plugin{Name: "path", InitializationScript: &rt.InitializationScript{Script: path.InitScript(os), ForMainFrameOnly: true}}
	p.Initialize = func(h *AppHandle, raw json.RawMessage) error {
		r := h.Path().Clone()
		if os == "android" {
			api := PluginAPI[any]{PluginHandle: PluginHandle{"path", h}, raw: raw}
			handle, err := api.RegisterAndroidPlugin("app.tauri", "PathPlugin")
			if err != nil {
				return err
			}
			r.Android = handle
		}
		Manage(h, r)
		resolver = h.Path()
		return nil
	}
	p.ExtendAPI = func(i ipc.Invoke) bool {
		cmd := i.Message.Command()
		item := ipc.CommandItem{Name: cmd, Message: &i.Message}
		arg := func(key string, dst any) bool {
			item.Key = key
			if err := ipc.CommandArgFromJSON(item, dst); err != nil {
				_ = i.Resolver.InvokeError(*err)
				return false
			}
			return true
		}
		var value any
		var err error
		switch cmd {
		case "resolve_directory":
			var directory uint16
			var rel *string
			if !arg("directory", &directory) {
				return true
			}
			if directory < uint16(path.BaseDirectoryAudio) || directory > uint16(path.BaseDirectoryTemplate) ||
				(os == "android" && directory > uint16(path.BaseDirectoryAppLog) && directory != uint16(path.BaseDirectoryHome)) {
				_ = i.Resolver.InvokeError(*invalidBaseDirectoryError(directory, os))
				return true
			}
			if !arg("path", &rel) {
				return true
			}
			value, err = path.ResolveDirectory(resolver, path.BaseDirectory(directory), rel)
		case "join", "resolve":
			var paths []string
			if !arg("paths", &paths) {
				return true
			}
			if cmd == "join" {
				value = path.Join(paths)
			} else {
				value, err = path.Resolve(paths)
			}
		case "normalize", "dirname", "basename", "extname", "is_absolute":
			var name string
			if !arg("path", &name) {
				return true
			}
			switch cmd {
			case "normalize":
				value = path.Normalize(name)
			case "dirname":
				value, err = path.Dirname(name)
			case "basename":
				var ext *string
				if !arg("ext", &ext) {
					return true
				}
				value, err = path.Basename(resolver, name, ext)
			case "extname":
				value, err = path.Extname(resolver, name)
			case "is_absolute":
				value = path.IsAbsolute(name)
			}
		default:
			return false
		}
		if err != nil {
			_ = i.Resolver.Reject(err.Error())
		} else {
			_ = i.Resolver.ResolveAny(value)
		}
		return true
	}
	return p
}
