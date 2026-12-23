// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Valid 1x1 red RGBA PNG (70 bytes).
var testPNG1x1Red = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0,
	0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99, 0x3d, 0x1d, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45,
	0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

type mockRuntimeHandle struct {
	rt.RuntimeHandle
	shown          int
	hidden         int
	dockVisible    *bool
	theme          *tauriutils.Theme
	themeSetCount  int
	fetchedIDs     [][16]byte
	removedUUIDs   [][16]byte
	fetchCallCount int
}

func (m *mockRuntimeHandle) Show() error                    { m.shown++; return nil }
func (m *mockRuntimeHandle) Hide() error                    { m.hidden++; return nil }
func (m *mockRuntimeHandle) SetDockVisibility(v bool) error { m.dockVisible = &v; return nil }
func (m *mockRuntimeHandle) SetTheme(t *tauriutils.Theme)   { m.themeSetCount++; m.theme = t }
func (m *mockRuntimeHandle) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	m.fetchCallCount++
	cb(m.fetchedIDs)
	return nil
}
func (m *mockRuntimeHandle) RemoveDataStore(uuid [16]byte, cb func(error)) error {
	m.removedUUIDs = append(m.removedUUIDs, uuid)
	cb(nil)
	return nil
}

type mockWindowDispatch struct {
	rt.WindowDispatch
	focused   bool
	setFocusN int
}

func (m *mockWindowDispatch) IsFocused() (bool, error) { return m.focused, nil }
func (m *mockWindowDispatch) SetFocus() error          { m.setFocusN++; return nil }

type mockWebviewDispatch struct {
	rt.WebviewDispatch
	devtoolsOpen bool
	pos          dpi.PhysicalPosition
	sz           dpi.PhysicalSize
	lastSize     dpi.Size
	lastPos      dpi.Position
	lastBG       *tauriutils.Color
	lastZoom     float64
	lastAuto     bool
	calls        []string
}

func (m *mockWebviewDispatch) Position() (dpi.PhysicalPosition, error) { return m.pos, nil }
func (m *mockWebviewDispatch) Size() (dpi.PhysicalSize, error)         { return m.sz, nil }
func (m *mockWebviewDispatch) Print() error                            { m.calls = append(m.calls, "print"); return nil }
func (m *mockWebviewDispatch) Close() error                            { m.calls = append(m.calls, "close"); return nil }
func (m *mockWebviewDispatch) SetSize(s dpi.Size) error {
	m.lastSize = s
	m.calls = append(m.calls, "set_size")
	return nil
}
func (m *mockWebviewDispatch) SetPosition(p dpi.Position) error {
	m.lastPos = p
	m.calls = append(m.calls, "set_position")
	return nil
}
func (m *mockWebviewDispatch) SetFocus() error { m.calls = append(m.calls, "set_focus"); return nil }
func (m *mockWebviewDispatch) SetAutoResize(v bool) error {
	m.lastAuto = v
	m.calls = append(m.calls, "set_auto_resize")
	return nil
}
func (m *mockWebviewDispatch) Hide() error { m.calls = append(m.calls, "hide"); return nil }
func (m *mockWebviewDispatch) Show() error { m.calls = append(m.calls, "show"); return nil }
func (m *mockWebviewDispatch) SetZoom(v float64) error {
	m.lastZoom = v
	m.calls = append(m.calls, "set_zoom")
	return nil
}
func (m *mockWebviewDispatch) SetBackgroundColor(c *tauriutils.Color) error {
	m.lastBG = c
	m.calls = append(m.calls, "set_background_color")
	return nil
}
func (m *mockWebviewDispatch) ClearAllBrowsingData() error {
	m.calls = append(m.calls, "clear_all_browsing_data")
	return nil
}
func (m *mockWebviewDispatch) IsDevtoolsOpen() (bool, error) { return m.devtoolsOpen, nil }
func (m *mockWebviewDispatch) OpenDevtools() {
	m.devtoolsOpen = true
	m.calls = append(m.calls, "open_devtools")
}
func (m *mockWebviewDispatch) CloseDevtools() {
	m.devtoolsOpen = false
	m.calls = append(m.calls, "close_devtools")
}

type testHarness struct {
	app     *AppHandle
	window  *Window
	webview *Webview
	rtH     *mockRuntimeHandle
	winDisp *mockWindowDispatch
	wvDisp  *mockWebviewDispatch
}

