// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type testIPCWebview struct {
	label string
	win   *Window
	table *resources.ResourceTable
}

func (w *testIPCWebview) Label() string                                { return w.label }
func (w *testIPCWebview) IsRegistered() bool                           { return true }
func (w *testIPCWebview) Eval(js string) error                         { return nil }
func (w *testIPCWebview) ChannelQueue() *ipc.ChannelDataIpcQueue       { return nil }
func (w *testIPCWebview) ChannelInterceptor() ipc.ChannelInterceptorFn { return nil }
func (w *testIPCWebview) StateManager() any                            { return nil }

type windowAnswer struct {
	ok      bool
	payload string
}

// startWindowCmd calls the handler, which returns before the command has answered.
func startWindowCmd(wv *Webview, cmd string, body ipc.InvokeBody) (handled bool, answer <-chan windowAnswer) {
	out := make(chan windowAnswer, 1)
	resolver := ipc.NewInvokeResolver(wv, func(_ ipc.Webview, _ string, resp ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		if resp.IsErr {
			out <- windowAnswer{false, string(resp.Err.Value)}
			return
		}
		out <- windowAnswer{true, string(resp.Ok.JSON)}
	}, cmd, ipc.CallbackFn(0), ipc.CallbackFn(1))
	handled = handleWindowPluginInvoke(ipc.Invoke{Message: ipc.NewInvokeMessage(wv, cmd, body, nil), Resolver: resolver})
	return handled, out
}

func webviewOf(win *Window) *Webview {
	return &Webview{
		managerRef: managerRef{app: win.AppHandle(), table: resources.NewTable(), target: event.TargetOfWebview(win.Label())},
		window:     win,
	}
}

// invokeWindowCmd waits for the answer of a command.
func invokeWindowCmd(t *testing.T, win *Window, cmd string, body ipc.InvokeBody) (handled bool, ok bool, payload string) {
	t.Helper()
	handled, answer := startWindowCmd(webviewOf(win), cmd, body)
	if !handled {
		return false, false, ""
	}
	select {
	case out := <-answer:
		return true, out.ok, out.payload
	case <-time.After(20 * time.Second):
		t.Fatalf("no answer to %q", cmd)
		return true, false, ""
	}
}

// sameJSON compares two texts as JSON, and numbers as they are written: 1 is not 1.0.
func sameJSON(t *testing.T, got, want []byte) bool {
	t.Helper()
	var values [2]any
	for i, text := range [][]byte{got, want} {
		dec := json.NewDecoder(bytes.NewReader(text))
		dec.UseNumber()
		if err := dec.Decode(&values[i]); err != nil {
			t.Fatalf("%v in %q", err, text)
		}
	}
	return reflect.DeepEqual(values[0], values[1])
}

type oracleRow struct {
	Kind, Case, Cmd, Type string
	OK                    bool
	JSON, Input, Value    json.RawMessage
	Raw                   []int
	Error                 string

	SameLabelEq *bool  `json:"same_label_eq"`
	DiffLabelEq *bool  `json:"diff_label_eq"`
	MainLabel   string `json:"main_label"`
	SecondLabel string `json:"second_label"`
	Labels      []string
}

