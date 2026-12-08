package window_state

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type fakeWin struct {
	width      int
	height     int
	x          int
	y          int
	maximized  bool
	minimized  bool
	fullscreen bool
	visible    bool
	decorated  bool
	title      string
}

type fakeWindowController struct {
	wins map[string]*fakeWin
}

func newFakeWindowController() *fakeWindowController {
	return &fakeWindowController{wins: make(map[string]*fakeWin)}
}

func (c *fakeWindowController) WindowExists(label string) bool {
	_, ok := c.wins[label]
	return ok
}

func (c *fakeWindowController) ListWindows() []string {
	out := make([]string, 0, len(c.wins))
	for k := range c.wins {
		out = append(out, k)
	}
	return out
}

func (c *fakeWindowController) SetWindowTitle(label, title string) error {
	w, ok := c.wins[label]
	if !ok {
		return fmt.Errorf("not found")
	}
	w.title = title
	return nil
}

func (c *fakeWindowController) ShowWindow(label string) error {
	w, ok := c.wins[label]
	if !ok {
		return fmt.Errorf("not found")
	}
	w.visible = true
	return nil
}

func (c *fakeWindowController) HideWindow(label string) error {
	w, ok := c.wins[label]
	if !ok {
		return fmt.Errorf("not found")
	}
	w.visible = false
	return nil
}

func (c *fakeWindowController) CloseWindow(label string) error {
	delete(c.wins, label)
	return nil
}

func (c *fakeWindowController) IsWindowVisible(label string) (bool, error) {
	w, ok := c.wins[label]
	if !ok {
		return false, fmt.Errorf("not found")
	}
	return w.visible, nil
}

func (c *fakeWindowController) SetWindowSize(label string, width, height int) error {
	w, ok := c.wins[label]
	if !ok {
		return fmt.Errorf("not found")
	}
	w.width, w.height = width, height
	return nil
}

func (c *fakeWindowController) SetWindowPosition(label string, x, y int) error {
	w, ok := c.wins[label]
	if !ok {
		return fmt.Errorf("not found")
	}
	w.x, w.y = x, y
	return nil
}

func (c *fakeWindowController) WindowInnerSize(label string) (int, int, error) {
	w, ok := c.wins[label]
	if !ok {
		return 0, 0, fmt.Errorf("not found")
	}
	return w.width, w.height, nil
}

func (c *fakeWindowController) WindowOuterSize(label string) (int, int, error) {
	return c.WindowInnerSize(label)
}

func (c *fakeWindowController) WindowInnerPosition(label string) (int, int, error) {
	w, ok := c.wins[label]
	if !ok {
		return 0, 0, fmt.Errorf("not found")
	}
	return w.x, w.y, nil
}

func (c *fakeWindowController) WindowOuterPosition(label string) (int, int, error) {
	return c.WindowInnerPosition(label)
}

func (c *fakeWindowController) WindowScaleFactor(string) (float64, error) { return 2.0, nil }

func (c *fakeWindowController) MinimizeWindow(label string) error {
	c.wins[label].minimized = true
	return nil
}
func (c *fakeWindowController) UnminimizeWindow(label string) error {
	c.wins[label].minimized = false
	return nil
}
func (c *fakeWindowController) MaximizeWindow(label string) error {
	c.wins[label].maximized = true
	return nil
}
func (c *fakeWindowController) UnmaximizeWindow(label string) error {
	c.wins[label].maximized = false
	return nil
}
func (c *fakeWindowController) IsWindowMaximized(label string) (bool, error) {
	return c.wins[label].maximized, nil
}
func (c *fakeWindowController) IsWindowMinimized(label string) (bool, error) {
	return c.wins[label].minimized, nil
}
func (c *fakeWindowController) IsWindowFullscreen(label string) (bool, error) {
	return c.wins[label].fullscreen, nil
}
func (c *fakeWindowController) SetWindowFullscreen(label string, fs bool) error {
	c.wins[label].fullscreen = fs
	return nil
}
func (c *fakeWindowController) IsWindowFocused(string) (bool, error)    { return true, nil }
func (c *fakeWindowController) CenterWindow(string) error               { return nil }
func (c *fakeWindowController) SetWindowResizable(string, bool) error   { return nil }
func (c *fakeWindowController) SetWindowMinSize(string, int, int) error { return nil }
func (c *fakeWindowController) IsWindowDecorated(label string) (bool, error) {
	return c.wins[label].decorated, nil
}
func (c *fakeWindowController) SetWindowDecorated(label string, dec bool) error {
	c.wins[label].decorated = dec
	return nil
}

