// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/webview/plugin.rs.

package tauri

import (
	"fmt"
	"math"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Verbatim from tauri 2.12.7 src/webview/scripts/print.js.
const webviewPrintScript = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

window.print = function () {
  return window.__TAURI_INTERNALS__.invoke('plugin:webview|print')
}
`

// Verbatim template from tauri 2.12.7 src/webview/scripts/toggle-devtools.js.
const webviewToggleDevtoolsTemplate = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

;(function () {
  function toggleDevtoolsHotkey() {
    const osName = __TEMPLATE_os_name__

    const isHotkey =
      osName === 'macos'
        ? (event) => event.metaKey && event.altKey && event.code === 'KeyI'
        : (event) => event.ctrlKey && event.shiftKey && event.code === 'KeyI'

    document.addEventListener('keydown', (event) => {
      if (isHotkey(event)) {
        window.__TAURI_INTERNALS__.invoke(
          'plugin:webview|internal_toggle_devtools'
        )
      }
    })
  }

  if (
    document.readyState === 'complete'
    || document.readyState === 'interactive'
  ) {
    toggleDevtoolsHotkey()
  } else {
    window.addEventListener('DOMContentLoaded', toggleDevtoolsHotkey, true)
  }
})()
`

func rustOSName(goos string) string {
	if goos == "darwin" {
		return "macos"
	}
	return goos
}

func webviewInitScript(goos string, devtools bool) string {
	var b strings.Builder
	if goos == "darwin" || goos == "ios" {
		b.WriteString(webviewPrintScript)
	}
	if devtools {
		osName := `"` + rustOSName(goos) + `"`
		b.WriteString(strings.Replace(webviewToggleDevtoolsTemplate, "__TEMPLATE_os_name__", osName, 1))
	}
	return b.String()
}

type webviewRef struct {
	WindowLabel string `json:"window_label"`
	Label       string `json:"label"`
}

type wirePosition struct {
	pos dpi.Position
}

func (p *wirePosition) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	if s, ok := v.(string); ok {
		if s == "Physical" || s == "Logical" {
			return fmt.Errorf("invalid type: unit variant, expected newtype variant")
		}
		return fmt.Errorf("unknown variant `%s`, expected `Physical` or `Logical`", s)
	}
	obj, ok := v.(*serdejson.Object)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "string or map"}
	}
	if len(obj.Pairs) != 1 {
		return fmt.Errorf("invalid value: map, expected map with a single key")
	}
	pair := obj.Pairs[0]
	switch pair.Key {
	case "Physical":
		xRaw, yRaw, err := decodePairStruct(pair.Val, "PhysicalPosition", "x", "y")
		if err != nil {
			return err
		}
		x, err := decodeWireI32(xRaw)
		if err != nil {
			return err
		}
		y, err := decodeWireI32(yRaw)
		if err != nil {
			return err
		}
		p.pos = dpi.PhysicalPosition{X: x, Y: y}
		return nil
	case "Logical":
		xRaw, yRaw, err := decodePairStruct(pair.Val, "LogicalPosition", "x", "y")
		if err != nil {
			return err
		}
		x, err := decodeWireF64(xRaw)
		if err != nil {
			return err
		}
		y, err := decodeWireF64(yRaw)
		if err != nil {
			return err
		}
		p.pos = dpi.LogicalPosition{X: x, Y: y}
		return nil
	default:
		return fmt.Errorf("unknown variant `%s`, expected `Physical` or `Logical`", pair.Key)
	}
}

type wireSize struct {
	size dpi.Size
}

func (s *wireSize) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	if str, ok := v.(string); ok {
		if str == "Physical" || str == "Logical" {
			return fmt.Errorf("invalid type: unit variant, expected newtype variant")
		}
		return fmt.Errorf("unknown variant `%s`, expected `Physical` or `Logical`", str)
	}
	obj, ok := v.(*serdejson.Object)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "string or map"}
	}
	if len(obj.Pairs) != 1 {
		return fmt.Errorf("invalid value: map, expected map with a single key")
	}
	pair := obj.Pairs[0]
	switch pair.Key {
	case "Physical":
		wRaw, hRaw, err := decodePairStruct(pair.Val, "PhysicalSize", "width", "height")
		if err != nil {
			return err
		}
		w, err := decodeWireU32(wRaw)
		if err != nil {
			return err
		}
		h, err := decodeWireU32(hRaw)
		if err != nil {
			return err
		}
		s.size = dpi.PhysicalSize{Width: w, Height: h}
		return nil
	case "Logical":
		wRaw, hRaw, err := decodePairStruct(pair.Val, "LogicalSize", "width", "height")
		if err != nil {
			return err
		}
		w, err := decodeWireF64(wRaw)
		if err != nil {
			return err
		}
		h, err := decodeWireF64(hRaw)
		if err != nil {
			return err
		}
		s.size = dpi.LogicalSize{Width: w, Height: h}
		return nil
	default:
		return fmt.Errorf("unknown variant `%s`, expected `Physical` or `Logical`", pair.Key)
	}
}

