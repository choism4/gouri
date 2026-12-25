// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/app/plugin.rs.

package tauri

import (
	"fmt"
	"runtime"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

const tauriCrateVersion = "2.12.7"

type wireUUID16 [16]byte

func (u *wireUUID16) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	seq, ok := v.([]any)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "an array of length 16"}
	}
	if len(seq) > 16 {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", len(seq))
	}
	if len(seq) < 16 {
		return fmt.Errorf("invalid length %d, expected an array of length 16", len(seq))
	}
	for i, elem := range seq {
		b, err := decodeWireU8(elem)
		if err != nil {
			return err
		}
		u[i] = b
	}
	return nil
}

// wireTheme decodes tauri_utils::Theme matching tauri-utils/src/lib.rs:244-255.
type wireTheme tauriutils.Theme

func (t *wireTheme) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "a string"}
	}
	*t = wireTheme(tauriutils.ParseTheme(s))
	return nil
}

type wireTypeError struct {
	got  string
	want string
}

func (e *wireTypeError) Error() string {
	return "invalid type: " + e.got + ", expected " + e.want
}

// defaultWindowIconProvider is optionally implemented by an AppHandle or host
// once window/app stores the default window icon.
type defaultWindowIconProvider interface {
	DefaultWindowIcon() *image.Image
}

type supportsMultipleWindowsProvider interface {
	SupportsMultipleWindows() bool
}

func isAppleOS(goos string) bool {
	return goos == "darwin" || goos == "ios"
}

func isDesktopOS(goos string) bool {
	return goos != "ios" && goos != "android"
}

func appHandleOrErr(invoke ipc.Invoke) (*AppHandle, error) {
	app := appHandleFromInvoke(invoke)
	if app == nil {
		return nil, MissingSliceError{"app handle"}
	}
	return app, nil
}

func decodeArgAsync[T any](invoke ipc.Invoke, plugin, key string) (T, *ipc.InvokeError) {
	var val T
	if err := ipc.CommandArgFromJSON(commandItem(invoke, plugin, key), &val); err != nil {
		return val, err
	}
	return val, nil
}

func invokeErrPtr(err error) *ipc.InvokeError {
	ie := ipc.InvokeErrorFromValue(err)
	return &ie
}

func jsonIpcResp(v any) (ipc.IpcResponse, *ipc.InvokeError) {
	body, err := ipc.MarshalIpcResponse(v)
	if err != nil {
		return nil, invokeErrPtr(err)
	}
	return body, nil
}

func requireAppHandle(invoke ipc.Invoke) (*AppHandle, bool) {
	app := appHandleFromInvoke(invoke)
	if app == nil {
		_ = invoke.Resolver.Reject(MissingSliceError{"app handle"})
		return nil, false
	}
	return app, true
}

func requireContext(invoke ipc.Invoke, app *AppHandle) (*Context, bool) {
	if app.manager() == nil || app.manager().context == nil {
		_ = invoke.Resolver.Reject(MissingSliceError{"app context"})
		return nil, false
	}
	return app.manager().context, true
}

// appPlugin mirrors tauri::app::plugin::init.
func appPlugin() (*Plugin, error) {
	return appPluginForOS(runtime.GOOS)
}

