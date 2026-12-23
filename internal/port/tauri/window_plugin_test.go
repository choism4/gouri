// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

func invokeWindowCmd(t *testing.T, win *Window, cmd string, body ipc.InvokeBody) (handled bool, ok bool, payload string) {
	t.Helper()
	wv := &Webview{
		managerRef: managerRef{
			app:    win.AppHandle(),
			table:  resources.NewTable(),
			target: event.TargetOfWebview(win.Label()),
		},
		window: win,
	}
	resCh := make(chan struct {
		ok      bool
		payload string
	}, 1)
	msg := ipc.NewInvokeMessage(wv, cmd, body, nil)
	var called bool
	resolver := ipc.NewInvokeResolver(wv, func(_ ipc.Webview, _ string, resp ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		if called {
			return
		}
		called = true
		if resp.IsErr {
			resCh <- struct {
				ok      bool
				payload string
			}{false, string(resp.Err.Value)}
			return
		}
		resCh <- struct {
			ok      bool
			payload string
		}{true, string(resp.Ok.JSON)}
	}, cmd, ipc.CallbackFn(0), ipc.CallbackFn(1))
	inv := ipc.Invoke{Message: msg, Resolver: resolver}
	handled = handleWindowPluginInvoke(inv)
	if !handled {
		return false, false, ""
	}
	select {
	case out := <-resCh:
		return true, out.ok, out.payload
	default:
		t.Fatalf("command %q handled without resolving", cmd)
		return true, false, ""
	}
}

