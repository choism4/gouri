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
		fields, err := serdejson.Struct(pair.Val,
			serdejson.Field{Name: "x"},
			serdejson.Field{Name: "y"},
		)
		if err != nil {
			return err
		}
		x, err := decodeWireI32(fields["x"])
		if err != nil {
			return err
		}
		y, err := decodeWireI32(fields["y"])
		if err != nil {
			return err
		}
		p.pos = dpi.PhysicalPosition{X: x, Y: y}
		return nil
	case "Logical":
		fields, err := serdejson.Struct(pair.Val,
			serdejson.Field{Name: "x"},
			serdejson.Field{Name: "y"},
		)
		if err != nil {
			return err
		}
		x, err := decodeWireF64(fields["x"])
		if err != nil {
			return err
		}
		y, err := decodeWireF64(fields["y"])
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
		fields, err := serdejson.Struct(pair.Val,
			serdejson.Field{Name: "width"},
			serdejson.Field{Name: "height"},
		)
		if err != nil {
			return err
		}
		w, err := decodeWireU32(fields["width"])
		if err != nil {
			return err
		}
		h, err := decodeWireU32(fields["height"])
		if err != nil {
			return err
		}
		s.size = dpi.PhysicalSize{Width: w, Height: h}
		return nil
	case "Logical":
		fields, err := serdejson.Struct(pair.Val,
			serdejson.Field{Name: "width"},
			serdejson.Field{Name: "height"},
		)
		if err != nil {
			return err
		}
		w, err := decodeWireF64(fields["width"])
		if err != nil {
			return err
		}
		h, err := decodeWireF64(fields["height"])
		if err != nil {
			return err
		}
		s.size = dpi.LogicalSize{Width: w, Height: h}
		return nil
	default:
		return fmt.Errorf("unknown variant `%s`, expected `Physical` or `Logical`", pair.Key)
	}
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
	label string
	raw   any
}

func (c *wireWindowConfig) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	obj, ok := v.(*serdejson.Object)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "struct WindowConfig"}
	}
	c.raw = serdejson.Generic(obj)
	if m, ok := c.raw.(map[string]any); ok {
		if lv, exists := m["label"]; exists {
			s, ok := lv.(string)
			if !ok {
				return &wireTypeError{got: describeWireValue(lv), want: "a string"}
			}
			c.label = s
		} else {
			c.label = tauriutils.DefaultWindowConfig().Label
		}
	}
	return nil
}