func appPluginForOS(goos string) (*Plugin, error) {
	return &Plugin{
		Name: "app",
		ExtendAPI: func(invoke ipc.Invoke) bool {
			const plugin = "app"
			switch invoke.Message.Command() {
			case "version":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				ctx, ok := requireContext(invoke, app)
				if !ok {
					return true
				}
				_ = invoke.Resolver.ResolveAny(ctx.PackageInfo.Version)
				return true

			case "name":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				ctx, ok := requireContext(invoke, app)
				if !ok {
					return true
				}
				_ = invoke.Resolver.ResolveAny(ctx.PackageInfo.Name)
				return true

			case "tauri_version":
				_ = invoke.Resolver.ResolveAny(tauriCrateVersion)
				return true

			case "identifier":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				ctx, ok := requireContext(invoke, app)
				if !ok {
					return true
				}
				_ = invoke.Resolver.ResolveAny(ctx.Config.Identifier)
				return true

			case "app_show":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				if goos == "darwin" {
					if app.RuntimeHandle() == nil {
						_ = invoke.Resolver.Reject(MissingSliceError{"app.rs show"})
						return true
					}
					if err := app.RuntimeHandle().Show(); err != nil {
						_ = invoke.Resolver.Reject(err)
						return true
					}
				}
				_ = invoke.Resolver.ResolveAny(nil)
				return true

			case "app_hide":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				if goos == "darwin" {
					if app.RuntimeHandle() == nil {
						_ = invoke.Resolver.Reject(MissingSliceError{"app.rs hide"})
						return true
					}
					if err := app.RuntimeHandle().Hide(); err != nil {
						_ = invoke.Resolver.Reject(err)
						return true
					}
				}
				_ = invoke.Resolver.ResolveAny(nil)
				return true

			case "exit":
				code, ok := decodeCommandArg[int32](invoke, plugin, "code")
				if !ok {
					return true
				}
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				err := app.Exit(code)
				resolveCommandResult(invoke, nil, err)
				return true

			case "fetch_data_store_identifiers":
				invoke.Resolver.RespondBeside(func() (ipc.IpcResponse, *ipc.InvokeError) {
					app, err := appHandleOrErr(invoke)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if !isAppleOS(goos) {
						return jsonIpcResp([][16]byte{})
					}
					if app.RuntimeHandle() == nil {
						return nil, invokeErrPtr(MissingSliceError{"app.rs fetch_data_store_identifiers"})
					}
					type result struct {
						ids [][16]byte
						err error
					}
					ch := make(chan result, 1)
					if err := app.RunOnMainThread(func() {
						if err := app.RuntimeHandle().FetchDataStoreIdentifiers(func(ids [][16]byte) {
							if ids == nil {
								ids = [][16]byte{}
							}
							ch <- result{ids: ids}
						}); err != nil {
							ch <- result{err: err}
						}
					}); err != nil {
						return nil, invokeErrPtr(err)
					}
					res := <-ch
					if res.err != nil {
						return nil, invokeErrPtr(res.err)
					}
					return jsonIpcResp(res.ids)
				})
				return true

			case "remove_data_store":
				invoke.Resolver.RespondBeside(func() (ipc.IpcResponse, *ipc.InvokeError) {
					uuid, ie := decodeArgAsync[wireUUID16](invoke, plugin, "uuid")
					if ie != nil {
						return nil, ie
					}
					app, err := appHandleOrErr(invoke)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if !isAppleOS(goos) {
						return jsonIpcResp(nil)
					}
					if app.RuntimeHandle() == nil {
						return nil, invokeErrPtr(MissingSliceError{"app.rs remove_data_store"})
					}
					ch := make(chan error, 1)
					if err := app.RunOnMainThread(func() {
						if err := app.RuntimeHandle().RemoveDataStore([16]byte(uuid), func(err error) {
							ch <- err
						}); err != nil {
							ch <- err
						}
					}); err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := <-ch; err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "default_window_icon":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				var (
					provider defaultWindowIconProvider
					hasProv  bool
				)
				if p, ok := any(app).(defaultWindowIconProvider); ok {
					provider, hasProv = p, true
				} else if p, ok := any(app.manager()).(defaultWindowIconProvider); ok {
					provider, hasProv = p, true
				}
				if !hasProv {
					_ = invoke.Resolver.Reject(MissingSliceError{"app.rs default_window_icon"})
					return true
				}
				icon := provider.DefaultWindowIcon()
				if icon == nil {
					_ = invoke.Resolver.ResolveAny(nil)
					return true
				}
				table, ok := webviewResourceTable(invoke)
				if !ok {
					return true
				}
				cloned := image.NewOwned(append([]byte(nil), icon.RGBA()...), icon.Width(), icon.Height())
				rid := table.Add(&cloned)
				_ = invoke.Resolver.ResolveAny(rid)
				return true

			case "set_app_theme":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					theme, ie := decodeArgAsync[*wireTheme](invoke, plugin, "theme")
					if ie != nil {
						return nil, ie
					}
					app, err := appHandleOrErr(invoke)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if app.RuntimeHandle() == nil {
						return nil, invokeErrPtr(MissingSliceError{"app.rs set_theme"})
					}
					var t *tauriutils.Theme
					if theme != nil {
						val := tauriutils.Theme(*theme)
						t = &val
					}
					// Window menu themes on Windows are not yet updated until menu/window slices land.
					app.RuntimeHandle().SetTheme(t)
					return jsonIpcResp(nil)
				})
				return true

			case "set_dock_visibility":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					visible, ie := decodeArgAsync[bool](invoke, plugin, "visible")
					if ie != nil {
						return nil, ie
					}
					app, err := appHandleOrErr(invoke)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if goos == "darwin" {
						if app.RuntimeHandle() == nil {
							return nil, invokeErrPtr(MissingSliceError{"app.rs set_dock_visibility"})
						}
						var focused *Window
						for _, w := range app.Windows() {
							if w != nil && w.Dispatcher() != nil {
								if isFocused, err := w.Dispatcher().IsFocused(); err == nil && isFocused {
									focused = w
									break
								}
							}
						}
						if err := app.RuntimeHandle().SetDockVisibility(visible); err != nil {
							return nil, invokeErrPtr(err)
						}
						if focused != nil {
							_ = focused.Dispatcher().SetFocus()
						}
					}
					return jsonIpcResp(nil)
				})
				return true

			case "bundle_type":
				bt, ok := tauriutils.BundleTypeFromMarker("", goos)
				if !ok {
					_ = invoke.Resolver.ResolveAny(nil)
					return true
				}
				_ = invoke.Resolver.ResolveAny(bt)
				return true

			case "supports_multiple_windows":
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				if isDesktopOS(goos) {
					_ = invoke.Resolver.ResolveAny(true)
					return true
				}
				if p, ok := any(app).(supportsMultipleWindowsProvider); ok {
					_ = invoke.Resolver.ResolveAny(p.SupportsMultipleWindows())
					return true
				}
				_ = invoke.Resolver.Reject(MissingSliceError{"app.rs supports_multiple_windows"})
				return true

			default:
				return false
			}
		},
	}, nil
}
