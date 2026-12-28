// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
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

const (
	goldenPathInitUnix = "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n" +
		"// SPDX-License-Identifier: Apache-2.0\n" +
		"// SPDX-License-Identifier: MIT\n\n" +
		"Object.defineProperty(window.__TAURI_INTERNALS__.plugins, 'path', {\n" +
		"  value: {\n" +
		"    sep: \"/\",\n" +
		"    delimiter: \":\"\n" +
		"  }\n" +
		"})\n"
	goldenPathInitWindows = "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n" +
		"// SPDX-License-Identifier: Apache-2.0\n" +
		"// SPDX-License-Identifier: MIT\n\n" +
		"Object.defineProperty(window.__TAURI_INTERNALS__.plugins, 'path', {\n" +
		"  value: {\n" +
		"    sep: \"\\\\\",\n" +
		"    delimiter: \";\"\n" +
		"  }\n" +
		"})\n"
	goldenPrintJS = "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n" +
		"// SPDX-License-Identifier: Apache-2.0\n" +
		"// SPDX-License-Identifier: MIT\n\n" +
		"window.print = function () {\n" +
		"  return window.__TAURI_INTERNALS__.invoke('plugin:webview|print')\n" +
		"}\n"
)

func goldenToggleDevtoolsJS(osName string) string {
	return "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n" +
		"// SPDX-License-Identifier: Apache-2.0\n" +
		"// SPDX-License-Identifier: MIT\n\n" +
		";(function () {\n" +
		"  function toggleDevtoolsHotkey() {\n" +
		"    const osName = \"" + osName + "\"\n\n" +
		"    const isHotkey =\n" +
		"      osName === 'macos'\n" +
		"        ? (event) => event.metaKey && event.altKey && event.code === 'KeyI'\n" +
		"        : (event) => event.ctrlKey && event.shiftKey && event.code === 'KeyI'\n\n" +
		"    document.addEventListener('keydown', (event) => {\n" +
		"      if (isHotkey(event)) {\n" +
		"        window.__TAURI_INTERNALS__.invoke(\n" +
		"          'plugin:webview|internal_toggle_devtools'\n" +
		"        )\n" +
		"      }\n" +
		"    })\n" +
		"  }\n\n" +
		"  if (\n" +
		"    document.readyState === 'complete'\n" +
		"    || document.readyState === 'interactive'\n" +
		"  ) {\n" +
		"    toggleDevtoolsHotkey()\n" +
		"  } else {\n" +
		"    window.addEventListener('DOMContentLoaded', toggleDevtoolsHotkey, true)\n" +
		"  }\n" +
		"})()\n"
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

func (m *mockRuntimeHandle) RunOnMainThread(f func()) error { f(); return nil }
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
func (m *mockRuntimeHandle) FetchProfileIdentifiers(_ []string, cb func([][16]byte)) error {
	return m.FetchDataStoreIdentifiers(cb)
}
func (m *mockRuntimeHandle) RemoveProfile(_ []string, id [16]byte, cb func(error)) error {
	return m.RemoveDataStore(id, cb)
}

// lateRuntimeHandle models WebKit/main-thread behavior: RunOnMainThread and
// data-store callbacks only run when the caller drains queue after handling
// the incoming IPC message.
type lateRuntimeHandle struct {
	mockRuntimeHandle
	queue   []func()
	queued  chan struct{}
	answers []func()
}

func newLateRuntimeHandle() *lateRuntimeHandle {
	return &lateRuntimeHandle{queued: make(chan struct{}, 16)}
}

func (m *lateRuntimeHandle) RunOnMainThread(f func()) error {
	m.queue = append(m.queue, f)
	m.queued <- struct{}{}
	return nil
}

func (m *lateRuntimeHandle) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	m.fetchCallCount++
	m.answers = append(m.answers, func() { cb(m.fetchedIDs) })
	return nil
}

func (m *lateRuntimeHandle) RemoveDataStore(uuid [16]byte, cb func(error)) error {
	m.removedUUIDs = append(m.removedUUIDs, uuid)
	m.answers = append(m.answers, func() { cb(nil) })
	return nil
}
func (m *lateRuntimeHandle) FetchProfileIdentifiers(_ []string, cb func([][16]byte)) error {
	return m.FetchDataStoreIdentifiers(cb)
}
func (m *lateRuntimeHandle) RemoveProfile(_ []string, id [16]byte, cb func(error)) error {
	return m.RemoveDataStore(id, cb)
}

// onMainHandle is the runtime for a caller on the main thread, where RunOnMainThread runs f at once.
type onMainHandle struct{ lateRuntimeHandle }

func (*onMainHandle) RunOnMainThread(f func()) error { f(); return nil }