func decodePairStruct(v any, typeName, f0, f1 string) (any, any, error) {
	switch v.(type) {
	case *serdejson.Object, []any:
	default:
		return nil, nil, &wireTypeError{got: describeWireValue(v), want: "struct " + typeName}
	}
	fields, err := serdejson.Struct(v,
		serdejson.Field{Name: f0},
		serdejson.Field{Name: f1},
	)
	if err != nil {
		return nil, nil, err
	}
	return fields[f0], fields[f1], nil
}

type wireColor tauriutils.Color

func (c *wireColor) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	switch x := v.(type) {
	case string:
		parsed, err := tauriutils.ParseColor(x)
		if err != nil {
			return err
		}
		*c = wireColor(parsed)
		return nil
	case []any:
		if len(x) == 3 || len(x) == 4 {
			r, e1 := decodeWireU8(x[0])
			g, e2 := decodeWireU8(x[1])
			b, e3 := decodeWireU8(x[2])
			a := uint8(255)
			var e4 error
			if len(x) == 4 {
				a, e4 = decodeWireU8(x[3])
			}
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
				*c = wireColor{R: r, G: g, B: b, A: a}
				return nil
			}
		}
	case *serdejson.Object:
		m := serdejson.Generic(x).(map[string]any)
		rv, okR := m["red"]
		gv, okG := m["green"]
		bv, okB := m["blue"]
		if okR && okG && okB {
			r, e1 := decodeWireU8(rv)
			g, e2 := decodeWireU8(gv)
			b, e3 := decodeWireU8(bv)
			a := uint8(255)
			var e4 error
			if av, okA := m["alpha"]; okA {
				a, e4 = decodeWireU8(av)
			}
			if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
				*c = wireColor{R: r, G: g, B: b, A: a}
				return nil
			}
		}
	}
	return fmt.Errorf("data did not match any variant of untagged enum InnerColor")
}

type wireWindowConfig struct {
	cfg tauriutils.WindowConfig
}

func (c *wireWindowConfig) UnmarshalJSON(data []byte) error {
	cfg, err := tauriutils.DecodeWindowConfig(data)
	if err != nil {
		return err
	}
	c.cfg = cfg
	return nil
}

func decodeWireU8(v any) (uint8, error) {
	switch n := v.(type) {
	case uint64:
		if n <= 255 {
			return uint8(n), nil
		}
		return 0, fmt.Errorf("invalid value: integer `%d`, expected u8", n)
	case int64:
		if n >= 0 && n <= 255 {
			return uint8(n), nil
		}
		return 0, fmt.Errorf("invalid value: integer `%d`, expected u8", n)
	default:
		return 0, &wireTypeError{got: describeWireValue(v), want: "u8"}
	}
}

func decodeWireU32(v any) (uint32, error) {
	switch n := v.(type) {
	case uint64:
		if n <= math.MaxUint32 {
			return uint32(n), nil
		}
		return 0, fmt.Errorf("invalid value: integer `%d`, expected u32", n)
	case int64:
		if n >= 0 && n <= math.MaxUint32 {
			return uint32(n), nil
		}
		return 0, fmt.Errorf("invalid value: integer `%d`, expected u32", n)
	default:
		return 0, &wireTypeError{got: describeWireValue(v), want: "u32"}
	}
}

func decodeWireI32(v any) (int32, error) {
	switch n := v.(type) {
	case int64:
		if n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), nil
		}
		return 0, fmt.Errorf("invalid value: integer `%d`, expected i32", n)
	case uint64:
		if n <= math.MaxInt32 {
			return int32(n), nil
		}
		return 0, fmt.Errorf("invalid value: integer `%d`, expected i32", n)
	default:
		return 0, &wireTypeError{got: describeWireValue(v), want: "i32"}
	}
}