func newTestHarness(goos string) *testHarness {
	rtH := &mockRuntimeHandle{}
	winDisp := &mockWindowDispatch{}
	wvDisp := &mockWebviewDispatch{}
	ctx := &Context{
		Config: tauriutils.Config{
			Identifier: "com.example.commands",
		},
		PackageInfo: tauriutils.PackageInfo{
			Name:    "cmdtest",
			Version: "1.2.3",
		},
	}
	mgr := &AppManager{
		context:   ctx,
		state:     NewStateManager(),
		listeners: event.NewListeners(),
		windows:   make(map[string]*Window),
		webviews:  make(map[string]*Webview),
		channels:  ipc.NewChannelDataIpcQueue(),
	}
	app := &AppHandle{
		core:   mgr,
		handle: rtH,
	}
	app.managerRef = managerRef{app: app, table: resources.NewTable()}

	win := &Window{
		detached: rt.DetachedWindow{Label: "main", Dispatcher: winDisp},
	}
	win.managerRef = managerRef{app: app, table: resources.NewTable()}

	wv := &Webview{
		detached: rt.DetachedWebview{Label: "main", Dispatcher: wvDisp},
		window:   win,
	}
	wv.managerRef = managerRef{app: app, table: resources.NewTable()}

	mgr.windows["main"] = win
	mgr.webviews["main"] = wv

	r := path.NewPathResolver(ctx.Config.Identifier, ctx.PackageInfo.Name)
	r.Env.GOOS = goos
	Manage(app, r)

	return &testHarness{app: app, window: win, webview: wv, rtH: rtH, winDisp: winDisp, wvDisp: wvDisp}
}

func dispatchPlugin(t *testing.T, p *Plugin, wv ipc.Webview, fullCmd string, bodyJSON []byte) (handled bool, resp ipc.InvokeResponse, got bool) {
	t.Helper()
	cmd := fullCmd
	if rest, ok := strings.CutPrefix(fullCmd, "plugin:"+p.Name+"|"); ok {
		cmd = rest
	}
	msg := ipc.NewInvokeMessage(wv, cmd, ipc.NewInvokeBodyJSON(bodyJSON), nil)
	res := ipc.NewInvokeResolver(wv, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		resp = r
		got = true
	}, cmd, ipc.CallbackFn(0), ipc.CallbackFn(1))
	handled = p.ExtendAPI(ipc.Invoke{Message: msg, Resolver: res})
	return handled, resp, got
}

func loadAllPlugins(t *testing.T, goos string, devtools bool) map[string]*Plugin {
	t.Helper()
	ap, err := appPluginForOS(goos)
	if err != nil {
		t.Fatal(err)
	}
	ip, err := imagePlugin()
	if err != nil {
		t.Fatal(err)
	}
	pp, err := pathPluginForOS(goos)
	if err != nil {
		t.Fatal(err)
	}
	rp, err := resourcesPlugin()
	if err != nil {
		t.Fatal(err)
	}
	wp, err := webviewPluginForOS(goos, devtools)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*Plugin{
		"app":       ap,
		"image":     ip,
		"path":      pp,
		"resources": rp,
		"webview":   wp,
	}
}

type commandsRecording struct {
	TauriVersion string `json:"tauri_version"`
	OS           string `json:"os"`
	Identifier   string `json:"identifier"`
	AppName      string `json:"app_name"`
	AppVersion   string `json:"app_version"`
	Cases        []struct {
		Name         string          `json:"name"`
		Cmd          string          `json:"cmd"`
		BodyKind     string          `json:"body_kind"`
		Body         json.RawMessage `json:"body"`
		OK           bool            `json:"ok"`
		ResponseKind string          `json:"response_kind"`
		Value        json.RawMessage `json:"value"`
	} `json:"cases"`
	Dynamic struct {
		ImageNewRID             uint32          `json:"image_new_rid"`
		ImageFromBytesRID       uint32          `json:"image_from_bytes_rid"`
		ImageFromPathRID        uint32          `json:"image_from_path_rid"`
		ImageRGBARaw            []byte          `json:"image_rgba_raw"`
		ImageSizeOK             json.RawMessage `json:"image_size_ok"`
		ImageBadRIDErr          string          `json:"image_bad_rid_err"`
		ResourcesCloseOK        json.RawMessage `json:"resources_close_ok"`
		ResourcesCloseSecondErr string          `json:"resources_close_second_err"`
		PathResolveCwd          string          `json:"path_resolve_cwd"`
		PathResolveDirTemp      string          `json:"path_resolve_dir_temp"`
		PathResolveDirAppConfig string          `json:"path_resolve_dir_app_config"`
		PathResolveDirResUp     string          `json:"path_resolve_dir_resource_up"`
		PathResolveDirTempEmpty string          `json:"path_resolve_dir_temp_empty"`
	} `json:"dynamic"`
}