func decodeWireU8(v any) (uint8, error) {
	u, err := decodeWireU32(v)
	if err != nil || u > 255 {
		return 0, fmt.Errorf("invalid value: %s, expected u8", describeWireValue(v))
	}
	return uint8(u), nil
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

func getTargetWebview(invoke ipc.Invoke, label *string) (*Webview, bool) {
	caller, ok := invoke.Message.Webview().(*Webview)
	if !ok || caller == nil {
		_ = invoke.Resolver.Reject(MissingSliceError{"webview handle"})
		return nil, false
	}
	if label != nil && *label != "" {
		target := caller.GetWebview(*label)
		if target == nil {
			_ = invoke.Resolver.Reject(&taurierr.Error{Kind: ErrKindWebviewNotFound})
			return nil, false
		}
		return target, true
	}
	return caller, true
}

func requireWebviewDispatcher(invoke ipc.Invoke, target *Webview, op string) (rt.WebviewDispatch, bool) {
	if target.Dispatcher() == nil {
		_ = invoke.Resolver.Reject(MissingSliceError{"webview/mod.rs " + op})
		return nil, false
	}
	return target.Dispatcher(), true
}

type webviewWindowCreator interface {
	CreateWebviewWindowFromConfig(cfg any) error
}

type webviewReparenter interface {
	Reparent(window *Window) error
}

// webviewPlugin mirrors tauri::webview::plugin::init.
func webviewPlugin() (*Plugin, error) {
	return webviewPluginForOS(runtime.GOOS, true)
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
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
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
				_ = invoke.Resolver.ResolveAny(out)
				return true

			case "create_webview_window":
				cfg, ok := decodeCommandArg[wireWindowConfig](invoke, plugin, "options")
				if !ok {
					return true
				}
				app, ok := requireAppHandle(invoke)
				if !ok {
					return true
				}
				if app.GetWebview(cfg.label) != nil {
					_ = invoke.Resolver.Reject(&taurierr.Error{
						Kind: ErrKindWebviewLabelAlreadyExists,
						Arg0: cfg.label,
					})
					return true
				}
				if app.GetWindow(cfg.label) != nil {
					_ = invoke.Resolver.Reject(&taurierr.Error{
						Kind: ErrKindWindowLabelAlreadyExists,
						Arg0: cfg.label,
					})
					return true
				}
				if c, ok := any(app).(webviewWindowCreator); ok {
					resolveCommandResult(invoke, nil, c.CreateWebviewWindowFromConfig(cfg.raw))
					return true
				}
				_ = invoke.Resolver.Reject(MissingSliceError{"webview/webview_window.rs build"})
				return true
			}

			if !desktop {
				return false
			}

			switch cmd {
			case "create_webview":
				_ = invoke.Resolver.Reject(&taurierr.Error{Kind: ErrKindUnstableFeatureNotSupported})
				return true

			case "webview_position":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "position")
				if !ok {
					return true
				}
				pos, err := disp.Position()
				resolveCommandResult(invoke, map[string]int32{"x": pos.X, "y": pos.Y}, err)
				return true

			case "webview_size":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "size")
				if !ok {
					return true
				}
				sz, err := disp.Size()
				resolveCommandResult(invoke, map[string]uint32{"width": sz.Width, "height": sz.Height}, err)
				return true

			case "print":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "print")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.Print())
				return true

			case "webview_close":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "close")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.Close())
				return true

			case "set_webview_size":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				value, ok := decodeCommandArg[wireSize](invoke, plugin, "value")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "set_size")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.SetSize(value.size))
				return true

			case "set_webview_position":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				value, ok := decodeCommandArg[wirePosition](invoke, plugin, "value")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "set_position")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.SetPosition(value.pos))
				return true

			case "set_webview_focus":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "set_focus")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.SetFocus())
				return true

			case "set_webview_auto_resize":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				value, ok := decodeCommandArg[bool](invoke, plugin, "value")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "set_auto_resize")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.SetAutoResize(value))
				return true

			case "webview_hide":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "hide")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.Hide())
				return true

			case "webview_show":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "show")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.Show())
				return true

			case "set_webview_zoom":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				value, ok := decodeCommandArg[float64](invoke, plugin, "value")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "set_zoom")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.SetZoom(value))
				return true

			case "set_webview_background_color":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				value, ok := decodeCommandArg[*wireColor](invoke, plugin, "value")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "set_background_color")
				if !ok {
					return true
				}
				var color *tauriutils.Color
				if value != nil {
					c := tauriutils.Color(*value)
					color = &c
				}
				resolveCommandResult(invoke, nil, disp.SetBackgroundColor(color))
				return true

			case "clear_all_browsing_data":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "clear_all_browsing_data")
				if !ok {
					return true
				}
				resolveCommandResult(invoke, nil, disp.ClearAllBrowsingData())
				return true

			case "reparent":
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				windowLabel, ok := decodeCommandArg[string](invoke, plugin, "window")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				if win := target.GetWindow(windowLabel); win != nil {
					if rep, ok := any(target).(webviewReparenter); ok {
						resolveCommandResult(invoke, nil, rep.Reparent(win))
						return true
					}
					_ = invoke.Resolver.Reject(MissingSliceError{"webview/mod.rs reparent"})
					return true
				}
				_ = invoke.Resolver.ResolveAny(nil)
				return true

			case "internal_toggle_devtools":
				if !devtools {
					return false
				}
				label, ok := decodeCommandArg[*string](invoke, plugin, "label")
				if !ok {
					return true
				}
				target, ok := getTargetWebview(invoke, label)
				if !ok {
					return true
				}
				disp, ok := requireWebviewDispatcher(invoke, target, "devtools")
				if !ok {
					return true
				}
				open, err := disp.IsDevtoolsOpen()
				if err != nil {
					_ = invoke.Resolver.Reject(err)
					return true
				}
				if open {
					disp.CloseDevtools()
				} else {
					disp.OpenDevtools()
				}
				_ = invoke.Resolver.ResolveAny(nil)
				return true

			default:
				return false
			}
		},
	}, nil
}