func decodeWireF64(v any) (float64, error) {
	switch n := v.(type) {
	case float64:
		return n, nil
	case int64:
		return float64(n), nil
	case uint64:
		return float64(n), nil
	default:
		return 0, &wireTypeError{got: describeWireValue(v), want: "f64"}
	}
}

func getTargetWebviewErr(invoke ipc.Invoke, label *string) (*Webview, error) {
	caller, ok := invoke.Message.Webview().(*Webview)
	if !ok || caller == nil {
		return nil, MissingSliceError{"webview handle"}
	}
	if label != nil && *label != "" {
		target := caller.GetWebview(*label)
		if target == nil {
			return nil, &taurierr.Error{Kind: ErrKindWebviewNotFound}
		}
		return target, nil
	}
	return caller, nil
}

func webviewDispatcherOrErr(target *Webview, op string) (rt.WebviewDispatch, error) {
	if target.Dispatcher() == nil {
		return nil, MissingSliceError{"webview/mod.rs " + op}
	}
	return target.Dispatcher(), nil
}

type webviewWindowCreator interface {
	CreateWebviewWindowFromConfig(cfg tauriutils.WindowConfig) error
}

// createChildWebview implements desktop_commands::create_webview. Stable
// builds reject the command before parsing any arguments.
func createChildWebview(invoke ipc.Invoke, plugin string) (ipc.IpcResponse, *ipc.InvokeError) {
	app := appHandleFromInvoke(invoke)
	if app == nil || app.core.context == nil || !app.core.context.Unstable {
		return nil, invokeErrPtr(&taurierr.Error{Kind: ErrKindUnstableFeatureNotSupported})
	}
	label, ie := decodeArgAsync[string](invoke, plugin, "windowLabel")
	if ie != nil {
		return nil, ie
	}
	options, ie := decodeArgAsync[wireWindowConfig](invoke, plugin, "options")
	if ie != nil {
		return nil, ie
	}
	window := app.GetWindow(label)
	if window == nil {
		return nil, invokeErrPtr(&taurierr.Error{Kind: ErrKindWindowNotFound})
	}
	c := &options.cfg
	if c.X == nil {
		return nil, invokeErrPtr(fmt.Errorf("missing parameter `options.x`"))
	}
	if c.Y == nil {
		return nil, invokeErrPtr(fmt.Errorf("missing parameter `options.y`"))
	}
	builder, err := WebviewBuilderFromConfig(c)
	if err != nil {
		return nil, invokeErrPtr(err)
	}
	_, err = window.AddChild(builder, dpi.LogicalPosition{X: *c.X, Y: *c.Y}, dpi.LogicalSize{Width: c.Width, Height: c.Height})
	if err != nil {
		return nil, invokeErrPtr(err)
	}
	return jsonIpcResp(nil)
}

// webviewPlugin mirrors tauri::webview::plugin::init with devtools disabled
// by default (matching a release build without the devtools feature). Callers
// that enable devtools use webviewPluginWithDevtools.
func webviewPlugin() (*Plugin, error) {
	return webviewPluginWithDevtools(false)
}

// webviewPluginWithDevtools mirrors tauri::webview::plugin::init with the
// caller's build devtools setting (cfg(any(debug_assertions, feature = "devtools"))).
func webviewPluginWithDevtools(devtools bool) (*Plugin, error) {
	return webviewPluginForOS(runtime.GOOS, devtools)
}