// TestWindowPluginCompareOracle gives every row of the recording of tauri 2.12.7 to this package. The
// answers have to be the same: the values that a getter returns, and the texts of the errors.
func TestWindowPluginCompareOracle(t *testing.T) {
	saveWindowGOOS(t, "linux")
	app, win, disp, _, handle := newTestWindowEnv(t, "main")
	second, err := app.manager().AttachWindow(app, rt.DetachedWindow{ID: 8, Label: "second", Dispatcher: &fakeRTDispatcher{}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// What MockRuntime answers, so that the replay sees how a value is written and not which one it is.
	mock := &fakeRTDispatcher{scale: 1, visible: true, enabled: true, maximizable: true, minimizable: true, closable: true, theme: tauriutils.ThemeLight}
	win.detached.Dispatcher = mock
	handle.cursor = dpi.PhysicalPositionF64{}
	_ = disp

	marshal := func(v any) []byte {
		text, err := serdejson.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return []byte(text)
	}
	f, err := os.Open(filepath.Join("testdata", "window_compare.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	kinds, withoutImages := map[string]int{}, 0
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		var row oracleRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		kinds[row.Kind]++
		if row.Kind == "ipc" {
			body := ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: row.JSON}
			if row.Raw != nil {
				body = ipc.InvokeBody{Kind: ipc.InvokeBodyRaw}
				for _, b := range row.Raw {
					body.Raw = append(body.Raw, byte(b))
				}
			}
			handled, ok, got := invokeWindowCmd(t, win, strings.TrimPrefix(row.Cmd, "plugin:window|"), body)
			// The recording is without the features image-png and image-ico, this port has both.
			for _, what := range []string{"a file path", "raw bytes"} {
				if text := `"expected RGBA image data, found ` + what + `"`; string(row.Value) == text && handled && !ok {
					withoutImages++
					got = text
				}
			}
			if !handled || ok != row.OK || !sameJSON(t, []byte(got), row.Value) {
				t.Errorf("%s: handled %t, ok %t\n sent %s\n  got %s\n want %s", row.Case, handled, ok, row.JSON, got, row.Value)
			}
			continue
		}
		var got []byte
		want := []byte(row.Value)
		switch row.Kind {
		case "decode":
			got, err = decodeForOracle(t, row)
			if err != nil {
				got = marshal(err.Error())
			}
			if (err == nil) != row.OK {
				t.Errorf("%s of %s: %v, want ok %t", row.Type, row.Input, err, row.OK)
			}
		case "window_config_default":
			cfg := tauriutils.DefaultWindowConfig()
			got, err = cfg.MarshalJSON()
		case "from_config_missing_parent":
			cfg := tauriutils.DefaultWindowConfig()
			cfg.Label, cfg.Parent = "child", ptr("nonexistent")
			_, buildErr := WindowBuilderFromConfig(app, &cfg)
			if buildErr == nil || buildErr.Error() != row.Error {
				t.Errorf("missing parent: %v, want %s", buildErr, row.Error)
			}
			continue
		case "window_equality":
			if win.Equal(win) != *row.SameLabelEq || win.Equal(second) != *row.DiffLabelEq || win.Label() != row.MainLabel || second.Label() != row.SecondLabel {
				t.Errorf("window_equality: want %+v", row)
			}
			continue
		case "effects_builder":
			cfg := tauriutils.DefaultWindowConfig()
			cfg.WindowEffects = ptr(NewEffectsBuilder().Effect(tauriutils.WindowEffectBlur).Effects(tauriutils.WindowEffectHudWindow).
				ClearEffects().Effect(tauriutils.WindowEffectMica).State(tauriutils.WindowEffectStateActive).
				Radius(12.5).Color(Color{R: 1, G: 2, B: 3, A: 4}).Interactive(true).Build())
			got = effectsOf(t, cfg)
		case "monitor_json":
			got = marshal(MonitorFromRuntime(rt.Monitor{
				Name: ptr("Primary"), Size: dpi.PhysicalSize{Width: 1920, Height: 1080}, Position: dpi.PhysicalPosition{X: 10, Y: 20},
				WorkArea:    rt.PhysicalRect{Position: dpi.PhysicalPosition{Y: 24}, Size: dpi.PhysicalSize{Width: 1920, Height: 1056}},
				ScaleFactor: 2,
			}))
		case "dpi_json":
			var in struct {
				SizeLogical  json.RawMessage `json:"size_logical"`
				SizePhysical json.RawMessage `json:"size_physical"`
				PosLogical   json.RawMessage `json:"pos_logical"`
				PosPhysical  json.RawMessage `json:"pos_physical"`
				Dark         string          `json:"theme_dark"`
				Light        string          `json:"theme_light"`
			}
			if err := json.Unmarshal(sc.Bytes(), &in); err != nil {
				t.Fatal(err)
			}
			for name, x := range map[string]struct {
				in   json.RawMessage
				want any
			}{
				"size_logical": {in.SizeLogical, dpi.LogicalSize{Width: 800, Height: 600}}, "size_physical": {in.SizePhysical, dpi.PhysicalSize{Width: 1600, Height: 1200}},
			} {
				v, _ := serdejson.Parse(x.in)
				if got, err := decodeSize(v); err != nil || got != x.want {
					t.Errorf("%s: %v, %v", name, got, err)
				}
			}
			for name, x := range map[string]struct {
				in   json.RawMessage
				want any
			}{
				"pos_logical": {in.PosLogical, dpi.LogicalPosition{X: 12.5, Y: -4}}, "pos_physical": {in.PosPhysical, dpi.PhysicalPosition{X: -10, Y: 20}},
			} {
				v, _ := serdejson.Parse(x.in)
				if got, err := decodePosition(v); err != nil || got != x.want {
					t.Errorf("%s: %v, %v", name, got, err)
				}
			}
			if string(tauriutils.ThemeDark) != in.Dark || string(tauriutils.ThemeLight) != in.Light {
				t.Errorf("themes are %q and %q", in.Dark, in.Light)
			}
			continue
		case "ipc_after_create":
			_, _, labels := invokeWindowCmd(t, win, "get_all_windows", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)})
			got, want = []byte(labels), marshal(row.Labels)
		default:
			t.Fatalf("unknown kind %q", row.Kind)
		}
		if err == nil && got == nil || !sameJSON(t, got, want) {
			t.Errorf("%s %s: %v\n sent %s\n  got %s\n want %s", row.Kind, row.Type, err, row.Input, got, want)
		}
		err = nil
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if want := (map[string]int{
		"ipc": 589, "decode": 841, "window_config_default": 1, "from_config_missing_parent": 1, "window_equality": 1,
		"effects_builder": 1, "monitor_json": 1, "dpi_json": 1, "ipc_after_create": 1,
	}); !reflect.DeepEqual(kinds, want) {
		t.Errorf("the recording has %v, want %v", kinds, want)
	}
	if withoutImages != 4 {
		t.Errorf("%d rows are about the features for images, want 4", withoutImages)
	}
}

func effectsOf(t *testing.T, cfg tauriutils.WindowConfig) []byte {
	t.Helper()
	text, err := cfg.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ WindowEffects json.RawMessage }
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	return out.WindowEffects
}