func TestCommandsRecordings(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "commands_recordings.json"))
	if err != nil {
		t.Fatalf("read commands_recordings.json: %v", err)
	}
	var rec commandsRecording
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("parse commands_recordings.json: %v", err)
	}
	if rec.TauriVersion != "2.12.7" {
		t.Fatalf("recording tauri_version = %q, want 2.12.7", rec.TauriVersion)
	}

	recGOOS := rec.OS
	if recGOOS == "macos" {
		recGOOS = "darwin"
	}
	h := newTestHarness(recGOOS)
	plugins := loadAllPlugins(t, recGOOS, true)

	for _, tc := range rec.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Cmd == "plugin:path|resolve" && tc.OK && runtime.GOOS != recGOOS {
				t.Skip("recorded on " + rec.OS + "; path|resolve uses host os.Getwd and runtime.GOOS")
			}
			rest, ok := strings.CutPrefix(tc.Cmd, "plugin:")
			if !ok {
				t.Fatalf("bad cmd %q", tc.Cmd)
			}
			pluginName, _, _ := strings.Cut(rest, "|")
			p := plugins[pluginName]
			if p == nil {
				t.Fatalf("missing plugin %q", pluginName)
			}
			handled, resp, gotResp := dispatchPlugin(t, p, h.webview, tc.Cmd, tc.Body)
			if !handled || !gotResp {
				t.Fatalf("cmd %s: handled=%v gotResp=%v", tc.Cmd, handled, gotResp)
			}
			if resp.IsErr == tc.OK {
				t.Fatalf("cmd %s body=%s: isErr=%v ok=%v, want ok=%v (err=%s json=%s)",
					tc.Cmd, tc.Body, resp.IsErr, !resp.IsErr, tc.OK, resp.Err.Error(), resp.Ok.JSON)
			}
			if tc.OK {
				if tc.ResponseKind == "json" {
					var gotV, wantV any
					if err := json.Unmarshal([]byte(resp.Ok.JSON), &gotV); err != nil {
						t.Fatalf("unmarshal got %q: %v", resp.Ok.JSON, err)
					}
					if err := json.Unmarshal(tc.Value, &wantV); err != nil {
						t.Fatalf("unmarshal want %s: %v", tc.Value, err)
					}
					if !reflect.DeepEqual(gotV, wantV) {
						t.Fatalf("cmd %s ok json mismatch:\ngot:  %s\nwant: %s", tc.Cmd, resp.Ok.JSON, tc.Value)
					}
				}
				return
			}
			var wantErr string
			if err := json.Unmarshal(tc.Value, &wantErr); err != nil {
				t.Fatalf("unmarshal want err %s: %v", tc.Value, err)
			}
			gotErr := resp.Err.Error()
			if gotErr != wantErr {
				t.Fatalf("cmd %s err mismatch:\ngot:  %q\nwant: %q", tc.Cmd, gotErr, wantErr)
			}
		})
	}
}