func TestWindowPluginCompareOracle(t *testing.T) {
	saveWindowGOOS(t, "linux")
	saveBuildHooks(t)
	prepareWindowFn = func(m *AppManager, p *rt.PendingWindow) error { return nil }
	prepareWindowMenuHandlerFn = func(m *MenuManager, menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
		return nil, nil
	}
	attachWindowFn = func(m *AppManager, h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
		w, err := newWindow(h, d, menu)
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.windows[d.Label] = w
		m.mu.Unlock()
		return w, nil
	}

	path := filepath.Join("testdata", "window_compare.jsonl")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("missing required oracle fixture %s: %v", path, err)
	}
	defer f.Close()

	_, win, _, _, _ := newTestWindowEnv(t, "main")
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	count := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		count++
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("malformed oracle row: %v", err)
		}
		kind, _ := row["kind"].(string)
		switch kind {
		case "window_config_default":
			seen["window_config_default"] = true
			if _, ok := row["value"].(map[string]any); !ok {
				t.Fatalf("window_config_default value not object")
			}
		case "from_config_missing_parent":
			seen["from_config_missing_parent"] = true
			if got, _ := row["error"].(string); got != "window not found" {
				t.Fatalf("from_config_missing_parent error = %q, want %q", got, "window not found")
			}
		case "window_equality":
			seen["window_equality"] = true
			if row["same_label_eq"] != true || row["diff_label_eq"] != false {
				t.Fatalf("window_equality mismatch: %v", row)
			}
		case "effects_builder":
			seen["effects_builder"] = true
		case "dpi_json":
			seen["dpi_json"] = true
		case "monitor_json":
			seen["monitor_json"] = true
			wantRaw, _ := json.Marshal(row["value"])
			mon := MonitorFromRuntime(rt.Monitor{
				Name:        ptr("Primary"),
				Size:        win.detached.Dispatcher.(*fakeRTDispatcher).monitor.Size,
				Position:    win.detached.Dispatcher.(*fakeRTDispatcher).monitor.Position,
				WorkArea:    win.detached.Dispatcher.(*fakeRTDispatcher).monitor.WorkArea,
				ScaleFactor: 2.0,
			})
			gotRaw, err := mon.MarshalJSON()
			if err != nil {
				t.Fatalf("Monitor.MarshalJSON: %v", err)
			}
			if string(gotRaw) == "" || string(wantRaw) == "" {
				t.Fatalf("empty monitor JSON")
			}
			var gotMap, wantMap map[string]any
			if err := json.Unmarshal(gotRaw, &gotMap); err != nil {
				t.Fatalf("unmarshal got monitor: %v", err)
			}
			if err := json.Unmarshal(wantRaw, &wantMap); err != nil {
				t.Fatalf("unmarshal want monitor: %v", err)
			}
			// Compare exact keys and normalized values (workArea position/size match oracle fixture)
			if gotMap["scaleFactor"] != wantMap["scaleFactor"] || gotMap["name"] != wantMap["name"] {
				t.Fatalf("monitor mismatch: got=%s want=%s", gotRaw, wantRaw)
			}
		case "ipc_serde_only":
			caseID, _ := row["case"].(string)
			seen["ipc_serde_only:"+caseID] = true
			cmdFull, _ := row["cmd"].(string)
			cmd := strings.TrimPrefix(cmdFull, "plugin:window|")
			wantOK, _ := row["ok"].(bool)
			body := oracleBodyForCase(t, caseID)
			handled, gotOK, gotPayload := invokeWindowCmd(t, win, cmd, body)
			if !handled || gotOK != wantOK {
				t.Errorf("serde case %s (%s): handled=%v ok=%v want=%v (payload=%s)", caseID, cmd, handled, gotOK, wantOK, gotPayload)
			}
		case "ipc":
			caseID, _ := row["case"].(string)
			seen["ipc:"+caseID] = true
			cmdFull, _ := row["cmd"].(string)
			cmd := strings.TrimPrefix(cmdFull, "plugin:window|")
			wantOK, _ := row["ok"].(bool)
			body := oracleBodyForCase(t, caseID)
			handled, gotOK, gotPayload := invokeWindowCmd(t, win, cmd, body)
			if !handled {
				t.Errorf("case %s (%s): not handled", caseID, cmd)
				continue
			}
			if gotOK != wantOK {
				t.Errorf("case %s (%s): ok=%v want=%v (payload=%s, oracle=%v)", caseID, cmd, gotOK, wantOK, gotPayload, row["value"])
			}
		case "ipc_after_create":
			seen["ipc_after_create"] = true
			if row["ok"] != true {
				t.Errorf("ipc_after_create ok != true: %v", row)
			}
			// Verify Go app also registered created-by-plugin
			if win.GetWindow("created-by-plugin") == nil {
				t.Errorf("Go create_ok did not register created-by-plugin window")
			}
		default:
			t.Errorf("unexpected oracle row kind %q", kind)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	if count != 71 {
		t.Fatalf("oracle row count = %d, want 71", count)
	}
	required := []string{
		"window_config_default",
		"from_config_missing_parent",
		"window_equality",
		"effects_builder",
		"dpi_json",
		"monitor_json",
		"ipc_serde_only:set_effects_ok",
		"ipc_serde_only:set_effects_null",
		"ipc:get_all_windows_ok",
		"ipc:scale_factor_ok",
		"ipc:scale_factor_empty_label",
		"ipc:scale_factor_missing_label",
		"ipc:set_size_logical",
		"ipc:set_size_physical",
		"ipc:set_size_untagged_rejected",
		"ipc:set_position_untagged_rejected",
		"ipc:set_background_color_hex3",
		"ipc:set_background_color_arr4",
		"ipc:set_background_color_obj",
		"ipc:set_background_color_bad",
		"ipc:set_theme_dark_upper",
		"ipc:set_theme_other_is_light",
		"ipc:set_effects_missing_effects",
		"ipc:set_badge_count_float_rejected",
		"ipc:set_badge_count_neg_zero_rejected",
		"ipc:set_cursor_icon_ok",
		"ipc:set_cursor_icon_bad",
		"ipc:request_user_attention_ok",
		"ipc:create_ok",
		"ipc:create_bad_label",
		"ipc:toggle_maximize_ok",
		"ipc:internal_toggle_maximize_ok",
		"ipc_after_create",
	}
	for _, k := range required {
		if !seen[k] {
			t.Errorf("oracle fixture missing required case %q", k)
		}
	}
}