func decodeForOracle(t *testing.T, row oracleRow) ([]byte, error) {
	t.Helper()
	v, err := serdejson.Parse(row.Input)
	if err != nil {
		t.Fatal(err)
	}
	if row.Type == "WindowEffectsConfig" {
		effects, err := decodeEffectsWith(v, effectsShape)
		if err != nil {
			return nil, err
		}
		cfg := tauriutils.DefaultWindowConfig()
		cfg.WindowEffects = &effects
		return effectsOf(t, cfg), nil
	}
	cfg, err := decodeWindowConfigWith(v, windowConfigShape, false)
	if err != nil {
		return nil, err
	}
	return cfg.MarshalJSON()
}

// TestWindowPluginPassesValues has what the recording cannot show, as MockRuntime ignores the setters:
// the value that arrives at the runtime.
func TestWindowPluginPassesValues(t *testing.T) {
	saveWindowGOOS(t, "linux")
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	for _, tc := range [][3]string{
		{"set_resizable", `false`, "SetResizable(false)"},
		{"set_title", `"a\"b"`, `SetTitle("a\"b")`},
		{"set_size", `{"Physical":[640,480]}`, "SetSize(dpi.PhysicalSize{Width:640 Height:480})"},
		{"set_size", `{"Logical":{"height":2,"width":1.5}}`, "SetSize(dpi.LogicalSize{Width:1.5 Height:2})"},
		{"set_min_size", `{"Physical":{"width":4294967295,"height":0}}`, "SetMinSize(dpi.PhysicalSize{Width:4294967295 Height:0})"},
		{"set_max_size", `null`, "SetMaxSize(<nil><nil>)"},
		{"set_position", `{"Physical":{"x":-3,"y":4}}`, "SetPosition(dpi.PhysicalPosition{X:-3 Y:4})"},
		{"set_cursor_position", `{"Logical":{"x":-3.5,"y":4}}`, "SetCursorPosition(dpi.LogicalPosition{X:-3.5 Y:4})"},
		{"set_fullscreen_on_monitor", `{"x":1.5,"y":2}`, "SetFullscreenOnMonitor(1.5,2)"},
		{"set_background_color", `[1,2,3]`, "SetBackgroundColor(1,2,3,255)"},
		{"set_background_color", `{"red":1,"green":2,"blue":3,"alpha":4}`, "SetBackgroundColor(1,2,3,4)"},
		{"set_background_color", `null`, "SetBackgroundColor(nil)"},
		{"set_theme", `"DARK"`, "SetTheme(dark)"},
		{"set_badge_count", `-5`, "SetBadgeCount(-5)"},
		{"set_cursor_icon", `"Hand"`, "SetCursorIcon(" + fmt.Sprint(rt.CursorIconHand) + ")"},
		{"start_resize_dragging", `{"NorthEast":null}`, "StartResizeDragging(" + fmt.Sprint(rt.ResizeDirectionNorthEast) + ")"},
		{"request_user_attention", `{"type":"Critical"}`, "RequestUserAttention(" + fmt.Sprint(rt.UserAttentionTypeCritical) + ")"},
		{"set_icon", `{"rgba":[1,2,3,4],"width":1,"height":1}`, "SetIcon(1x1)"},
		{"set_simple_fullscreen", `true`, "SetFullscreen(true)"},
	} {
		disp.calls = nil
		handled, ok, answer := invokeWindowCmd(t, win, tc[0], ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":` + tc[1] + `}`)})
		if !handled || !ok || answer != "null" || !slices.Equal(disp.calls, []string{tc[2]}) {
			t.Errorf("%s %s: ok %t, answer %s, calls %v, want %s", tc[0], tc[1], ok, answer, disp.calls, tc[2])
		}
	}
	progress := func(value string) rt.ProgressBarState {
		t.Helper()
		if _, ok, answer := invokeWindowCmd(t, win, "set_progress_bar", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":` + value + `}`)}); !ok {
			t.Fatal(answer)
		}
		return disp.progressSeen
	}
	for _, value := range []string{`{"status":"paused","progress":7}`, `["paused",7]`} {
		if p := progress(value); p.Status == nil || *p.Status != rt.ProgressBarStatusPaused || p.Progress == nil || *p.Progress != 7 {
			t.Errorf("%s gives %+v", value, p)
		}
	}
	if p := progress(`{"status":null}`); p.Status != nil || p.Progress != nil {
		t.Errorf("null gives %+v", p)
	}
}

// TestWindowCommandsRunLater: the handler returns while a command is still at work, and a panic in a
// command stays there: the promise is never answered, as upstream.
func TestWindowCommandsRunLater(t *testing.T) {
	saveWindowGOOS(t, "linux")
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	body := func(text string) ipc.InvokeBody {
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(text)}
	}
	wv := webviewOf(win)

	begun, goOn := make(chan struct{}), make(chan struct{})
	disp.mainHook = func(f func()) error { close(begun); <-goOn; f(); return nil }
	handled, answer := startWindowCmd(wv, "set_effects", body(`{"value":null}`))
	if !handled {
		t.Fatal("set_effects is unknown")
	}
	<-begun
	select {
	case out := <-answer:
		t.Fatalf("an answer before the command is done: %+v", out)
	default:
	}
	close(goOn)
	if out := <-answer; !out.ok || out.payload != "null" {
		t.Errorf("%+v", out)
	}

	left := make(chan struct{})
	disp.mainHook = func(func()) error { defer close(left); panic("set_effects") }
	handled, answer = startWindowCmd(wv, "set_effects", body(`{"value":null}`))
	if !handled {
		t.Fatal("set_effects is unknown")
	}
	<-left
	disp.mainHook = nil
	if _, ok, text := invokeWindowCmd(t, win, "title", body(`{}`)); !ok {
		t.Error("after a panic:", text)
	}
	select {
	case out := <-answer:
		t.Errorf("a command that panicked has answered: %+v", out)
	default:
	}
}