func TestCommandsDynamicFlows(t *testing.T) {
	h := newTestHarness(runtime.GOOS)
	plugins := loadAllPlugins(t, runtime.GOOS, true)

	// image|new -> image|rgba (raw) -> image|size -> resources|close -> second close error.
	handled, resp, _ := dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|new", []byte(`{"rgba":[255,0,0,255],"width":1,"height":1}`))
	if !handled || resp.IsErr {
		t.Fatalf("image|new failed: handled=%v err=%v", handled, resp.Err.Error())
	}
	var rid uint32
	if err := json.Unmarshal([]byte(resp.Ok.JSON), &rid); err != nil {
		t.Fatalf("unmarshal rid: %v", err)
	}

	handled, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|rgba", mustJSON(map[string]any{"rid": rid}))
	if !handled || resp.IsErr || resp.Ok.Kind != ipc.InvokeResponseBodyRaw {
		t.Fatalf("image|rgba failed: handled=%v isErr=%v kind=%v", handled, resp.IsErr, resp.Ok.Kind)
	}
	if !bytes.Equal(resp.Ok.Raw, []byte{255, 0, 0, 255}) {
		t.Fatalf("image|rgba bytes = %v, want [255 0 0 255]", resp.Ok.Raw)
	}

	handled, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|size", mustJSON(map[string]any{"rid": rid}))
	if !handled || resp.IsErr || resp.Ok.JSON != `{"width":1,"height":1}` {
		t.Fatalf("image|size = (handled=%v err=%s json=%s)", handled, resp.Err.Error(), resp.Ok.JSON)
	}

	ints := make([]int, len(testPNG1x1Red))
	for i, b := range testPNG1x1Red {
		ints[i] = int(b)
	}
	handled, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|from_bytes", mustJSON(map[string]any{"bytes": ints}))
	if !handled || resp.IsErr {
		t.Fatalf("image|from_bytes failed: handled=%v err=%s", handled, resp.Err.Error())
	}

	tmpPNG := filepath.Join(t.TempDir(), "test.png")
	if err := os.WriteFile(tmpPNG, testPNG1x1Red, 0o600); err != nil {
		t.Fatal(err)
	}
	handled, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|from_path", mustJSON(map[string]any{"path": tmpPNG}))
	if !handled || resp.IsErr {
		t.Fatalf("image|from_path failed: handled=%v err=%s", handled, resp.Err.Error())
	}

	// resources|close searches webview, then window, then app.
	handled, resp, _ = dispatchPlugin(t, plugins["resources"], h.webview, "plugin:resources|close", mustJSON(map[string]any{"rid": rid}))
	if !handled || resp.IsErr || resp.Ok.JSON != "null" {
		t.Fatalf("resources|close first failed: %s %s", resp.Err.Error(), resp.Ok.JSON)
	}
	handled, resp, _ = dispatchPlugin(t, plugins["resources"], h.webview, "plugin:resources|close", mustJSON(map[string]any{"rid": rid}))
	if !handled || !resp.IsErr || !strings.Contains(resp.Err.Error(), "is invalid.") {
		t.Fatalf("resources|close second = (handled=%v isErr=%v err=%q)", handled, resp.IsErr, resp.Err.Error())
	}

	// Verify window and app resource tables are also reachable by resources|close.
	img := image.NewOwned([]byte{0, 0, 0, 255}, 1, 1)
	winRID := h.window.ResourcesTable().Add(&img)
	handled, resp, _ = dispatchPlugin(t, plugins["resources"], h.webview, "plugin:resources|close", mustJSON(map[string]any{"rid": winRID}))
	if !handled || resp.IsErr {
		t.Fatalf("resources|close window rid failed: %s", resp.Err.Error())
	}
	img2 := image.NewOwned([]byte{0, 0, 0, 255}, 1, 1)
	appRID := h.app.ResourcesTable().Add(&img2)
	handled, resp, _ = dispatchPlugin(t, plugins["resources"], h.webview, "plugin:resources|close", mustJSON(map[string]any{"rid": appRID}))
	if !handled || resp.IsErr {
		t.Fatalf("resources|close app rid failed: %s", resp.Err.Error())
	}

	// path|resolve_directory with missing resolver returns StateFromCommandError.
	hNoState := newTestHarness(runtime.GOOS)
	hNoState.app.core.state = NewStateManager()
	handled, resp, _ = dispatchPlugin(t, plugins["path"], hNoState.webview, "plugin:path|resolve_directory", []byte(`{"directory":12}`))
	if !handled || !resp.IsErr || !strings.Contains(resp.Err.Error(), "state not managed for field `resolver` on command `resolve_directory`") {
		t.Fatalf("resolve_directory without state = (handled=%v isErr=%v err=%q)", handled, resp.IsErr, resp.Err.Error())
	}
}