func webviewPluginForOS(goos string, devtools bool) (*Plugin, error) {
	desktop := isDesktopOS(goos)
	script := webviewInitScript(goos, devtools)
	var initScript *rt.InitializationScript
	if script != "" {
		initScript = &rt.InitializationScript{
			Script:           script,
			ForMainFrameOnly: true,
		}
	}

	return &Plugin{
		Name:                 "webview",
		InitializationScript: initScript,
		ExtendAPI: func(invoke ipc.Invoke) bool {
			const plugin = "webview"
			cmd := invoke.Message.Command()
			switch cmd {
			case "get_all_webviews":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					app, err := appHandleOrErr(invoke)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					wvs := app.Webviews()
					out := make([]webviewRef, 0, len(wvs))
					for _, wv := range wvs {
						if wv == nil {
							continue
						}
						winLabel := ""
						if wv.Window() != nil {
							winLabel = wv.Window().Label()
						}
						out = append(out, webviewRef{
							WindowLabel: winLabel,
							Label:       wv.Label(),
						})
					}
					return jsonIpcResp(out)
				})
				return true

			case "create_webview_window":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					options, ie := decodeArgAsync[wireWindowConfig](invoke, plugin, "options")
					if ie != nil {
						return nil, ie
					}
					app, err := appHandleOrErr(invoke)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if app.GetWebview(options.cfg.Label) != nil {
						return nil, invokeErrPtr(&taurierr.Error{
							Kind: ErrKindWebviewLabelAlreadyExists,
							Arg0: options.cfg.Label,
						})
					}
					if app.GetWindow(options.cfg.Label) != nil {
						return nil, invokeErrPtr(&taurierr.Error{
							Kind: ErrKindWindowLabelAlreadyExists,
							Arg0: options.cfg.Label,
						})
					}
					if c, ok := any(app).(webviewWindowCreator); ok {
						if err := c.CreateWebviewWindowFromConfig(options.cfg); err != nil {
							return nil, invokeErrPtr(err)
						}
						return jsonIpcResp(nil)
					}
					return nil, invokeErrPtr(MissingSliceError{"webview/webview_window.rs build"})
				})
				return true
			}

			if !desktop {
				return false
			}

			switch cmd {
			case "create_webview":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					return createChildWebview(invoke, plugin)
				})
				return true

			case "webview_position":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "position")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					pos, err := disp.Position()
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(map[string]int32{"x": pos.X, "y": pos.Y})
				})
				return true

			case "webview_size":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "size")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					sz, err := disp.Size()
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(map[string]uint32{"width": sz.Width, "height": sz.Height})
				})
				return true

			case "print":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "print")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.Print(); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "webview_close":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if _, err := webviewDispatcherOrErr(target, "close"); err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := target.Close(); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "set_webview_size":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					value, ie := decodeArgAsync[wireSize](invoke, plugin, "value")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "set_size")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.SetSize(value.size); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "set_webview_position":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					value, ie := decodeArgAsync[wirePosition](invoke, plugin, "value")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "set_position")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.SetPosition(value.pos); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "set_webview_focus":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "set_focus")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.SetFocus(); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "set_webview_auto_resize":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					value, ie := decodeArgAsync[bool](invoke, plugin, "value")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "set_auto_resize")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.SetAutoResize(value); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "webview_hide":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "hide")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.Hide(); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "webview_show":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "show")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.Show(); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "set_webview_zoom":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					value, ie := decodeArgAsync[float64](invoke, plugin, "value")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "set_zoom")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.SetZoom(value); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "set_webview_background_color":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					value, ie := decodeArgAsync[*wireColor](invoke, plugin, "value")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "set_background_color")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					var color *tauriutils.Color
					if value != nil {
						c := tauriutils.Color(*value)
						color = &c
					}
					if err := disp.SetBackgroundColor(color); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "clear_all_browsing_data":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "clear_all_browsing_data")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if err := disp.ClearAllBrowsingData(); err != nil {
						return nil, invokeErrPtr(err)
					}
					return jsonIpcResp(nil)
				})
				return true

			case "reparent":
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					windowLabel, ie := decodeArgAsync[string](invoke, plugin, "window")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					if win := target.GetWindow(windowLabel); win != nil {
						// Tauri checks both owners in stable builds. Release the
						// current window lock before enumerating its webviews.
						c := target.manager().context
						if (c == nil || !c.Unstable) && (target.Window().isWebviewWindow() || win.isWebviewWindow()) {
							return nil, invokeErrPtr(&Error{Kind: ErrKindCannotReparentWebviewWindow})
						}
						if err := target.Reparent(win); err != nil {
							return nil, invokeErrPtr(err)
						}
					}
					return jsonIpcResp(nil)
				})
				return true

			case "internal_toggle_devtools":
				if !devtools {
					return false
				}
				invoke.Resolver.RespondAsync(func() (ipc.IpcResponse, *ipc.InvokeError) {
					label, ie := decodeArgAsync[*string](invoke, plugin, "label")
					if ie != nil {
						return nil, ie
					}
					target, err := getTargetWebviewErr(invoke, label)
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					disp, err := webviewDispatcherOrErr(target, "devtools")
					if err != nil {
						return nil, invokeErrPtr(err)
					}
					// Match upstream Webview::is_devtools_open(): errors are treated as closed.
					open, _ := disp.IsDevtoolsOpen()
					if open {
						disp.CloseDevtools()
					} else {
						disp.OpenDevtools()
					}
					return jsonIpcResp(nil)
				})
				return true

			default:
				return false
			}
		},
	}, nil
}