// TestDataStoreCommandsNeverHoldTheMainThread: WebKit answers when the loop turns, so not even AtOnce may wait for it.
func TestDataStoreCommandsNeverHoldTheMainThread(t *testing.T) {
	for cmd, body := range map[string]string{"fetch_data_store_identifiers": `{}`, "remove_data_store": `{"uuid":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]}`} {
		h := newTestHarness("darwin")
		h.app.handle = &onMainHandle{}
		p, err := appPluginForOS("darwin")
		if err != nil {
			t.Fatal(err)
		}
		none := func(ipc.Webview, string, ipc.InvokeResponse, ipc.CallbackFn, ipc.CallbackFn) {}
		back := make(chan bool, 1)
		go func() { // the main thread
			p.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(h.webview, cmd, ipc.NewInvokeBodyJSON([]byte(body)), nil), Resolver: ipc.NewInvokeResolver(h.webview, none, cmd, 0, 1).AtOnce()})
			back <- true
		}()
		select {
		case <-back:
		case <-time.After(5 * time.Second):
			t.Errorf("%s holds the main thread", cmd)
		}
	}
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
	devtoolsErr  error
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
func (m *mockWebviewDispatch) IsDevtoolsOpen() (bool, error) { return m.devtoolsOpen, m.devtoolsErr }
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

func (h *testHarness) addWebview(winLabel, wvLabel string, pos dpi.PhysicalPosition, sz dpi.PhysicalSize) (*Webview, *mockWebviewDispatch) {
	win := h.app.core.windows[winLabel]
	if win == nil {
		win = &Window{detached: rt.DetachedWindow{Label: winLabel, Dispatcher: &mockWindowDispatch{}}}
		win.managerRef = managerRef{app: h.app, table: resources.NewTable()}
		h.app.core.windows[winLabel] = win
	}
	disp := &mockWebviewDispatch{pos: pos, sz: sz}
	wv := &Webview{
		detached: rt.DetachedWebview{Label: wvLabel, Dispatcher: disp},
		window:   win,
	}
	wv.managerRef = managerRef{app: h.app, table: resources.NewTable()}
	h.app.core.webviews[wvLabel] = wv
	return wv, disp
}

func dispatchPlugin(t *testing.T, p *Plugin, wv ipc.Webview, fullCmd string, bodyJSON []byte) (handled bool, resp ipc.InvokeResponse, got bool) {
	t.Helper()
	cmd := fullCmd
	if rest, ok := strings.CutPrefix(fullCmd, "plugin:"+p.Name+"|"); ok {
		cmd = rest
	}
	done := make(chan struct{}, 1)
	msg := ipc.NewInvokeMessage(wv, cmd, ipc.NewInvokeBodyJSON(bodyJSON), nil)
	res := ipc.NewInvokeResolver(wv, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		resp = r
		got = true
		done <- struct{}{}
	}, cmd, ipc.CallbackFn(0), ipc.CallbackFn(1))
	handled = p.ExtendAPI(ipc.Invoke{Message: msg, Resolver: res})
	if handled {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for async response to %s", fullCmd)
		}
	}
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
}