func TestPluginInitScripts(t *testing.T) {
	plugins := loadAllPlugins(t, "darwin", true)
	for _, name := range []string{"app", "image", "resources"} {
		if plugins[name].InitializationScript != nil {
			t.Errorf("plugin %s should have nil InitializationScript", name)
		}
	}
	// path init script ends with newline and uses MainFrameOnly.
	pathMac := plugins["path"].InitializationScript
	if pathMac == nil || !pathMac.ForMainFrameOnly {
		t.Fatal("path InitializationScript must be non-nil and ForMainFrameOnly")
	}
	if !strings.HasSuffix(pathMac.Script, "})\n") || !strings.Contains(pathMac.Script, `sep: "/"`) || !strings.Contains(pathMac.Script, `delimiter: ":"`) {
		t.Fatalf("unexpected darwin path init script: %q", pathMac.Script)
	}
	pathWin, err := pathPluginForOS("windows")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(pathWin.InitializationScript.Script, "})\n") || !strings.Contains(pathWin.InitializationScript.Script, `sep: "\\"`) || !strings.Contains(pathWin.InitializationScript.Script, `delimiter: ";"`) {
		t.Fatalf("unexpected windows path init script: %q", pathWin.InitializationScript.Script)
	}

	// webview init script: print.js only on darwin/ios; toggle-devtools.js only when devtools=true.
	wvMacDev, _ := webviewPluginForOS("darwin", true)
	if wvMacDev.InitializationScript == nil || !wvMacDev.InitializationScript.ForMainFrameOnly {
		t.Fatal("darwin webview script must be non-nil and ForMainFrameOnly")
	}
	if !strings.Contains(wvMacDev.InitializationScript.Script, "plugin:webview|print") ||
		!strings.Contains(wvMacDev.InitializationScript.Script, `const osName = "macos"`) {
		t.Fatalf("unexpected darwin devtools script: %q", wvMacDev.InitializationScript.Script)
	}
	wvLinuxNoDev, _ := webviewPluginForOS("linux", false)
	if wvLinuxNoDev.InitializationScript != nil {
		t.Fatalf("linux non-devtools webview should have nil script, got %q", wvLinuxNoDev.InitializationScript.Script)
	}
	wvLinuxDev, _ := webviewPluginForOS("linux", true)
	if strings.Contains(wvLinuxDev.InitializationScript.Script, "plugin:webview|print") ||
		!strings.Contains(wvLinuxDev.InitializationScript.Script, `const osName = "linux"`) {
		t.Fatalf("unexpected linux devtools script: %q", wvLinuxDev.InitializationScript.Script)
	}
}

func TestPluginPlatformGatesAndUnknownCommands(t *testing.T) {
	// macOS app commands call runtime handle and restore focus on set_dock_visibility.
	hm := newTestHarness("darwin")
	hm.winDisp.focused = true
	pm := loadAllPlugins(t, "darwin", true)

	_, resp, _ := dispatchPlugin(t, pm["app"], hm.webview, "plugin:app|app_show", []byte(`{}`))
	if resp.IsErr || hm.rtH.shown != 1 {
		t.Fatalf("darwin app_show: err=%s shown=%d", resp.Err.Error(), hm.rtH.shown)
	}
	_, resp, _ = dispatchPlugin(t, pm["app"], hm.webview, "plugin:app|app_hide", []byte(`{}`))
	if resp.IsErr || hm.rtH.hidden != 1 {
		t.Fatalf("darwin app_hide: err=%s hidden=%d", resp.Err.Error(), hm.rtH.hidden)
	}
	_, resp, _ = dispatchPlugin(t, pm["app"], hm.webview, "plugin:app|set_dock_visibility", []byte(`{"visible":false}`))
	if resp.IsErr || hm.rtH.dockVisible == nil || *hm.rtH.dockVisible || hm.winDisp.setFocusN != 1 {
		t.Fatalf("darwin set_dock_visibility: err=%s focusN=%d", resp.Err.Error(), hm.winDisp.setFocusN)
	}
	_, resp, _ = dispatchPlugin(t, pm["app"], hm.webview, "plugin:app|set_app_theme", []byte(`{"theme":"DARK"}`))
	if resp.IsErr || hm.rtH.theme == nil || *hm.rtH.theme != tauriutils.ThemeDark {
		t.Fatalf("set_app_theme DARK: err=%s theme=%v", resp.Err.Error(), hm.rtH.theme)
	}
	_, resp, _ = dispatchPlugin(t, pm["app"], hm.webview, "plugin:app|set_app_theme", []byte(`{"theme":"sepia"}`))
	if resp.IsErr || hm.rtH.theme == nil || *hm.rtH.theme != tauriutils.ThemeLight {
		t.Fatalf("set_app_theme sepia: err=%s theme=%v", resp.Err.Error(), hm.rtH.theme)
	}
	_, resp, _ = dispatchPlugin(t, pm["app"], hm.webview, "plugin:app|set_app_theme", []byte(`{"theme":null}`))
	if resp.IsErr || hm.rtH.theme != nil || hm.rtH.themeSetCount != 3 {
		t.Fatalf("set_app_theme null: err=%s theme=%v count=%d", resp.Err.Error(), hm.rtH.theme, hm.rtH.themeSetCount)
	}

	// Linux/Windows app commands are no-ops for macOS/Apple-gated hooks.
	hl := newTestHarness("linux")
	pl := loadAllPlugins(t, "linux", true)
	_, resp, _ = dispatchPlugin(t, pl["app"], hl.webview, "plugin:app|app_show", []byte(`{}`))
	if resp.IsErr || hl.rtH.shown != 0 {
		t.Fatalf("linux app_show should be no-op: err=%s shown=%d", resp.Err.Error(), hl.rtH.shown)
	}
	_, resp, _ = dispatchPlugin(t, pl["app"], hl.webview, "plugin:app|fetch_data_store_identifiers", []byte(`{}`))
	if resp.IsErr || resp.Ok.JSON != "[]" || hl.rtH.fetchCallCount != 0 {
		t.Fatalf("linux fetch_data_store_identifiers = (err=%s json=%s count=%d)", resp.Err.Error(), resp.Ok.JSON, hl.rtH.fetchCallCount)
	}

	// Mobile omits desktop webview commands and devtools gate omits internal_toggle_devtools.
	pmob := loadAllPlugins(t, "android", false)
	handled, _, got := dispatchPlugin(t, pmob["webview"], hl.webview, "plugin:webview|webview_size", []byte(`{}`))
	if handled || got {
		t.Fatalf("android webview_size should be unhandled: handled=%v got=%v", handled, got)
	}
	handled, _, got = dispatchPlugin(t, pl["webview"], hl.webview, "plugin:webview|internal_toggle_devtools", []byte(`{}`))
	if !handled || !got {
		t.Fatalf("linux devtools=true should handle internal_toggle_devtools")
	}
	pNoDev := loadAllPlugins(t, "linux", false)
	handled, _, got = dispatchPlugin(t, pNoDev["webview"], hl.webview, "plugin:webview|internal_toggle_devtools", []byte(`{}`))
	if handled || got {
		t.Fatalf("devtools=false should not handle internal_toggle_devtools")
	}

	// Unknown commands return false without consuming resolver.
	for name, p := range pl {
		handled, _, got := dispatchPlugin(t, p, hl.webview, "plugin:"+name+"|no_such_command", []byte(`{}`))
		if handled || got {
			t.Errorf("plugin %s unknown command: handled=%v got=%v", name, handled, got)
		}
	}
}

