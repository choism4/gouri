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
	opts := ctrl.createdOpts
	if opts.URL != "index.html" {
		t.Fatalf("url = %q; the runtime decides what index.html is", opts.URL)
	}
	if !opts.Fullscreen || !opts.AcceptFirstMouse || opts.BackgroundThrottling != "disabled" || opts.BackgroundColor != "#112233ff" {
		t.Fatalf("window options not forwarded: %+v", opts)
	}
	if x, ok := opts.Position(); !ok || x != (core.Position{X: 30, Y: 60}) {
		t.Fatalf("position = %v, %v", x, ok)
	}
	if !opts.AlwaysOnBottom || !opts.VisibleOnAllWorkspaces || !opts.ContentProtected || !opts.Maximized ||
		opts.IsClosable() || opts.IsFocusable() || !opts.IsFocused() {
		t.Fatalf("window options not forwarded: %+v", opts)
	}
	// Nothing is left to do once the window exists: it could already be on screen.
	if len(ctrl.posCalls)+len(ctrl.flagCalls)+len(ctrl.maximized)+len(ctrl.focused)+len(ctrl.events) != 0 {
		t.Fatalf("changed the window after its creation: %+v", ctrl)
	}
}

func TestWindowCreatePosition(t *testing.T) {
	for payload, want := range map[string]bool{
		`{"label":"a","x":30,"y":60}`:               true,
		`{"label":"a","x":0,"y":0}`:                 true,
		`{"label":"a","x":30}`:                      false,
		`{"label":"a","y":60}`:                      false,
		`{"label":"a","x":30,"y":60,"center":true}`: false,
		`{"label":"a"}`:                             false,
	} {
		ctrl := &parityMockController{exists: map[string]bool{}}
		r := ipc.NewRouter()
		if err := NewWindowPlugin(WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
			t.Fatal(err)
		}
		if _, err := dispatchParity(r, CmdWindowCreate, payload); err != nil {
			t.Fatal(err)
		}
		if _, ok := ctrl.createdOpts.Position(); ok != want {
			t.Errorf("%s: position %v, want %v", payload, ok, want)
		}
	}
}

func TestAppAndPathNonNativeCommands(t *testing.T) {
	r := ipc.NewRouter()
	cfg := core.Config{Identifier: "org.example.app", Version: "1.2.3", ProductName: "Example"}
	if err := NewAppPlugin(WithAppPluginConfig(cfg)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	if err := NewPathPlugin(WithPathGOOS("linux")).RegisterOnRouter(r); err != nil {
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
		{CmdPathDirname, `{"path":"/"}`, "path does not have a parent"},
		{CmdPathExtname, `{"path":"/a/b/noext"}`, "path does not have an extension"},
		{CmdPathBasename, `{"path":"/"}`, "path does not have a basename"},
	} {
		if _, err := dispatchParity(r, errCase.cmd, errCase.payload); err == nil || !strings.Contains(err.Error(), errCase.wantSub) {
			t.Errorf("%s(%s) err = %v, want substring %q", errCase.cmd, errCase.payload, err, errCase.wantSub)
		}
	}
}

// The marker the bundler writes decides, except on macOS, where there is only one kind.
func TestBundleType(t *testing.T) {
	for _, c := range []struct {
		marker, goos string
		want         any
	}{
		{"__TAURI_BUNDLE_TYPE_VAR_UNK", "windows", nil},
		{"__TAURI_BUNDLE_TYPE_VAR_UNK", "linux", nil},
		{"__TAURI_BUNDLE_TYPE_VAR_UNK", "darwin", "app"},
		{"__TAURI_BUNDLE_TYPE_VAR_NSS", "windows", "nsis"},
		{"__TAURI_BUNDLE_TYPE_VAR_MSI", "windows", "msi"},
		{"__TAURI_BUNDLE_TYPE_VAR_DEB", "linux", "deb"},
		{"__TAURI_BUNDLE_TYPE_VAR_RPM", "linux", "rpm"},
		{"__TAURI_BUNDLE_TYPE_VAR_APP", "linux", "appimage"},
	} {
		if got := bundleType(c.marker, c.goos); got != c.want {
			t.Errorf("bundleType(%s, %s) = %v, want %v", c.marker, c.goos, got, c.want)
		}
	}
}

// Cases from the tests of tauri/src/path/plugin.rs and from what std::path does with
// separators, empty parents and "..".
func TestPathCommandsPerSystem(t *testing.T) {
	const bad = "<error>"
	for _, c := range []struct{ goos, cmd, payload, want string }{
		{"linux", CmdPathBasename, `{"path":"/path/to/some-json-file.json"}`, "some-json-file.json"},
		{"linux", CmdPathBasename, `{"path":"/path/to/some-json-file.json","ext":".json"}`, "some-json-file"},
		{"linux", CmdPathBasename, `{"path":"/path/to/some-json-file.json.json","ext":".json"}`, "some-json-file.json"},
		{"linux", CmdPathBasename, `{"path":"/path/.."}`, bad},
		{"linux", CmdPathBasename, `{"path":"a\\b"}`, `a\b`},
		{"windows", CmdPathBasename, `{"path":"a\\b"}`, "b"},
		{"linux", CmdPathJoin, `{"paths":[]}`, "."},
		{"linux", CmdPathJoin, `{"paths":[""]}`, "."},
		{"linux", CmdPathJoin, `{"paths":["..","a"]}`, "a"},
		{"linux", CmdPathJoin, `{"paths":["a","..","b"]}`, "b"},
		{"linux", CmdPathJoin, `{"paths":["a\\b","c"]}`, `a\b/c`},
		{"windows", CmdPathJoin, `{"paths":["a\\b","c"]}`, `a\b\c`},
		{"linux", CmdPathNormalize, `{"path":"a/./b/../c"}`, "a/c"},
		{"windows", CmdPathNormalize, `{"path":"a/./b/../c"}`, `a\c`},
		{"linux", CmdPathDirname, `{"path":"file"}`, ""},
		{"linux", CmdPathDirname, `{"path":""}`, bad},
		{"windows", CmdPathDirname, `{"path":"C:\\a\\b"}`, `C:\a`},
		{"windows", CmdPathDirname, `{"path":"C:\\"}`, bad},
		{"linux", CmdPathExtname, `{"path":".bashrc"}`, bad},
		{"linux", CmdPathExtname, `{"path":"a.tar.gz"}`, "gz"},
	} {
		r := ipc.NewRouter()
		if err := NewPathPlugin(WithPathGOOS(c.goos)).RegisterOnRouter(r); err != nil {
			t.Fatal(err)
		}
		got, err := dispatchParity(r, c.cmd, c.payload)
		if err != nil {
			got = bad
		}
		if got != c.want {
			t.Errorf("%s %s(%s) = %q (%v), want %q", c.goos, c.cmd, c.payload, got, err, c.want)
		}
	}
}