// TestWindowCommandsUseTheEventLoop: a command that comes in on the main thread, as from a webview,
// does its work there in a later turn of the loop.
func TestWindowCommandsUseTheEventLoop(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	app, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := configuredMock(app, &tauriutils.WindowConfig{Label: "main"}); err != nil {
		t.Fatal(err)
	}
	win := app.GetWindow("main")
	before, err := win.Title()
	if err != nil {
		t.Fatal(err)
	}
	handled, answer := startWindowCmd(app.GetWebview("main"), "set_title", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"new"}`)})
	if !handled {
		t.Fatal("set_title is unknown")
	}
	if out := <-answer; !out.ok { // it is queued for the main thread, which is this one
		t.Fatal(out.payload)
	}
	if title, err := win.Title(); err != nil || title != before {
		t.Errorf("title %q before the loop had a turn, want %q (%v)", title, before, err)
	}
	if err := app.RunIteration(nil); err != nil {
		t.Fatal(err)
	}
	if title, err := win.Title(); err != nil || title != "new" {
		t.Errorf("title %q after a turn (%v)", title, err)
	}
}

// TestWindowPluginCloseAndNull: close asks and destroy does not, and the overlay icon is taken away with null.
func TestWindowPluginCloseAndNull(t *testing.T) {
	saveWindowGOOS(t, "windows")
	_, win, disp, _, _ := newTestWindowEnv(t, "main")
	disp.monitor = nil
	for _, tc := range [][3]string{
		{"close", `{}`, "Close"},
		{"destroy", `{}`, "Destroy"},
		{"primary_monitor", `{}`, "PrimaryMonitor"},
		{"set_overlay_icon", `{"value":null}`, "SetOverlayIcon(nil)"},
		{"set_overlay_icon", `{}`, "SetOverlayIcon(nil)"},
		{"set_overlay_icon", `{"value":{"rgba":[1,2,3,4],"width":1,"height":1}}`, "SetOverlayIcon(1x1)"},
	} {
		disp.calls = nil
		handled, ok, answer := invokeWindowCmd(t, win, tc[0], ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(tc[1])})
		if !handled || !ok || answer != "null" || !slices.Equal(disp.calls, []string{tc[2]}) {
			t.Errorf("%s %s: ok %t, answer %s, calls %v, want %s", tc[0], tc[1], ok, answer, disp.calls, tc[2])
		}
	}
}

// TestWindowArgsDuplicate: a field may have two names, but only one value.
func TestWindowArgsDuplicate(t *testing.T) {
	decode := structure("Test", false, shapeField{[]string{"first", "other"}, scalar[string], required})
	pair := func(key string) serdejson.Pair { return serdejson.Pair{Key: key, Val: "v"} }
	for _, tc := range []struct {
		pairs []serdejson.Pair
		want  string
	}{
		{[]serdejson.Pair{pair("other")}, "<nil>"},
		{[]serdejson.Pair{pair("first"), pair("other")}, "duplicate field `first`"},
	} {
		if _, err := decode(&serdejson.Object{Pairs: tc.pairs}); fmt.Sprint(err) != tc.want {
			t.Errorf("%v: %v, want %s", tc.pairs, err, tc.want)
		}
	}
}

// TestWindowCommandsAreComplete: each command of the permission table has a function, and no more.
func TestWindowCommandsAreComplete(t *testing.T) {
	want := []string{}
	for _, p := range WindowPluginCommands {
		if p.Command != "create" && p.Command != "get_all_windows" {
			want = append(want, p.Command)
		}
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(windowCommands)); !slices.Equal(got, want) {
		t.Errorf("commands %v, want %v", got, want)
	}
}

// TestWindowPermissionsAreThoseOfUpstream compares the table with the page that tauri generates from
// its permissions, and drag.js with the file of the crate.
func TestWindowPermissionsAreThoseOfUpstream(t *testing.T) {
	digest := func(data []byte) string {
		return fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))))
	}
	page, err := os.ReadFile(filepath.Join("testdata", "window_reference.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := digest(page); got != "9c688eabe29028b8e183b656fdcefd06a0d43f0903607c80a61886f38015483b" {
		t.Errorf("window_reference.md is not the file of tauri 2.12.7: %s", got)
	}
	if got := digest([]byte(windowDragScriptTemplate)); got != "2d47d2e302512024af4ded95b89f8b1f5c8d83530d287c252052112901a59888" {
		t.Errorf("window_drag.js is not the file of tauri 2.12.7: %s", got)
	}
	defaults, table, _ := strings.Cut(string(page), "## Permission Table")
	want := map[string]bool{}
	for _, m := range regexp.MustCompile("(?s)`(core:window:[a-z-]+)`.*?(Enables|Denies) the ([a-z_]+) command").FindAllStringSubmatch(table, -1) {
		want[m[3]+" "+m[2]+" "+m[1]] = true
	}
	for _, m := range regexp.MustCompile("(?m)^- `(allow-[a-z-]+)`").FindAllStringSubmatch(defaults, -1) {
		want["default core:window:"+m[1]] = true
	}
	got := map[string]bool{}
	for _, p := range WindowPluginCommands {
		got[p.Command+" Enables "+p.Allow] = true
		got[p.Command+" Denies "+p.Deny] = true
		if p.Default {
			got["default "+p.Allow] = true
		}
	}
	if len(got) != 2*79+28 || !reflect.DeepEqual(got, want) {
		for k := range want {
			if !got[k] {
				t.Errorf("missing: %s", k)
			}
		}
		for k := range got {
			if !want[k] {
				t.Errorf("not upstream: %s", k)
			}
		}
	}
	for _, os := range []string{"macos", "windows", "linux"} {
		if script, want := RenderWindowInitScript(os), strings.Replace(windowDragScriptTemplate, "__TEMPLATE_os_name__", `"`+os+`"`, 1); script != want || strings.Contains(script, "__TEMPLATE") {
			t.Errorf("the script for %s is not the template with the name in it", os)
		}
	}
}

func TestWindowPluginInternalToggleMaximizeAndPlatformGuards(t *testing.T) {
	_, win, disp, _, _ := newTestWindowEnv(t, "main")

	// Not resizable -> neither Maximize nor Unmaximize called
	disp.resizable = false
	disp.maximized = false
	disp.maximizable = true
	disp.calls = nil
	if _, ok, _ := invokeWindowCmd(t, win, "internal_toggle_maximize", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !ok {
		t.Fatal("internal_toggle_maximize failed")
	}
	if slices.Contains(disp.calls, "Maximize") || slices.Contains(disp.calls, "Unmaximize") {
		t.Fatalf("non-resizable window called maximize/unmaximize: %v", disp.calls)
	}

	// Resizable + maximized -> Unmaximize
	disp.resizable = true
	disp.maximized = true
	disp.calls = nil
	if _, ok, _ := invokeWindowCmd(t, win, "internal_toggle_maximize", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !ok {
		t.Fatal("internal_toggle_maximize failed")
	}
	if !slices.Contains(disp.calls, "Unmaximize") {
		t.Fatalf("expected Unmaximize, got %v", disp.calls)
	}

	// Resizable + not maximized + not maximizable -> no Maximize
	disp.maximized = false
	disp.maximizable = false
	disp.calls = nil
	if _, ok, _ := invokeWindowCmd(t, win, "internal_toggle_maximize", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !ok {
		t.Fatal("internal_toggle_maximize failed")
	}
	if slices.Contains(disp.calls, "Maximize") {
		t.Fatalf("non-maximizable window called Maximize: %v", disp.calls)
	}

	// Resizable + not maximized + maximizable -> Maximize
	disp.maximizable = true
	disp.calls = nil
	if _, ok, _ := invokeWindowCmd(t, win, "internal_toggle_maximize", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !ok {
		t.Fatal("internal_toggle_maximize failed")
	}
	if !slices.Contains(disp.calls, "Maximize") {
		t.Fatalf("expected Maximize, got %v", disp.calls)
	}

	// toggle_maximize ignores resizable and maximizable
	disp.resizable = false
	disp.maximizable = false
	disp.maximized = false
	disp.calls = nil
	if _, ok, _ := invokeWindowCmd(t, win, "toggle_maximize", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !ok {
		t.Fatal("toggle_maximize failed")
	}
	if !slices.Contains(disp.calls, "Maximize") {
		t.Fatalf("toggle_maximize expected Maximize, got %v", disp.calls)
	}
	disp.maximized = true
	disp.calls = nil
	if _, ok, _ := invokeWindowCmd(t, win, "toggle_maximize", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !ok {
		t.Fatal("toggle_maximize failed")
	}
	if !slices.Contains(disp.calls, "Unmaximize") {
		t.Fatalf("toggle_maximize expected Unmaximize, got %v", disp.calls)
	}

	// Platform gating
	saveWindowGOOS(t, "linux")
	if h, _, _ := invokeWindowCmd(t, win, "set_badge_label", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); h {
		t.Fatal("set_badge_label should not be handled on linux")
	}
	if h, _, _ := invokeWindowCmd(t, win, "set_overlay_icon", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); h {
		t.Fatal("set_overlay_icon should not be handled on linux")
	}
	saveWindowGOOS(t, "darwin")
	if h, ok, _ := invokeWindowCmd(t, win, "set_badge_label", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"3"}`)}); !h || !ok {
		t.Fatalf("set_badge_label on darwin: handled=%v ok=%v", h, ok)
	}
	saveWindowGOOS(t, "windows")
	if h, ok, _ := invokeWindowCmd(t, win, "set_overlay_icon", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":null}`)}); !h || !ok {
		t.Fatalf("set_overlay_icon on windows: handled=%v ok=%v", h, ok)
	}
	saveWindowGOOS(t, "android")
	if h, _, _ := invokeWindowCmd(t, win, "is_fullscreen", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); h {
		t.Fatal("desktop command is_fullscreen should not be handled on android")
	}
	if h, ok, p := invokeWindowCmd(t, win, "activity_name", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !h || !ok || p != `"MainActivity"` {
		t.Fatalf("activity_name on android: handled=%v ok=%v payload=%s", h, ok, p)
	}
	saveWindowGOOS(t, "ios")
	if h, ok, p := invokeWindowCmd(t, win, "scene_identifier", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}); !h || !ok || p != `"scene-1"` {
		t.Fatalf("scene_identifier on ios: handled=%v ok=%v payload=%s", h, ok, p)
	}
}

