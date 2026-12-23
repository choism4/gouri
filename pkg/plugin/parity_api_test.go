package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func dispatchParity(r *ipc.Router, cmd, payload string) (any, error) {
	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "parity-test",
		Cmd:  cmd,
		Args: json.RawMessage(payload),
	})
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	return resp.Data, nil
}

type parityRecordedEvent struct {
	Target  string
	Event   string
	Payload any
}

type parityMockWindow struct {
	id string
}

func (w parityMockWindow) ID() string           { return w.id }
func (w parityMockWindow) SetTitle(string)      {}
func (w parityMockWindow) SetSize(int, int)     {}
func (w parityMockWindow) Eval(string) error    { return nil }
func (w parityMockWindow) LoadURL(string) error { return nil }
func (w parityMockWindow) Close() error         { return nil }

type parityMockController struct {
	createdOpts  core.WindowOptions
	themeByLabel map[string]string
	scale        float64
	outerX       int
	outerY       int
	posCalls     [][3]any
	flagCalls    map[string]bool
	maximized    []string
	focused      []string
	events       []parityRecordedEvent
	exists       map[string]bool
}

func (m *parityMockController) WindowExists(label string) bool      { return m.exists[label] }
func (m *parityMockController) SetWindowTitle(string, string) error { return nil }
func (m *parityMockController) ShowWindow(string) error             { return nil }
func (m *parityMockController) HideWindow(string) error             { return nil }
func (m *parityMockController) CloseWindow(string) error            { return nil }
func (m *parityMockController) WindowTheme(label string) (string, error) {
	t, ok := m.themeByLabel[label]
	if !ok {
		return "", errors.New("window not found")
	}
	return t, nil
}
func (m *parityMockController) CreateWindow(opts core.WindowOptions) (core.Window, error) {
	m.createdOpts = opts
	if m.exists == nil {
		m.exists = map[string]bool{}
	}
	m.exists[opts.Label] = true
	return parityMockWindow{id: opts.Label}, nil
}
func (m *parityMockController) SetWindowSize(string, int, int) error { return nil }
func (m *parityMockController) SetWindowPosition(label string, x, y int) error {
	m.posCalls = append(m.posCalls, [3]any{label, x, y})
	m.outerX, m.outerY = x, y
	return nil
}
func (m *parityMockController) WindowInnerSize(string) (int, int, error)     { return 420, 420, nil }
func (m *parityMockController) WindowOuterSize(string) (int, int, error)     { return 420, 420, nil }
func (m *parityMockController) WindowInnerPosition(string) (int, int, error) { return m.outerX, m.outerY, nil }
func (m *parityMockController) WindowOuterPosition(string) (int, int, error) { return m.outerX, m.outerY, nil }
func (m *parityMockController) WindowScaleFactor(string) (float64, error) {
	if m.scale == 0 {
		return 1, nil
	}
	return m.scale, nil
}
func (m *parityMockController) MinimizeWindow(string) error              { return nil }
func (m *parityMockController) UnminimizeWindow(string) error            { return nil }
func (m *parityMockController) MaximizeWindow(label string) error        { m.maximized = append(m.maximized, label); return nil }
func (m *parityMockController) UnmaximizeWindow(string) error            { return nil }
func (m *parityMockController) IsWindowMaximized(string) (bool, error)   { return false, nil }
func (m *parityMockController) IsWindowMinimized(string) (bool, error)   { return false, nil }
func (m *parityMockController) IsWindowFullscreen(string) (bool, error)  { return false, nil }
func (m *parityMockController) SetWindowFullscreen(string, bool) error   { return nil }
func (m *parityMockController) IsWindowFocused(string) (bool, error)     { return false, nil }
func (m *parityMockController) CenterWindow(string) error                { return nil }
func (m *parityMockController) SetWindowResizable(string, bool) error    { return nil }
func (m *parityMockController) SetWindowMinSize(string, int, int) error  { return nil }
func (m *parityMockController) FocusWindow(label string) error           { m.focused = append(m.focused, label); return nil }
func (m *parityMockController) WindowFlag(string, string) (bool, error)  { return false, nil }
func (m *parityMockController) SetWindowFlag(_ string, flag string, val bool) error {
	if m.flagCalls == nil {
		m.flagCalls = map[string]bool{}
	}
	m.flagCalls[flag] = val
	return nil
}
func (m *parityMockController) EmitTo(target, event string, payload any) error {
	m.events = append(m.events, parityRecordedEvent{Target: target, Event: event, Payload: payload})
	return nil
}