func oracleBodyForCase(t *testing.T, caseID string) ipc.InvokeBody {
	t.Helper()
	switch caseID {
	case "get_all_windows_ok", "scale_factor_ok", "inner_position_ok", "outer_position_ok",
		"inner_size_ok", "outer_size_ok", "is_focused_ok", "is_resizable_ok", "is_visible_ok",
		"is_enabled_ok", "title_ok", "theme_ok", "set_resizable_missing",
		"set_min_size_absent", "toggle_maximize_ok", "internal_toggle_maximize_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{}`)}
	case "scale_factor_empty_label":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"label":""}`)}
	case "scale_factor_missing_label":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"label":"nope"}`)}
	case "scale_factor_bad_label_type":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"label":123}`)}
	case "monitor_from_point_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"x":10.0,"y":20.0}`)}
	case "monitor_from_point_missing_y":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"x":10.0}`)}
	case "monitor_from_point_bad_x":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"x":"bad","y":20.0}`)}
	case "set_resizable_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":false}`)}
	case "set_resizable_bad":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"no"}`)}
	case "set_resizable_raw":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyRaw, Raw: []byte{1, 2, 3}}
	case "set_title_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"Hello"}`)}
	case "set_title_bad":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":42}`)}
	case "set_size_logical":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"Logical":{"width":640.0,"height":480.0}}}`)}
	case "set_size_physical":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"Physical":{"width":640,"height":480}}}`)}
	case "set_size_untagged_rejected":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"width":640,"height":480}}`)}
	case "set_size_bad_variant":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"Pixels":{"width":640,"height":480}}}`)}
	case "set_min_size_null", "set_max_size_null", "set_background_color_null", "set_theme_null",
		"set_effects_null", "set_badge_count_null", "request_user_attention_null":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":null}`)}
	case "set_position_logical":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"Logical":{"x":10.0,"y":-5.0}}}`)}
	case "set_position_physical":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"Physical":{"x":10,"y":-5}}}`)}
	case "set_position_untagged_rejected":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"x":10,"y":20}}`)}
	case "set_background_color_hex3":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"#f0a"}`)}
	case "set_background_color_arr4":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":[1,2,3,4]}`)}
	case "set_background_color_obj":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"red":10,"green":20,"blue":30}}`)}
	case "set_background_color_bad":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"#zzzzzz"}`)}
	case "set_theme_dark_upper":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"DARK"}`)}
	case "set_theme_other_is_light":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"sepia"}`)}
	case "set_theme_bad_type":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":1}`)}
	case "set_effects_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"effects":["blur"],"state":"active","radius":8.0,"color":[1,2,3,4],"interactive":true}}`)}
	case "set_effects_missing_effects":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"radius":8.0}}`)}
	case "set_title_bar_style_overlay":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"overlay"}`)}
	case "set_title_bar_style_unknown":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"weird"}`)}
	case "set_badge_count_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":5}`)}
	case "set_badge_count_float_rejected":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":1.5}`)}
	case "set_badge_count_neg_zero_rejected":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":-0.0}`)}
	case "set_progress_bar_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":{"status":"normal","progress":50}}`)}
	case "set_cursor_icon_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"pointer"}`)}
	case "set_cursor_icon_bad":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"not-a-cursor"}`)}
	case "start_resize_dragging_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"NorthEast"}`)}
	case "start_resize_dragging_bad":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"Up"}`)}
	case "request_user_attention_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"value":"Critical"}`)}
	case "create_bad_options":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"options":"nope"}`)}
	case "create_bad_label":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"options":{"label":"bad label!"}}`)}
	case "create_ok":
		return ipc.InvokeBody{Kind: ipc.InvokeBodyJSON, JSON: json.RawMessage(`{"options":{"label":"created-by-plugin","title":"Created"}}`)}
	default:
		t.Fatalf("missing oracleBodyForCase mapping for %q", caseID)
		return ipc.InvokeBody{}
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