func TestWindowPluginInitScriptAndPermissionTable(t *testing.T) {
	if len(WindowPluginCommands) != 79 {
		t.Fatalf("WindowPluginCommands len = %d, want 79", len(WindowPluginCommands))
	}
	defaults := 0
	for _, p := range WindowPluginCommands {
		if p.Default {
			defaults++
		}
		if !strings.HasPrefix(p.Allow, "core:window:allow-") || !strings.HasPrefix(p.Deny, "core:window:deny-") {
			t.Fatalf("bad permission entry: %+v", p)
		}
	}
	if defaults != 28 {
		t.Fatalf("default permissions count = %d, want 28", defaults)
	}
	for goos, name := range map[string]string{"darwin": "macos", "windows": "windows", "linux": "linux"} {
		saveWindowGOOS(t, goos)
		plugin, err := windowPlugin()
		if err != nil {
			t.Fatal(err)
		}
		if s := plugin.InitializationScript; s == nil || !s.ForMainFrameOnly || s.Script != RenderWindowInitScript(name) {
			t.Errorf("the script on %s is not the one for %s", goos, name)
		}
	}
	script := RenderWindowInitScript("macos")
	if !strings.Contains(script, `const osName = "macos"`) || strings.Contains(script, "__TEMPLATE_os_name__") {
		t.Fatalf("RenderWindowInitScript did not substitute osName")
	}
	// Verify verbatim drag.js structure and OS escaping
	scriptWin := RenderWindowInitScript("windows")
	if !strings.Contains(scriptWin, `const osName = "windows"`) || !strings.Contains(scriptWin, "TAURI_DRAG_REGION_ATTR = 'data-tauri-drag-region'") {
		t.Fatalf("RenderWindowInitScript(windows) missing expected template content")
	}
	// Also test set_icon / set_overlay_icon error handling for unknown resource ID
	saveWindowGOOS(t, "linux")
	_, win, _, _, _ := newTestWindowEnv(t, "main")
	if h, ok, p := invokeWindowCmd(t, win, "set_icon", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":99999}`)}); !h || ok {
		t.Fatalf("set_icon unknown rid: handled=%v ok=%v payload=%s", h, ok, p)
	}
	saveWindowGOOS(t, "windows")
	if h, ok, p := invokeWindowCmd(t, win, "set_overlay_icon", ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":99999}`)}); !h || ok {
		t.Fatalf("set_overlay_icon unknown rid: handled=%v ok=%v payload=%s", h, ok, p)
	}
	// Verify set_icon rejects raw bytes payload
	if h, ok, p := invokeWindowCmd(t, win, "set_icon", ipc.InvokeBody{Kind: ipc.InvokeBodyRaw, Raw: []byte{1, 2, 3}}); !h || ok {
		t.Fatalf("set_icon raw body: handled=%v ok=%v payload=%s", h, ok, p)
	}
}