// Recorded answer from Tauri 2.12.7 mac8/win8 focus.tauri.1.json [open-second]:
//   page.main.api.window.theme = "light"
//   page.second.api.window.theme = "light"
func TestWindowThemeMatchesRecordedTauri(t *testing.T) {
	ctrl := &parityMockController{themeByLabel: map[string]string{"main": "light", "second": "dark"}}
	r := ipc.NewRouter()
	if err := NewWindowPlugin(WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	res, err := dispatchParity(r, CmdWindowTheme, `{"label":"main"}`)
	if err != nil {
		t.Fatalf("theme(main) failed: %v", err)
	}
	if res != "light" {
		t.Fatalf("theme(main) = %v, want %q", res, "light")
	}
	res, err = dispatchParity(r, CmdWindowTheme, `{"label":"second"}`)
	if err != nil {
		t.Fatalf("theme(second) failed: %v", err)
	}
	if res != "dark" {
		t.Fatalf("theme(second) = %v, want %q", res, "dark")
	}
}

// Recorded answers from Tauri 2.12.7 mac8/win8 focus.tauri.1.json [open-second]:
//   streams.runtime:main = [
//     {"name":"tauri://webview-created","data":{"payload.label":"second"}},
//     {"name":"tauri://window-created","data":{"payload.label":"second"}}
//   ]
//   page.second.dom.path = "/" (from url: "index.html")
//   page.second.api.window.outerPosition = {x: 30, y: 60}
func TestWindowCreateParityMatchesRecordedTauri(t *testing.T) {
	ctrl := &parityMockController{scale: 1, exists: map[string]bool{"main": true}}
	r := ipc.NewRouter()
	if err := NewWindowPlugin(WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	payload := `{
		"label": "second",
		"url": "index.html",
		"x": 30,
		"y": 60,
		"width": 420.0,
		"height": 420.0,
		"fullscreen": true,
		"acceptFirstMouse": true,
		"backgroundColor": [17, 34, 51, 255],
		"backgroundThrottling": "disabled",
		"maximized": true,
		"closable": false,
		"focusable": false,
		"alwaysOnBottom": true,
		"visibleOnAllWorkspaces": true,
		"contentProtected": true,
		"focus": true
	}`
	if _, err := dispatchParity(r, CmdWindowCreate, payload); err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if ctrl.createdOpts.URL != "" {
		t.Fatalf("url for index.html = %q, want %q (serves \"/\")", ctrl.createdOpts.URL, "")
	}
	if !ctrl.createdOpts.Fullscreen || !ctrl.createdOpts.AcceptFirstMouse || ctrl.createdOpts.BackgroundThrottling != "disabled" {
		t.Fatalf("window options not forwarded: %+v", ctrl.createdOpts)
	}
	if ctrl.createdOpts.BackgroundColor != "#112233ff" {
		t.Fatalf("backgroundColor = %q, want %q", ctrl.createdOpts.BackgroundColor, "#112233ff")
	}
	if len(ctrl.posCalls) != 1 || ctrl.posCalls[0] != ([3]any{"second", 30, 60}) {
		t.Fatalf("posCalls = %v, want [{second 30 60}]", ctrl.posCalls)
	}
	for _, flag := range []string{WindowFlagAlwaysOnBottom, WindowFlagVisibleOnAllWorkspaces, WindowFlagContentProtected} {
		if !ctrl.flagCalls[flag] {
			t.Fatalf("expected flag %s = true, got %v", flag, ctrl.flagCalls)
		}
	}
	if ctrl.flagCalls[WindowFlagClosable] || ctrl.flagCalls[WindowFlagFocusable] {
		t.Fatalf("expected closable=false and focusable=false, got %v", ctrl.flagCalls)
	}
	if len(ctrl.maximized) != 1 || ctrl.maximized[0] != "second" {
		t.Fatalf("maximized = %v, want [second]", ctrl.maximized)
	}
	if len(ctrl.focused) != 1 || ctrl.focused[0] != "second" {
		t.Fatalf("focused = %v, want [second]", ctrl.focused)
	}
	if len(ctrl.events) != 2 {
		t.Fatalf("events = %v, want 2 created events", ctrl.events)
	}
	if ctrl.events[0].Target != "" || ctrl.events[0].Event != "tauri://webview-created" {
		t.Fatalf("event[0] = %+v, want broadcast tauri://webview-created", ctrl.events[0])
	}
	if ctrl.events[1].Target != "" || ctrl.events[1].Event != "tauri://window-created" {
		t.Fatalf("event[1] = %+v, want broadcast tauri://window-created", ctrl.events[1])
	}
	p0, _ := ctrl.events[0].Payload.(map[string]string)
	p1, _ := ctrl.events[1].Payload.(map[string]string)
	if p0["label"] != "second" || p1["label"] != "second" {
		t.Fatalf("created event payloads = %v, %v; want label=second", p0, p1)
	}
}

func TestWindowCreatePositionScalesAndRespectsCenter(t *testing.T) {
	ctrl := &parityMockController{scale: 2, exists: map[string]bool{}}
	r := ipc.NewRouter()
	if err := NewWindowPlugin(WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	if _, err := dispatchParity(r, CmdWindowCreate, `{"label":"hidpi","x":30,"y":60,"width":200,"height":200}`); err != nil {
		t.Fatal(err)
	}
	if len(ctrl.posCalls) != 1 || ctrl.posCalls[0] != ([3]any{"hidpi", 60, 120}) {
		t.Fatalf("hidpi posCalls = %v, want [{hidpi 60 120}]", ctrl.posCalls)
	}
	if _, err := dispatchParity(r, CmdWindowCreate, `{"label":"centered","x":30,"y":60,"center":true,"url":"page.html","backgroundColor":{"red":1,"green":2,"blue":3}}`); err != nil {
		t.Fatal(err)
	}
	if len(ctrl.posCalls) != 1 {
		t.Fatalf("center=true must not call SetWindowPosition, got %v", ctrl.posCalls)
	}
	if ctrl.createdOpts.URL != "page.html" {
		t.Fatalf("non-index url mutated to %q", ctrl.createdOpts.URL)
	}
	if ctrl.createdOpts.BackgroundColor != "#010203ff" {
		t.Fatalf("backgroundColor obj = %q, want #010203ff", ctrl.createdOpts.BackgroundColor)
	}
}

func TestAppAndPathNonNativeCommands(t *testing.T) {
	r := ipc.NewRouter()
	cfg := core.Config{Identifier: "org.example.app", Version: "1.2.3", ProductName: "Example"}
	if err := NewAppPlugin(WithAppPluginConfig(cfg)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	if err := NewPathPlugin().RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		cmd     string
		payload string
		want    any
	}{
		{CmdAppTauriVersion, `{}`, compatTauriVersion},
		{CmdAppIdentifier, `{}`, "org.example.app"},
		{CmdAppSupportsMultipleWindows, `{}`, true},
		{CmdAppBundleType, `{}`, nil},
		{CmdPathNormalize, `{"path":""}`, "."},
		{CmdPathNormalize, `{"path":"."}`, "."},
		{CmdPathNormalize, `{"path":".."}`, ".."},
		{CmdPathJoin, `{"paths":["a","b","c"]}`, "a/b/c"},
		{CmdPathDirname, `{"path":"/a/b/c.txt"}`, "/a/b"},
		{CmdPathExtname, `{"path":"/a/b/c.txt"}`, "txt"},
		{CmdPathBasename, `{"path":"/path/to/some-json-file.json","ext":".json"}`, "some-json-file"},
		{CmdPathBasename, `{"path":"/path/to/some-json-file.json","ext":"json"}`, "some-json-file."},
	}
	for _, tc := range checks {
		got, err := dispatchParity(r, tc.cmd, tc.payload)
		if err != nil {
			t.Errorf("%s(%s) unexpected error: %v", tc.cmd, tc.payload, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s(%s) = %#v, want %#v", tc.cmd, tc.payload, got, tc.want)
		}
	}

	for _, errCase := range []struct{ cmd, payload, wantSub string }{
		{CmdPathDirname, `{"path":"/"}`, "no parent directory"},
		{CmdPathExtname, `{"path":"/a/b/noext"}`, "no extension"},
		{CmdPathBasename, `{"path":"/"}`, "no basename"},
	} {
		if _, err := dispatchParity(r, errCase.cmd, errCase.payload); err == nil || !strings.Contains(err.Error(), errCase.wantSub) {
			t.Errorf("%s(%s) err = %v, want substring %q", errCase.cmd, errCase.payload, err, errCase.wantSub)
		}
	}
}
