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
	"slices"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

func invalidBaseDirectoryError(dir uint16, goos string) *ipc.InvokeError {
	expected := "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23"
	if goos == "android" {
		expected = "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 21"
	}
	e := ipc.InvokeErrorFromString(fmt.Sprintf("invalid args `directory` for command `resolve_directory`: invalid value: %d, expected one of: %s", dir, expected))
	return &e
}

// Mobile setup must register PathPlugin before the first directory call.
// As in path/plugin.rs, iOS uses the application resolver directly.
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
		case "resolve_external_bin":
			var name wirePathBuf
			if !arg("name", &name) {
				return true
			}
			value, err = path.ResolveExternalBin(resolver, string(name))
		case "join", "resolve":
			var paths []string
			if !arg("paths", &paths) {
				return true
			}
			if cmd == "join" {
				value = joinPathCommand(i, paths, os)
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
				value = normalizePathCommand(i, name, os)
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

// wireBaseDirectory decodes tauri::path::BaseDirectory using serde_repr (u16, 1..23).
type wireBaseDirectory path.BaseDirectory

func (b *wireBaseDirectory) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var n uint64
	switch x := v.(type) {
	case uint64:
		n = x
	case int64:
		if x < 0 {
			return fmt.Errorf("invalid value: integer `%d`, expected u16", x)
		}
		n = uint64(x)
	default:
		return fmt.Errorf("invalid type: %s, expected u16", describeWireValue(v))
	}
	if n > 65535 {
		return fmt.Errorf("invalid value: integer `%d`, expected u16", n)
	}
	if n < 1 || n > 23 {
		return fmt.Errorf("invalid value: %d, expected one of: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23", n)
	}
	*b = wireBaseDirectory(n)
	return nil
}

func describeWireValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		if x {
			return "boolean `true`"
		}
		return "boolean `false`"
	case int64:
		return fmt.Sprintf("integer `%d`", x)
	case uint64:
		return fmt.Sprintf("integer `%d`", x)
	case float64:
		return fmt.Sprintf("floating point `%s`", serdejson.Float64(x))
	case string:
		return "string " + ipc.DebugString(x)
	case []any:
		return "sequence"
	case *serdejson.Object:
		return "map"
	default:
		return "unexpected value"
	}
}

func appHandleFromInvoke(invoke ipc.Invoke) *AppHandle {
	wv := invoke.Message.Webview()
	if owner, ok := wv.(interface{ AppHandle() *AppHandle }); ok && owner != nil {
		return owner.AppHandle()
	}
	return nil
}

func pathCommandBefore(invoke ipc.Invoke, minor uint64) bool {
	app := appHandleFromInvoke(invoke)
	if app == nil || app.manager() == nil || app.manager().context == nil {
		return false
	}
	v, err := semver.ParseVersion(app.manager().context.TauriCrateVersion)
	return err == nil && v.Major == 2 && v.Minor < minor
}

func normalizePathCommand(invoke ipc.Invoke, p, goos string) string {
	// The empty string only became equivalent to "." in Tauri 2.12.
	if p == "" && pathCommandBefore(invoke, 12) {
		return ""
	}
	return path.NormalizeForOS(p, goos)
}

func joinPathCommand(invoke ipc.Invoke, paths []string, goos string) string {
	if slices.Contains(paths, "") && pathCommandBefore(invoke, 6) {
		return path.JoinBefore26(paths, goos)
	}
	return path.JoinForOS(paths, goos)
}

func managedPathResolver(app *AppHandle, required bool, commandName string) (*path.PathResolver, error) {
	if app != nil && app.manager() != nil {
		if st, ok := TryState[*path.PathResolver](app); ok && st.Get() != nil && *st.Get() != nil {
			return *st.Get(), nil
		}
	}
	if required {
		return nil, StateFromCommandError("resolver", commandName)
	}
	if app != nil && app.manager() != nil && app.manager().context != nil {
		ctx := app.manager().context
		return ConfiguredPathResolver(&ctx.Config, ctx.PackageInfo.Name), nil
	}
	return path.NewPathResolver("", ""), nil
}

// pathPlugin mirrors tauri::path::plugin::init.
func pathPlugin() (*Plugin, error) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return mobilePathPlugin(runtime.GOOS), nil
	}
	return pathPluginForOS(runtime.GOOS)
}

func pathInitScript(goos string) string {
	s := path.InitScript(goos)
	if len(s) == 0 || s[len(s)-1] != '\n' {
		s += "\n"
	}
	return s
}