func TestWindowConfigFromLockedUtils(t *testing.T) {
	guitest.Headless(t, "Window options are decoded without creating windows.")
	for _, tc := range []struct{ version, raw, want string }{
		{"2.0.2", `{"backgroundColor":[1,2,3,4]}`, "unknown field `backgroundColor`"},
		{"2.0.2", `{"windowEffects":{"effects":[],"color":[1,2,3]}}`, "invalid length 3, expected tuple struct Color with 4 elements"},
		{"2.1.0", `{"backgroundColor":[1,2,3]}`, ""},
		{"2.4.0", `{"focusable":false}`, "unknown field `focusable`"},
		{"2.7.0", `{"focusable":false,"dataDirectory":"dir"}`, "unknown field `dataDirectory`"},
		{"2.8.0", `{"dataDirectory":"dir"}`, ""},
		{"2.9.3", `{"noRedirectionBitmap":true}`, "unknown field `noRedirectionBitmap`"},
		{"2.9.3", `{"windowEffects":{"effects":["liquidGlassClear"]}}`, "unknown variant `liquidGlassClear`"},
		{"2.10.2", `{"windowEffects":{"effects":["liquidGlassClear"],"interactive":true},"noRedirectionBitmap":true}`, ""},
		{"2.10.2", `{"backgroundColor":"red"}`, "invalid digit found in string"},
		{"2.10.3", `{"backgroundColor":"red"}`, "Invalid hex color, must only contain"},
		{"2.10.4", `{"onNewWindow":{"action":"deny"}}`, "unknown field `onNewWindow`"},
		{"2.11.0", `{"onNewWindow":{"action":"deny"}}`, ""},
		{"2.11.0", `{"onNewWindow":{},"zzz":0}`, "missing field `action`"},
	} {
		v, err := serdejson.Parse([]byte(tc.raw))
		if err != nil {
			t.Fatal(err)
		}
		ctx := &Context{TauriCrateVersion: "2.12.0", TauriDependencies: map[string]string{"tauri/tauri-utils": tc.version}}
		_, err = decodeWindowConfigWith(v, windowConfigShapeFor(windowSchemaFor(ctx)), false)
		if (err == nil) != (tc.want == "") || err != nil && !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("tauri-utils %s %s: %v, want %q", tc.version, tc.raw, err, tc.want)
		}
	}
	v, err := serdejson.Parse([]byte(`{"backgroundColor":"+1+2+3","windowEffects":{"effects":[],"color":"+4+5+6+7"}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := decodeWindowConfigWith(v, windowConfigShapeFor(windowSchemaFor(&Context{TauriDependencies: map[string]string{"tauri/tauri-utils": "2.10.2"}})), false)
	if err != nil || cfg.BackgroundColor == nil || *cfg.BackgroundColor != (Color{R: 1, G: 2, B: 3, A: 255}) ||
		cfg.WindowEffects == nil || cfg.WindowEffects.Color == nil || *cfg.WindowEffects.Color != (Color{R: 4, G: 5, B: 6, A: 7}) {
		t.Fatalf("legacy color normalization failed: %+v, %v", cfg, err)
	}
}
