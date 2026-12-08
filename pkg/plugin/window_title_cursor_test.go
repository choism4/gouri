package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// titleCursorMock is a WindowController with native title storage and a
// global pointer position, like the runtimes.
type titleCursorMock struct {
	titles    map[string]string
	cursorX   float64
	cursorY   float64
	cursorErr error
}

func (m *titleCursorMock) WindowExists(label string) bool { _, ok := m.titles[label]; return ok }
func (m *titleCursorMock) SetWindowTitle(label, title string) error {
	if _, ok := m.titles[label]; !ok {
		return errors.New("window not found")
	}
	m.titles[label] = title
	return nil
}
func (m *titleCursorMock) ShowWindow(string) error  { return nil }
func (m *titleCursorMock) HideWindow(string) error  { return nil }
func (m *titleCursorMock) CloseWindow(string) error { return nil }
func (m *titleCursorMock) WindowTitle(label string) (string, error) {
	title, ok := m.titles[label]
	if !ok {
		return "", errors.New("window not found")
	}
	return title, nil
}
func (m *titleCursorMock) CursorPosition() (float64, float64, error) {
	return m.cursorX, m.cursorY, m.cursorErr
}

func newTitleCursorRouter(t *testing.T, ctrl plugin.WindowController) func(cmd, args string) core.InvokeResponse {
	t.Helper()
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	return func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}
}

// Window.title() invokes plugin:window|title {label} and gets the native title
// (tauri crates/tauri/src/window/plugin.rs getter!(title, String)).
func TestWindowTitleReadsNativeTitle(t *testing.T) {
	var _ plugin.WindowTitleController = (*titleCursorMock)(nil)
	ctrl := &titleCursorMock{titles: map[string]string{"main": "Main", "second": "Second"}}
	call := newTitleCursorRouter(t, ctrl)

	if resp := call("plugin:window|title", `{"label":"second"}`); !resp.OK || resp.Data != "Second" {
		t.Fatalf("title(second) = %+v, want Second", resp)
	}
	if resp := call("plugin:window|set_title", `{"label":"main","value":"Renamed"}`); !resp.OK {
		t.Fatalf("set_title = %+v", resp)
	}
	if resp := call("plugin:window|title", `{"label":"main"}`); !resp.OK || resp.Data != "Renamed" {
		t.Fatalf("title(main) after set_title = %+v, want Renamed", resp)
	}
	if resp := call("plugin:window|title", `{"label":"missing"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeNotFound) {
		t.Fatalf("title(missing) = %+v, want %s", resp, plugin.ErrCodeNotFound)
	}
}

// cursorPosition() invokes plugin:window|cursor_position and gets a physical
// f64 position (getter!(cursor_position, PhysicalPosition<f64>)).
func TestWindowCursorPositionIsPhysicalFloat(t *testing.T) {
	var _ plugin.CursorPositionController = (*titleCursorMock)(nil)
	ctrl := &titleCursorMock{titles: map[string]string{"main": ""}, cursorX: 1201.5, cursorY: 37}
	call := newTitleCursorRouter(t, ctrl)

	resp := call("plugin:window|cursor_position", `{}`)
	if !resp.OK {
		t.Fatalf("cursor_position = %+v", resp)
	}
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"x":1201.5,"y":37}` {
		t.Fatalf("cursor_position payload = %s, want {\"x\":1201.5,\"y\":37}", raw)
	}

	if resp := call("plugin:window|cursor_position", `{"label":"missing"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeNotFound) {
		t.Fatalf("cursor_position(missing window) = %+v, want %s", resp, plugin.ErrCodeNotFound)
	}

	ctrl.cursorErr = errors.New("no pointer device")
	if resp := call("plugin:window|cursor_position", `{}`); resp.OK || !strings.Contains(resp.Error, "no pointer device") {
		t.Fatalf("cursor_position with a failing backend = %+v, want the backend error", resp)
	}
}

// Window.setTitle() in @tauri-apps/api sends {label, value}
// (setter!(set_title, &str)); the compat module sends {label, title}.
func TestWindowSetTitleAcceptsUpstreamValue(t *testing.T) {
	ctrl := &titleCursorMock{titles: map[string]string{"main": "Main"}}
	call := newTitleCursorRouter(t, ctrl)
	if resp := call("plugin:window|set_title", `{"label":"main","value":"From value"}`); !resp.OK || ctrl.titles["main"] != "From value" {
		t.Fatalf("set_title {value} = %+v, title %q", resp, ctrl.titles["main"])
	}
	if resp := call("plugin:window|set_title", `{"label":"main","title":"From title"}`); !resp.OK || ctrl.titles["main"] != "From title" {
		t.Fatalf("set_title {title} = %+v, title %q", resp, ctrl.titles["main"])
	}
	if resp := call("plugin:window|set_title", `{"label":"main"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("set_title without a title = %+v, want %s", resp, plugin.ErrCodeInvalidArgs)
	}
}