func pathPluginForOS(goos string) (*Plugin, error) {
	return &Plugin{
		Name: "path",
		InitializationScript: &rt.InitializationScript{
			Script:           pathInitScript(goos),
			ForMainFrameOnly: true,
		},
		Initialize: func(app *AppHandle, _ json.RawMessage) error {
			if app == nil || app.manager() == nil {
				return nil
			}
			if _, ok := TryState[*path.PathResolver](app); ok {
				return nil
			}
			ctx := app.manager().context
			if ctx == nil {
				return nil
			}
			r := ConfiguredPathResolver(&ctx.Config, ctx.PackageInfo.Name)
			r.Env.GOOS = goos
			Manage(app, r)
			return nil
		},
		ExtendAPI: func(invoke ipc.Invoke) bool {
			const plugin = "path"
			switch invoke.Message.Command() {
			case "resolve_directory":
				dir, ok := decodeCommandArg[wireBaseDirectory](invoke, plugin, "directory")
				if !ok {
					return true
				}
				relRaw, ok := decodeCommandArg[*wirePathBuf](invoke, plugin, "path")
				if !ok {
					return true
				}
				var rel *string
				if relRaw != nil {
					s := string(*relRaw)
					rel = &s
				}
				resolver, err := managedPathResolver(appHandleFromInvoke(invoke), true, "resolve_directory")
				if err != nil {
					_ = invoke.Resolver.Reject(err)
					return true
				}
				out, err := path.ResolveDirectory(resolver, path.BaseDirectory(dir), rel)
				resolveCommandResult(invoke, out, err)
				return true

			case "resolve_external_bin":
				resolver, err := managedPathResolver(appHandleFromInvoke(invoke), true, "resolve_external_bin")
				if err != nil {
					_ = invoke.Resolver.Reject(err)
					return true
				}
				name, ok := decodeCommandArg[wirePathBuf](invoke, plugin, "name")
				if !ok {
					return true
				}
				out, err := path.ResolveExternalBin(resolver, string(name))
				resolveCommandResult(invoke, out, err)
				return true

			case "resolve":
				paths, ok := decodeCommandArg[[]string](invoke, plugin, "paths")
				if !ok {
					return true
				}
				out, err := path.Resolve(paths)
				resolveCommandResult(invoke, out, err)
				return true

			case "normalize":
				p, ok := decodeCommandArg[string](invoke, plugin, "path")
				if !ok {
					return true
				}
				_ = invoke.Resolver.ResolveAny(normalizePathCommand(invoke, p, goos))
				return true

			case "join":
				paths, ok := decodeCommandArg[[]string](invoke, plugin, "paths")
				if !ok {
					return true
				}
				_ = invoke.Resolver.ResolveAny(joinPathCommand(invoke, paths, goos))
				return true

			case "dirname":
				p, ok := decodeCommandArg[string](invoke, plugin, "path")
				if !ok {
					return true
				}
				out, err := path.DirnameForOS(p, goos)
				resolveCommandResult(invoke, out, err)
				return true

			case "extname":
				p, ok := decodeCommandArg[string](invoke, plugin, "path")
				if !ok {
					return true
				}
				resolver, err := managedPathResolver(appHandleFromInvoke(invoke), false, "extname")
				if err != nil {
					_ = invoke.Resolver.Reject(err)
					return true
				}
				out, err := path.Extname(resolver, p)
				resolveCommandResult(invoke, out, err)
				return true

			case "basename":
				p, ok := decodeCommandArg[wireBorrowedStr](invoke, plugin, "path")
				if !ok {
					return true
				}
				extRaw, ok := decodeCommandArg[*wireBorrowedStr](invoke, plugin, "ext")
				if !ok {
					return true
				}
				var ext *string
				if extRaw != nil {
					s := string(*extRaw)
					ext = &s
				}
				resolver, err := managedPathResolver(appHandleFromInvoke(invoke), false, "basename")
				if err != nil {
					_ = invoke.Resolver.Reject(err)
					return true
				}
				out, err := path.Basename(resolver, string(p), ext)
				resolveCommandResult(invoke, out, err)
				return true

			case "is_absolute":
				p, ok := decodeCommandArg[string](invoke, plugin, "path")
				if !ok {
					return true
				}
				_ = invoke.Resolver.ResolveAny(path.IsAbsoluteForOS(p, goos))
				return true

			default:
				return false
			}
		},
	}, nil
}