func TestWindowStateAtomicSaveRestoreAndIPC(t *testing.T) {
	tmpDir := t.TempDir()
	ctrl := newFakeWindowController()
	ctrl.wins["main"] = &fakeWin{
		width:      1440,
		height:     900,
		x:          120,
		y:          80,
		maximized:  true,
		visible:    true,
		decorated:  false,
		fullscreen: true,
	}
	ctrl.wins["settings"] = &fakeWin{
		width:     600,
		height:    480,
		x:         300,
		y:         200,
		visible:   false,
		decorated: true,
	}

	p := New(
		WithDir(tmpDir),
		WithFilename("custom-state.json"),
		WithWindowController(ctrl),
	)
	router := ipc.NewRouter()
	if err := p.RegisterOnRouter(router); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	invoke := func(ctx context.Context, cmd string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		resp := router.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		return resp.Data
	}

	if fname := invoke(context.Background(), CmdFilename, nil).(string); fname != "custom-state.json" {
		t.Fatalf("filename = %q", fname)
	}

	// Save all windows.
	invoke(context.Background(), CmdSaveWindowState, map[string]any{"flags": uint32(FlagAll)})

	stateFile := filepath.Join(tmpDir, "custom-state.json")
	rawBytes, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatalf("read persisted state file: %v", err)
	}
	var persisted map[string]WindowState
	if err := json.Unmarshal(rawBytes, &persisted); err != nil {
		t.Fatalf("unmarshal persisted state: %v", err)
	}
	if persisted["main"].Width != 1440 || persisted["main"].X != 120 || !persisted["main"].Maximized || !persisted["main"].Fullscreen || persisted["main"].Decorated {
		t.Fatalf("unexpected persisted main state: %+v", persisted["main"])
	}

	// Simulate fresh process restart with new plugin instance reading from disk.
	ctrl2 := newFakeWindowController()
	ctrl2.wins["main"] = &fakeWin{width: 800, height: 600, x: 0, y: 0, visible: false, decorated: true}
	ctrl2.wins["settings"] = &fakeWin{width: 400, height: 300, x: 10, y: 10, visible: true, decorated: false}

	p2 := New(
		WithDir(tmpDir),
		WithFilename("custom-state.json"),
		WithWindowController(ctrl2),
	)
	router2 := ipc.NewRouter()
	if err := p2.RegisterOnRouter(router2); err != nil {
		t.Fatal(err)
	}

	invoke2 := func(ctx context.Context, cmd string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		resp := router2.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		return resp.Data
	}

	// Restore only SIZE + POSITION on settings.
	invoke2(context.Background(), CmdRestoreState, map[string]any{
		"label": "settings",
		"flags": uint32(FlagSize | FlagPosition),
	})
	s := ctrl2.wins["settings"]
	if s.width != 600 || s.height != 480 || s.x != 300 || s.y != 200 || !s.visible {
		t.Fatalf("unexpected partial restore for settings: %+v", s)
	}

	// Restore current window ("main" from context) with FlagAll.
	ctxMain := ipc.WithWindowLabel(context.Background(), "main")
	invoke2(ctxMain, CmdRestoreStateCurrent, map[string]any{"flags": uint32(FlagAll)})
	m := ctrl2.wins["main"]
	if m.width != 1440 || m.height != 900 || m.x != 120 || m.y != 80 || !m.maximized || !m.visible || m.decorated || !m.fullscreen {
		t.Fatalf("unexpected full restore for main: %+v", m)
	}
}