func TestPermissionTableParity(t *testing.T) {
	// Mirrors tauri 2.12.7 build.rs PLUGINS table (core:app also declares
	// register_listener and remove_listener which are NOT registered in src/app/plugin.rs).
	expected := map[string][]string{
		"app": {
			"app_hide", "app_show", "bundle_type", "default_window_icon",
			"exit", "fetch_data_store_identifiers", "identifier", "name",
			"remove_data_store", "set_app_theme", "set_dock_visibility",
			"supports_multiple_windows", "tauri_version", "version",
		},
		"image": {
			"from_bytes", "from_path", "new", "rgba", "size",
		},
		"path": {
			"basename", "dirname", "extname", "is_absolute",
			"join", "normalize", "resolve", "resolve_directory",
		},
		"resources": {
			"close",
		},
		"webview": {
			"clear_all_browsing_data", "create_webview", "create_webview_window",
			"get_all_webviews", "internal_toggle_devtools", "print", "reparent",
			"set_webview_auto_resize", "set_webview_background_color",
			"set_webview_focus", "set_webview_position", "set_webview_size",
			"set_webview_zoom", "webview_close", "webview_hide",
			"webview_position", "webview_show", "webview_size",
		},
	}

	h := newTestHarness("darwin")
	plugins := loadAllPlugins(t, "darwin", true)
	for pluginName, cmds := range expected {
		sort.Strings(cmds)
		for _, cmd := range cmds {
			// Pass {} so commands either succeed or reject with invalid args / runtime error;
			// either way handled must be true.
			handled, _, got := dispatchPlugin(t, plugins[pluginName], h.webview, "plugin:"+pluginName+"|"+cmd, []byte(`{}`))
			if !handled || !got {
				t.Errorf("plugin %s did not handle permitted command %q (handled=%v got=%v)", pluginName, cmd, handled, got)
			}
		}
	}
	// Documented gap: register_listener / remove_listener exist in core:app permissions
	// (build.rs:169-170) for mobile plugin listeners, not in src/app/plugin.rs.
	for _, extra := range []string{"register_listener", "remove_listener"} {
		handled, _, got := dispatchPlugin(t, plugins["app"], h.webview, "plugin:app|"+extra, []byte(`{}`))
		if handled || got {
			t.Errorf("core:app %q should not be registered by app_plugin.go", extra)
		}
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