func TestCommandsRecordings(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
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
			// webview_close_ok closes the caller webview; run on a fresh harness
			// so subsequent cases in the shared loop keep their webview.
			targetWV := h.webview
			if tc.Name == "webview_close_ok" {
				targetWV = newTestHarness(recGOOS).webview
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
			handled, resp, gotResp := dispatchPlugin(t, p, targetWV, tc.Cmd, tc.Body)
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

func TestAsyncDataStoreCommandsDoNotBlockMainThread(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
	wantUUID := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	for _, tc := range []struct {
		name string
		cmd  string
		body string
	}{
		{"fetch", "fetch_data_store_identifiers", `{}`},
		{"fetch profile", "fetch_profile_identifiers", `{}`},
		{"remove profile", "remove_profile", `{"profileIdentifier":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]}`},
		{"remove", "remove_data_store", `{"uuid":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness("darwin")
			late := newLateRuntimeHandle()
			late.fetchedIDs = [][16]byte{wantUUID}
			h.app.handle = late
			p, err := appPluginForOS("darwin")
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan ipc.InvokeResponse, 1)
			msg := ipc.NewInvokeMessage(h.webview, tc.cmd, ipc.NewInvokeBodyJSON([]byte(tc.body)), nil)
			res := ipc.NewInvokeResolver(h.webview, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
				done <- r
			}, tc.cmd, ipc.CallbackFn(0), ipc.CallbackFn(1))

			// Simulate the main thread: ExtendAPI must return immediately without waiting on the answer.
			if !p.ExtendAPI(ipc.Invoke{Message: msg, Resolver: res}) {
				t.Fatalf("%s was not handled", tc.cmd)
			}
			select {
			case <-late.queued:
			case <-time.After(time.Second):
				t.Fatalf("%s did not dispatch onto main thread", tc.cmd)
			}
			for _, f := range late.queue {
				f()
			}
			for _, ans := range late.answers {
				ans()
			}
			select {
			case resp := <-done:
				if resp.IsErr {
					t.Fatalf("%s failed: %s", tc.cmd, resp.Err.Error())
				}
				if strings.HasPrefix(tc.name, "fetch") && !strings.Contains(resp.Ok.JSON, "1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16") {
					t.Fatalf("fetch ids = %s, want %v", resp.Ok.JSON, wantUUID)
				}
				if strings.HasPrefix(tc.name, "remove") && (len(late.removedUUIDs) != 1 || late.removedUUIDs[0] != wantUUID) {
					t.Fatalf("removedUUIDs = %v, want [%v]", late.removedUUIDs, wantUUID)
				}
			case <-time.After(time.Second):
				t.Fatalf("%s hung waiting for main-thread answer", tc.cmd)
			}
		})
	}
}

func TestWebviewSecondTargetAndMutations(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
	h := newTestHarness("darwin")
	_, secDisp := h.addWebview("win2", "secondary", dpi.PhysicalPosition{X: 17, Y: 42}, dpi.PhysicalSize{Width: 640, Height: 480})
	// Window without a webview of the same label tests window label collision separately.
	winOnly := &Window{detached: rt.DetachedWindow{Label: "winonly", Dispatcher: &mockWindowDispatch{}}}
	winOnly.managerRef = managerRef{app: h.app, table: resources.NewTable()}
	h.app.core.windows["winonly"] = winOnly

	plugins := loadAllPlugins(t, "darwin", true)
	wp := plugins["webview"]

	// Second webview position and size (kills label ignored, x/y swap, width/height swap).
	_, resp, _ := dispatchPlugin(t, wp, h.webview, "plugin:webview|webview_position", []byte(`{"label":"secondary"}`))
	if resp.IsErr || resp.Ok.JSON != `{"x":17,"y":42}` {
		t.Fatalf("secondary position = (err=%s json=%s), want {\"x\":17,\"y\":42}", resp.Err.Error(), resp.Ok.JSON)
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|webview_size", []byte(`{"label":"secondary"}`))
	if resp.IsErr || resp.Ok.JSON != `{"width":640,"height":480}` {
		t.Fatalf("secondary size = (err=%s json=%s), want width=640 height=480", resp.Err.Error(), resp.Ok.JSON)
	}
	var szMap map[string]uint32
	if err := json.Unmarshal([]byte(resp.Ok.JSON), &szMap); err != nil || szMap["width"] != 640 || szMap["height"] != 480 {
		t.Fatalf("secondary size decoded = %v err=%v", szMap, err)
	}

	// Physical size decoding (kills Physical width/height swap) and target routing.
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_size", []byte(`{"label":"secondary","value":{"Physical":{"width":321,"height":654}}}`))
	if resp.IsErr {
		t.Fatalf("set_webview_size err: %s", resp.Err.Error())
	}
	if got, ok := secDisp.lastSize.(dpi.PhysicalSize); !ok || got.Width != 321 || got.Height != 654 {
		t.Fatalf("secondary lastSize = %#v, want PhysicalSize{Width:321,Height:654}", secDisp.lastSize)
	}
	if h.wvDisp.lastSize != nil {
		t.Fatalf("caller webview unexpectedly modified: %#v", h.wvDisp.lastSize)
	}

	// Physical position and positional array decoding.
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_position", []byte(`{"label":"secondary","value":{"Physical":{"x":-11,"y":29}}}`))
	if resp.IsErr {
		t.Fatalf("set_webview_position err: %s", resp.Err.Error())
	}
	if got, ok := secDisp.lastPos.(dpi.PhysicalPosition); !ok || got.X != -11 || got.Y != 29 {
		t.Fatalf("secondary lastPos = %#v, want PhysicalPosition{X:-11,Y:29}", secDisp.lastPos)
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_size", []byte(`{"label":"secondary","value":{"Physical":[111,222]}}`))
	if resp.IsErr {
		t.Fatalf("set_webview_size positional err: %s", resp.Err.Error())
	}
	if got, ok := secDisp.lastSize.(dpi.PhysicalSize); !ok || got.Width != 111 || got.Height != 222 {
		t.Fatalf("secondary positional size = %#v", secDisp.lastSize)
	}

	// Logical size decoding (kills Logical width/height swap).
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_size", []byte(`{"label":"secondary","value":{"Logical":{"width":321.5,"height":654.25}}}`))
	if resp.IsErr {
		t.Fatalf("set_webview_size logical err: %s", resp.Err.Error())
	}
	if got, ok := secDisp.lastSize.(dpi.LogicalSize); !ok || got.Width != 321.5 || got.Height != 654.25 {
		t.Fatalf("secondary logical lastSize = %#v, want LogicalSize{Width:321.5,Height:654.25}", secDisp.lastSize)
	}

	// Print and auto-resize assertions (kills print noop, auto_resize negated).
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|print", []byte(`{"label":"secondary"}`))
	if resp.IsErr || len(secDisp.calls) == 0 || secDisp.calls[len(secDisp.calls)-1] != "print" {
		t.Fatalf("print calls=%v err=%s", secDisp.calls, resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_auto_resize", []byte(`{"label":"secondary","value":true}`))
	if resp.IsErr || !secDisp.lastAuto {
		t.Fatalf("set_webview_auto_resize true: lastAuto=%v err=%s", secDisp.lastAuto, resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_auto_resize", []byte(`{"label":"secondary","value":false}`))
	if resp.IsErr || secDisp.lastAuto {
		t.Fatalf("set_webview_auto_resize false: lastAuto=%v err=%s", secDisp.lastAuto, resp.Err.Error())
	}

	// Hide/show/zoom/color/clear assertions (kills hide-calls-show, zoom doubled, color lost, clear noop).
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|webview_hide", []byte(`{"label":"secondary"}`))
	if resp.IsErr || len(secDisp.calls) == 0 || secDisp.calls[len(secDisp.calls)-1] != "hide" {
		t.Fatalf("webview_hide calls=%v err=%s", secDisp.calls, resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|webview_show", []byte(`{"label":"secondary"}`))
	if resp.IsErr || secDisp.calls[len(secDisp.calls)-1] != "show" {
		t.Fatalf("webview_show calls=%v err=%s", secDisp.calls, resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_zoom", []byte(`{"label":"secondary","value":1.75}`))
	if resp.IsErr || secDisp.lastZoom != 1.75 {
		t.Fatalf("set_webview_zoom = %v err=%s, want 1.75", secDisp.lastZoom, resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|set_webview_background_color", []byte(`{"label":"secondary","value":"#112233"}`))
	if resp.IsErr || secDisp.lastBG == nil || *secDisp.lastBG != (tauriutils.Color{R: 0x11, G: 0x22, B: 0x33, A: 0xff}) {
		t.Fatalf("set_webview_background_color = %+v err=%s", secDisp.lastBG, resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|clear_all_browsing_data", []byte(`{"label":"secondary"}`))
	if resp.IsErr || secDisp.calls[len(secDisp.calls)-1] != "clear_all_browsing_data" {
		t.Fatalf("clear_all_browsing_data calls=%v err=%s", secDisp.calls, resp.Err.Error())
	}

	// internal_toggle_devtools treats IsDevtoolsOpen error as closed and opens devtools.
	secDisp.devtoolsErr = errors.New("probe failed")
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|internal_toggle_devtools", []byte(`{"label":"secondary"}`))
	if resp.IsErr || secDisp.calls[len(secDisp.calls)-1] != "open_devtools" {
		t.Fatalf("devtools on error calls=%v err=%s", secDisp.calls, resp.Err.Error())
	}

	// webview_close calls Webview.Close, closing the runtime dispatcher first
	// and then unregistering the webview from AppManager.
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|webview_close", []byte(`{"label":"secondary"}`))
	if resp.IsErr {
		t.Fatalf("webview_close err=%s", resp.Err.Error())
	}
	if len(secDisp.calls) == 0 || secDisp.calls[len(secDisp.calls)-1] != "close" {
		t.Fatalf("webview_close calls=%v, want trailing close", secDisp.calls)
	}
	if h.app.GetWebview("secondary") != nil {
		t.Fatal("secondary should be unregistered after webview_close")
	}

	// create_webview_window decodes full WindowConfig BEFORE label collision checks.
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|create_webview_window", []byte(`{"options":{"label":"main","width":"x"}}`))
	if !resp.IsErr || resp.Err.Error() != "invalid args `options` for command `create_webview_window`: invalid type: string \"x\", expected f64" {
		t.Fatalf("create_webview_window bad width err = %q", resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|create_webview_window", []byte(`{"options":{"label":"main","nope":1}}`))
	if !resp.IsErr || !strings.Contains(resp.Err.Error(), "unknown field `nope`, expected one of `label`, `create`, `url`") || !strings.Contains(resp.Err.Error(), "`generalAutofillEnabled`") {
		t.Fatalf("create_webview_window unknown field err = %q", resp.Err.Error())
	}
	_, resp, _ = dispatchPlugin(t, wp, h.webview, "plugin:webview|create_webview_window", []byte(`{"options":{"label":"winonly"}}`))
	if !resp.IsErr || resp.Err.Error() != "a window with label `winonly` already exists" {
		t.Fatalf("create_webview_window window collision err = %q", resp.Err.Error())
	}
}

func TestExactWireErrorWording(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
	h := newTestHarness("darwin")
	pl := loadAllPlugins(t, "darwin", true)
	cases := []struct {
		plugin string
		cmd    string
		body   string
		want   string
	}{
		{"path", "basename", `{"path":5}`, "invalid args `path` for command `basename`: invalid type: integer `5`, expected a borrowed string"},
		{"path", "resolve_directory", `{"directory":"<b>"}`, "invalid args `directory` for command `resolve_directory`: invalid type: string \"<b>\", expected u16"},
		{"path", "resolve_directory", `{"directory":"é\u0001"}`, "invalid args `directory` for command `resolve_directory`: invalid type: string \"é\\u{1}\", expected u16"},
		{"app", "remove_data_store", `{"uuid":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17]}`, "invalid args `uuid` for command `remove_data_store`: invalid length 17, expected fewer elements in array"},
		{"app", "remove_data_store", `{"uuid":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,"<"]}`, "invalid args `uuid` for command `remove_data_store`: invalid type: string \"<\", expected u8"},
		{"app", "remove_data_store", `{"uuid":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,256]}`, "invalid args `uuid` for command `remove_data_store`: invalid value: integer `256`, expected u8"},
		{"app", "remove_data_store", `{"uuid":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,-1]}`, "invalid args `uuid` for command `remove_data_store`: invalid value: integer `-1`, expected u8"},
		{"webview", "set_webview_size", `{"value":"Physical"}`, "invalid args `value` for command `set_webview_size`: invalid type: unit variant, expected newtype variant"},
		{"webview", "set_webview_size", `{"value":{"Physical":null}}`, "invalid args `value` for command `set_webview_size`: invalid type: null, expected struct PhysicalSize"},
		{"webview", "set_webview_size", `{"value":{"Physical":5}}`, "invalid args `value` for command `set_webview_size`: invalid type: integer `5`, expected struct PhysicalSize"},
		{"webview", "set_webview_size", `{"value":[1,2]}`, "invalid args `value` for command `set_webview_size`: invalid type: sequence, expected string or map"},
		{"webview", "create_webview_window", `{"options":"main"}`, "invalid args `options` for command `create_webview_window`: invalid type: string \"main\", expected struct WindowConfig"},
		{"image", "from_path", `{"path":"/nope/gouri-missing-file.png"}`, "No such file or directory (os error 2)"},
	}
	for _, tc := range cases {
		if tc.plugin == "image" && tc.cmd == "from_path" && runtime.GOOS == "windows" {
			continue
		}
		_, resp, _ := dispatchPlugin(t, pl[tc.plugin], h.webview, "plugin:"+tc.plugin+"|"+tc.cmd, []byte(tc.body))
		if !resp.IsErr || resp.Err.Error() != tc.want {
			t.Errorf("%s|%s %s:\ngot:  %q\nwant: %q", tc.plugin, tc.cmd, tc.body, resp.Err.Error(), tc.want)
		}
	}
}

func TestDefaultWindowIconIsAWebviewImage(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
	h := newTestHarness(runtime.GOOS)
	plugins := loadAllPlugins(t, runtime.GOOS, true)
	pixels := []byte{1, 2, 3, 255, 4, 5, 6, 127}
	h.app.core.context.DefaultIcon = &rt.Icon{RGBA: bytes.Clone(pixels), Width: 2, Height: 1}
	handled, resp, done := dispatchPlugin(t, plugins["app"], h.webview, "plugin:app|default_window_icon", []byte(`{}`))
	var rid uint32
	if !handled || !done || resp.IsErr || resp.Ok.JSON == "null" || json.Unmarshal([]byte(resp.Ok.JSON), &rid) != nil {
		t.Fatalf("default_window_icon: handled=%v done=%v resp=%+v", handled, done, resp)
	}
	h.app.core.context.DefaultIcon.RGBA[0] = 99
	args := mustJSON(map[string]any{"rid": rid})
	_, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|size", args)
	if resp.IsErr || resp.Ok.JSON != `{"width":2,"height":1}` {
		t.Fatalf("size: %+v", resp)
	}
	_, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|rgba", args)
	if resp.IsErr || resp.Ok.Kind != ipc.InvokeResponseBodyRaw || !bytes.Equal(resp.Ok.Raw, pixels) {
		t.Fatalf("rgba: %+v", resp)
	}
	_, resp, _ = dispatchPlugin(t, plugins["resources"], h.webview, "plugin:resources|close", args)
	if resp.IsErr {
		t.Fatalf("close: %+v", resp)
	}
	_, resp, _ = dispatchPlugin(t, plugins["image"], h.webview, "plugin:image|size", args)
	if !resp.IsErr {
		t.Fatal("closed icon still accessible")
	}
}

func TestMonitorByTauriVersion(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
	h := newTestHarness(runtime.GOOS)
	inv := ipc.Invoke{Message: ipc.NewInvokeMessage(h.webview, "current_monitor", ipc.InvokeBody{}, nil)}
	m := Monitor{ScaleFactor: 1.5}
	m.Position.X = -32
	m.Size.Width = 800
	m.WorkArea.Size.Width = 760
	const prefix = `{"name":null,"size":{"width":800,"height":0},"position":{"x":-32,"y":0},`
	const area = `"workArea":{"position":{"x":0,"y":0},"size":{"width":760,"height":0}},`
	const suffix = `"scaleFactor":1.5}`
	const old, current = prefix + suffix, prefix + area + suffix
	for _, tc := range []struct{ version, want string }{
		{"2.0.0", old}, {"2.5.1", old}, {"2.6.0", current}, {"2.13.1", current}, {"", current},
	} {
		h.app.manager().context.TauriCrateVersion = tc.version
		for _, sample := range []struct {
			value any
			want  string
		}{
			{&m, tc.want}, {[]Monitor{m, m}, "[" + tc.want + "," + tc.want + "]"},
			{[]Monitor{}, "[]"}, {(*Monitor)(nil), "null"},
		} {
			got, err := ipc.MarshalIpcResponse(windowCommandValue(inv, sample.value))
			if err != nil || got.JSON != sample.want {
				t.Errorf("monitor for %q: got %s (%v), want %s", tc.version, got.JSON, err, sample.want)
			}
		}
	}
}

func TestImageRGBAByTauriVersion(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
	h := newTestHarness(runtime.GOOS)
	plugin := loadAllPlugins(t, runtime.GOOS, true)["image"]
	for _, sample := range []struct {
		json string
		raw  []byte
	}{
		{"[]", nil},
		{"[255,0,3,128]", []byte{255, 0, 3, 128}},
	} {
		data := sample.json
		args := []byte(`{"width":1,"height":1,"rgba":` + data + "}")
		ok, created, _ := dispatchPlugin(t, plugin, h.webview, "plugin:image|new", args)
		if !ok || created.IsErr {
			t.Fatalf("new: %+v", created)
		}
		read := []byte(`{"rid":` + string(created.Ok.JSON) + "}")
		for _, tc := range []struct {
			version string
			json    bool
		}{
			{"2.0.0", true}, {"2.11.2", true}, {"2.12.0", false}, {"2.13.1", false}, {"", false}, {"unknown", false},
		} {
			h.app.manager().context.TauriCrateVersion = tc.version
			ok, resp, _ := dispatchPlugin(t, plugin, h.webview, "plugin:image|rgba", read)
			if !ok || resp.IsErr {
				t.Fatalf("%q: %+v", tc.version, resp)
			}
			if tc.json {
				if resp.Ok.Kind != ipc.InvokeResponseBodyJSON || resp.Ok.JSON != data {
					t.Errorf("%q: expected JSON %s, got %+v", tc.version, data, resp.Ok)
				}
			} else if resp.Ok.Kind != ipc.InvokeResponseBodyRaw || !bytes.Equal(resp.Ok.Raw, sample.raw) {
				t.Errorf("%q: expected raw %s, got %+v", tc.version, data, resp.Ok)
			}
		}
	}
}

func TestCommandsDynamicFlows(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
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
	// Byte-for-byte comparison for path/init.js (unix and windows).
	pathMac := plugins["path"].InitializationScript
	if pathMac == nil || !pathMac.ForMainFrameOnly || pathMac.Script != goldenPathInitUnix {
		t.Fatalf("darwin path init script mismatch:\ngot:  %q\nwant: %q", pathMac.Script, goldenPathInitUnix)
	}
	pathWin, err := pathPluginForOS("windows")
	if err != nil {
		t.Fatal(err)
	}
	if pathWin.InitializationScript == nil || !pathWin.InitializationScript.ForMainFrameOnly || pathWin.InitializationScript.Script != goldenPathInitWindows {
		t.Fatalf("windows path init script mismatch:\ngot:  %q\nwant: %q", pathWin.InitializationScript.Script, goldenPathInitWindows)
	}

	// Byte-for-byte comparison for webview print.js and toggle-devtools.js.
	wvMacDev, _ := webviewPluginForOS("darwin", true)
	wantMacDev := goldenPrintJS + goldenToggleDevtoolsJS("macos")
	if wvMacDev.InitializationScript == nil || !wvMacDev.InitializationScript.ForMainFrameOnly || wvMacDev.InitializationScript.Script != wantMacDev {
		t.Fatalf("darwin devtools webview script mismatch:\ngot:  %q\nwant: %q", wvMacDev.InitializationScript.Script, wantMacDev)
	}
	wvMacNoDev, _ := webviewPluginForOS("darwin", false)
	if wvMacNoDev.InitializationScript == nil || wvMacNoDev.InitializationScript.Script != goldenPrintJS {
		t.Fatalf("darwin non-devtools webview script mismatch:\ngot:  %q\nwant: %q", wvMacNoDev.InitializationScript.Script, goldenPrintJS)
	}
	wvLinuxNoDev, _ := webviewPluginForOS("linux", false)
	if wvLinuxNoDev.InitializationScript != nil {
		t.Fatalf("linux non-devtools webview should have nil script, got %q", wvLinuxNoDev.InitializationScript.Script)
	}
	wvLinuxDev, _ := webviewPluginForOS("linux", true)
	wantLinuxDev := goldenToggleDevtoolsJS("linux")
	if wvLinuxDev.InitializationScript == nil || wvLinuxDev.InitializationScript.Script != wantLinuxDev {
		t.Fatalf("linux devtools webview script mismatch:\ngot:  %q\nwant: %q", wvLinuxDev.InitializationScript.Script, wantLinuxDev)
	}
}

func TestPluginPlatformGatesAndUnknownCommands(t *testing.T) {
	guitest.Headless(t, "fake runtime in memory")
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
	guitest.Headless(t, "fake runtime in memory")
	expected := map[string][]string{
		"app": {
			"app_hide", "app_show", "bundle_type", "default_window_icon",
			"exit", "fetch_data_store_identifiers", "fetch_profile_identifiers", "identifier", "name",
			"remove_data_store", "remove_profile", "set_app_theme", "set_dock_visibility",
			"supports_multiple_windows", "tauri_version", "version",
		},
		"image": {
			"from_bytes", "from_path", "new", "rgba", "size",
		},
		"path": {
			"basename", "dirname", "extname", "is_absolute",
			"join", "normalize", "resolve", "resolve_directory", "resolve_external_bin",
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
			handled, _, got := dispatchPlugin(t, plugins[pluginName], h.webview, "plugin:"+pluginName+"|"+cmd, []byte(`{}`))
			if !handled || !got {
				t.Errorf("plugin %s did not handle permitted command %q (handled=%v got=%v)", pluginName, cmd, handled, got)
			}
		}
	}
	for _, extra := range []string{"register_listener", "remove_listener"} {
		handled, _, got := dispatchPlugin(t, plugins["app"], h.webview, "plugin:app|"+extra, []byte(`{}`))
		if handled || got {
			t.Errorf("core:app %q should not be registered by app_plugin.go", extra)
		}
	}
}

func TestDefaultPluginConstructors(t *testing.T) {
	app, err := appPlugin()
	if err != nil || app == nil || app.Name != "app" {
		t.Fatalf("appPlugin() = (%v, %v), want name \"app\"", app, err)
	}
	pth, err := pathPlugin()
	if err != nil || pth == nil || pth.Name != "path" {
		t.Fatalf("pathPlugin() = (%v, %v), want name \"path\"", pth, err)
	}
	wv, err := webviewPlugin()
	if err != nil || wv == nil || wv.Name != "webview" {
		t.Fatalf("webviewPlugin() = (%v, %v), want name \"webview\"", wv, err)
	}
	h := newTestHarness(runtime.GOOS)
	handled, _, _ := dispatchPlugin(t, wv, h.webview, "plugin:webview|internal_toggle_devtools", []byte(`{}`))
	if handled {
		t.Fatalf("webviewPlugin() should default devtools off")
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func TestDroppedStoreFetch(t *testing.T) {
	h := newTestHarness("darwin")
	late := newLateRuntimeHandle()
	h.app.handle = late
	done := make(chan error, 1)
	if err := h.app.FetchDataStoreIdentifiers(func(_ [][16]byte, err error) { done <- err }); err != nil {
		t.Fatal(err)
	}
	h.app.core.jobs.end()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("dropped fetch succeeded")
		}
	default:
		t.Fatal("no answer for dropped main thread task")
	}
}

func TestPathCommandsByTauriVersion(t *testing.T) {
	// Before 2.6, join inserted a separator even for an empty element.
	// 2.12 was the first version to return "." for normalize("").
	for _, goos := range []string{"linux", "darwin", "windows"} {
		plugin, err := pathPluginForOS(goos)
		if err != nil {
			t.Fatal(err)
		}
		root := "/"
		if goos == "windows" {
			root = `\`
		}
		for _, v := range []struct {
			crate, empty, leading, single string
		}{
			{"2.0.0", "", root + "file", root},
			{"2.5.1", "", root + "file", root},
			{"2.6.0", "", "file", "."},
			{"2.10.3", "", "file", "."},
			{"2.11.2+build", "", "file", "."},
			{"2.12.0", ".", "file", "."},
			{"2.13.1", ".", "file", "."},
			{"", ".", "file", "."},
			{"unknown", ".", "file", "."},
		} {
			h := newTestHarness(goos)
			h.app.manager().context.TauriCrateVersion = v.crate
			for _, tc := range []struct{ cmd, args, want string }{
				{"normalize", `{"path":""}`, v.empty},
				{"normalize", `{"path":"."}`, "."},
				{"normalize", `{"path":".."}`, ".."},
				{"normalize", `{"path":"a/.."}`, ""},
				{"join", `{"paths":["","file"]}`, v.leading},
				{"join", `{"paths":[""]}`, v.single},
				{"join", `{"paths":[]}`, "."},
				{"join", `{"paths":["a","","file"]}`, "a" + root + "file"},
			} {
				handled, resp, ok := dispatchPlugin(t, plugin, h.webview, "plugin:path|"+tc.cmd, []byte(tc.args))
				want, _ := json.Marshal(tc.want)
				if !handled || !ok || resp.IsErr || resp.Ok.JSON != string(want) {
					t.Errorf("%s %q %s %s: got %q, want %s", goos, v.crate, tc.cmd, tc.args, resp.Ok.JSON, want)
				}
			}
		}
	}
}

func TestAppTauriVersionIsPerApplication(t *testing.T) {
	plugin, err := appPlugin()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"", "2.12.1", "2.11.2", ""} {
		h := newTestHarness("linux")
		h.app.manager().context.TauriCrateVersion = source
		handled, resp, ok := dispatchPlugin(t, plugin, h.webview, "plugin:app|tauri_version", []byte("{}"))
		want := source
		if want == "" {
			want = tauriCrateVersion
		}
		if !handled || !ok || resp.IsErr || resp.Ok.JSON != `"`+want+`"` {
			t.Errorf("source %q, got %q want %q", source, resp.Ok.JSON, want)
		}
	}
}

func TestImageCommandFeatures(t *testing.T) {
	guitest.Headless(t, "The webview and image resource table are in memory.")
	h := newTestHarness("linux")
	ints := make([]int, len(testPNG1x1Red))
	for i, b := range testPNG1x1Red {
		ints[i] = int(b)
	}
	raw := mustJSON(map[string]any{"bytes": ints})
	for _, d := range []image.Decoder{image.NoFormats, image.PNGOnly, image.AllFormats} {
		wp, err := imagePluginWithDecoder(d)
		if err != nil {
			t.Fatal(err)
		}
		h.app.core.context.ImageDecoder = d
		for _, command := range []string{"from_path", "from_bytes"} {
			if d == image.NoFormats {
				_, result, _ := dispatchPlugin(t, wp, h.webview, "plugin:image|"+command, []byte("{}"))
				want := command + " is only supported if the `image-ico` or `image-png` Cargo features are enabled"
				if !result.IsErr || result.Err.Error() != want {
					t.Errorf("%s result %+v", command, result)
				}
			}
		}
		_, result, _ := dispatchPlugin(t, wp, h.webview, "plugin:image|from_bytes", raw)
		if result.IsErr != (d == image.NoFormats) {
			t.Fatalf("decoder %d got %+v", d, result)
		}
		_, result, _ = dispatchPlugin(t, wp, h.webview, "plugin:image|new", []byte(`{"rgba":[1,2,3,4],"width":1,"height":1}`))
		if result.IsErr {
			t.Fatal(result.Err)
		}
		id, err := image.NewCmd(h.webview.ResourcesTable(), []byte{1, 2, 3, 4}, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, js := range []image.JsImage{
			{Kind: image.JsImageResource, Resource: id},
			{Kind: image.JsImageRGBA, RGBA: []byte{4, 3, 2, 1}, Width: 1, Height: 1},
			{Kind: image.JsImageBytes, Bytes: testPNG1x1Red},
		} {
			img, err := h.webview.ResolveImage(js)
			if d == image.NoFormats && js.Kind == image.JsImageBytes {
				if err == nil || err.Error() != "expected RGBA image data, found raw bytes" {
					t.Fatalf("raw bytes: %v", err)
				}
			} else if err != nil || img.Width() != 1 || img.Height() != 1 {
				t.Fatalf("image %d: %v", js.Kind, err)
			}
		}
	}
}

func TestAppProfilesByPlatform(t *testing.T) {
	guitest.Headless(t, "in-memory application runtime")
	const data = `[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15]`
	id := [16]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	for _, osName := range []string{"windows", "darwin", "ios", "linux", "android"} {
		t.Run(osName, func(t *testing.T) {
			h := newTestHarness(osName)
			h.rtH.fetchedIDs = [][16]byte{id}
			p, err := appPluginForOS(osName)
			if err != nil {
				t.Fatal(err)
			}
			invoke := func(cmd, body string) string {
				t.Helper()
				ok, resp, got := dispatchPlugin(t, p, h.webview, "plugin:app|"+cmd, []byte(body))
				if !ok || !got || resp.IsErr {
					t.Fatalf("%s: %v %v %s", cmd, ok, got, resp.Err.Error())
				}
				return resp.Ok.JSON
			}
			apple := osName == "darwin" || osName == "ios"
			for _, tc := range []struct {
				fetch, remove, key string
				supported          bool
			}{
				{"fetch_profile_identifiers", "remove_profile", "profileIdentifier", apple || osName == "windows"},
				{"fetch_data_store_identifiers", "remove_data_store", "uuid", apple},
			} {
				want := "[]"
				if tc.supported {
					want = "[" + data + "]"
				}
				if got := invoke(tc.fetch, "{}"); got != want {
					t.Errorf("%s: %v, want %v", tc.fetch, got, want)
				}
				h.rtH.removedUUIDs = nil
				if got := invoke(tc.remove, `{"`+tc.key+`":`+data+"}"); got != "null" {
					t.Errorf("remove: %s", got)
				}
				ids := h.rtH.removedUUIDs
				if tc.supported && (len(ids) != 1 || ids[0] != id) || !tc.supported && len(ids) != 0 {
					t.Errorf("%s: unexpected removals %v", tc.remove, ids)
				}
			}
		})
	}
}

func TestProfileIdentifierErrorOrder(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{`[null]`, "invalid type: null, expected u8"},
		{`[3,256]`, "invalid value: integer `256`, expected u8"},
		{`["a",0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]`, `invalid type: string "a", expected u8`},
		{`[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,null]`, "invalid length 17, expected fewer elements in array"},
		{`[1,2]`, "invalid length 2, expected an array of length 16"},
	} {
		var id wireUUID16
		if err := id.UnmarshalJSON([]byte(tc.data)); err == nil || err.Error() != tc.want {
			t.Errorf("%s: %v, want %s", tc.data, err, tc.want)
		}
	}
}
