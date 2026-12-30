package tauripluginwindowstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestWindowStateJSONMatchesUpstreamSchema(t *testing.T) {
	s := WindowState{
		Width:      1024,
		Height:     768,
		X:          10,
		Y:          20,
		PrevX:      5,
		PrevY:      15,
		Maximized:  true,
		Visible:    true,
		Decorated:  false,
		Fullscreen: false,
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantKeys := []string{"width", "height", "x", "y", "prev_x", "prev_y", "maximized", "visible", "decorated", "fullscreen"}
	if len(m) != len(wantKeys) {
		t.Fatalf("got keys %v, want exactly %v", m, wantKeys)
	}
	for _, k := range wantKeys {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing key %q in %s", k, string(raw))
		}
	}
	if _, hasUnits := m["units"]; hasUnits {
		t.Fatalf("unexpected units field in %s", string(raw))
	}
}

func TestStateFlagsAndCommands(t *testing.T) {
	if _, ok := StateFlagsFromBits(uint32(FlagAll) | (1 << 6)); ok {
		t.Fatal("expected out-of-range bits to be rejected")
	}
	f, ok := StateFlagsFromBits(uint32(FlagSize | FlagPosition))
	if !ok || f != (FlagSize|FlagPosition) {
		t.Fatalf("unexpected flags: %v, ok=%v", f, ok)
	}
	if f0, ok := StateFlagsFromBits(0); !ok || f0 != 0 {
		t.Fatalf("expected 0 bits to be valid empty flags, got %v, ok=%v", f0, ok)
	}

	ps := &pluginState{stateFlags: FlagAll, filename: DefaultFilename}
	if got := filenameCmd(ps); got != ".window-state.json" {
		t.Fatalf("filenameCmd = %q", got)
	}
	bad := uint32(999)
	if _, err := getStateFlags(ps, &bad); err == nil || err.Error() != "Invalid state flags bits: 999" {
		t.Fatalf("getStateFlags(999) err = %v", err)
	}
	if got, err := getStateFlags(ps, nil); err != nil || got != FlagAll {
		t.Fatalf("getStateFlags(nil) = %v, %v", got, err)
	}
	// Preserve explicit empty StateFlags when passed to WithStateFlags(0).
	p := NewBuilder().WithStateFlags(0).WithFilename("custom.json").Build()
	if p.Name != "window-state" {
		t.Fatalf("plugin name = %q", p.Name)
	}
	var handled bool
	inv := ipc.Invoke{
		Message: ipc.NewInvokeMessage(nil, "unknown_cmd", ipc.InvokeBody{}, nil),
	}
	handled = p.ExtendAPI(inv)
	if handled {
		t.Fatal("expected unknown command to return false")
	}
}

func TestRestoreStateMissingWindowErrorText(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window := tauriutils.DefaultWindowConfig()
	window.Label = "main"
	ctx := &tauri.Context{}
	ctx.Config.App.Windows = []tauriutils.WindowConfig{window}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if err := app.RunIteration(func(*tauri.AppHandle, tauri.RunEvent) {}); err != nil { // makes the window
		t.Fatal(err)
	}
	restore := func(label string) error {
		ps := &pluginState{stateFlags: FlagAll, filename: DefaultFilename}
		return restoreStateCmd(app.Handle(), ps, &windowStateCache{states: map[string]WindowState{}}, &restoringWindowState{}, label, nil)
	}
	if err := restore("nope"); err == nil || err.Error() != "Couldn't find window with label: nope" {
		t.Errorf("a label without a window: %v", err)
	}
	if err := restore("main"); err != nil {
		t.Errorf("a label with a window: %v", err)
	}
}

func TestMonitorIntersects(t *testing.T) {
	m := tauri.Monitor{
		Position: dpi.PhysicalPosition{X: 0, Y: 0},
		Size:     dpi.PhysicalSize{Width: 1920, Height: 1080},
	}
	if !monitorIntersects(m, dpi.PhysicalPosition{X: -100, Y: -100}, dpi.PhysicalSize{Width: 200, Height: 200}) {
		t.Fatal("expected bottom-right corner inside monitor to intersect")
	}
	if monitorIntersects(m, dpi.PhysicalPosition{X: 1920, Y: 0}, dpi.PhysicalSize{Width: 100, Height: 100}) {
		t.Fatal("expected window starting at right edge (exclusive) not to intersect")
	}
	if monitorIntersects(m, dpi.PhysicalPosition{X: 2500, Y: 200}, dpi.PhysicalSize{Width: 400, Height: 300}) {
		t.Fatal("expected off-screen window not to intersect")
	}
}

func TestLoadSavedWindowStatesAndSaveFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DefaultFilename)
	sample := map[string]WindowState{
		"main": {Width: 800, Height: 600, X: 40, Y: 50, PrevX: 10, PrevY: 20, Visible: true, Decorated: true},
	}
	data, err := json.MarshalIndent(sample, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx := &tauri.Context{}
	ctx.Config.App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{
		IsDirectories: true, Directories: tauriutils.AppDirectoryOverrides{Config: &dir},
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	got, err := loadSavedWindowStates(app.Handle(), DefaultFilename)
	if err != nil || got["main"] != sample["main"] {
		t.Fatalf("load: %+v, %v", got, err)
	}
	next := got["main"]
	next.X = -125
	got["main"] = next
	ps := &pluginState{filename: DefaultFilename, stateFlags: FlagAll}
	if err := saveWindowState(app.Handle(), ps, &windowStateCache{states: got}, FlagAll); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]WindowState
	if err := json.Unmarshal(raw, &saved); err != nil || saved["main"] != next {
		t.Fatalf("saved state: %+v, %v", saved, err)
	}
}

// Upstream reads HashMap<String, WindowState> using serde_json::from_reader
// and falls back to an empty cache if any entry is malformed.
func TestStateFileUsesSerdeStructRules(t *testing.T) {
	dir := t.TempDir()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx := &tauri.Context{}
	ctx.Config.App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{
		IsDirectories: true, Directories: tauriutils.AppDirectoryOverrides{Config: &dir},
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	const state = `{"width":900,"height":650,"x":-25,"y":80,"prev_x":6,"prev_y":8,"maximized":false,"visible":true,"decorated":true,"fullscreen":false}`
	const seq = `[900,650,-25,80,6,8,false,true,true,false]`
	want := WindowState{Width: 900, Height: 650, X: -25, Y: 80, PrevX: 6, PrevY: 8, Visible: true, Decorated: true}
	for _, tc := range []struct {
		name, data string
		valid      bool
	}{
		{"named", `{"main":` + state + `}`, true},
		{"positional", `{"main":` + seq + `}`, true},
		{"unknown", `{"main":{"future":12,` + state[1:] + `}`, true},
		{"missing", `{"main":{"width":900,"x":5}}`, false},
		{"missing in another window", `{"main":` + state + `,"other":{}}`, false},
		{"duplicate", `{"main":{"width":3,` + state[1:] + `}`, false},
		{"null map", `null`, false},
		{"null window", `{"main":null}`, false},
		{"null field", `{"main":` + strings.Replace(state, "true", "null", 1) + `}`, false},
		{"incorrect case", `{"main":` + strings.Replace(state, "height", "Height", 1) + `}`, false},
		{"signed overflow", `{"main":` + strings.Replace(state, "-25", "2147483648", 1) + `}`, false},
		{"unsigned underflow", `{"main":` + strings.Replace(state, "900", "-1", 1) + `}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, DefaultFilename), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			states, err := loadSavedWindowStates(app.Handle(), DefaultFilename)
			if tc.valid {
				if err != nil || len(states) != 1 || states["main"] != want {
					t.Errorf("loaded %+v: %v", states, err)
				}
			} else if err == nil || states != nil {
				t.Errorf("invalid layout loaded as %+v: %v", states, err)
			}
		})
	}
}

func TestWindowStateFlagsByVersion(t *testing.T) {
	for _, tc := range []struct {
		version  string
		required bool
	}{
		{"2.0.0", true}, {"2.3.0", true}, {"2.4.0", false}, {"2.5.1", false}, {"", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			ps := &pluginState{api: apiForVersion(tc.version), stateFlags: FlagPosition}
			for _, cmd := range []string{"save_window_state", "restore_state"} {
				for _, raw := range []string{`{}`, `{"flags":null}`, `{"flags":0}`} {
					msg := ipc.NewInvokeMessage(nil, cmd, ipc.NewInvokeBodyJSON([]byte(raw)), nil)
					flags, invalid := ps.flagsArg(ipc.CommandItem{Name: cmd, Message: &msg})
					zero := strings.Contains(raw, ":0")
					if tc.required && !zero {
						fragment := "missing required key flags"
						if raw != "{}" {
							fragment = "invalid type: null, expected u32"
						}
						if invalid == nil || !strings.Contains(string(invalid.Value), fragment) {
							t.Fatalf("%s(%s): %v", cmd, raw, invalid)
						}
						continue
					}
					if invalid != nil {
						t.Fatalf("%s(%s): %v", cmd, raw, invalid)
					}
					want := FlagPosition
					if zero {
						want = 0
					}
					if f, err := getStateFlags(ps, flags); err != nil || f != want {
						t.Fatalf("%s(%s): %v, %v", cmd, raw, f, err)
					}
				}
			}
		})
	}
}

func TestRestorableBounds(t *testing.T) {
	outer := dpi.PhysicalSize{Width: 900, Height: 654}
	for _, tc := range []struct {
		inner, frame int32
		height       uint32
	}{
		{124, 70, 600}, {70, 70, 654}, {-120, -100, 654}, {-20, -74, 600}, {800, 0, 0},
	} {
		got := contentSize(outer, tc.inner, tc.frame)
		if got.Width != 900 || got.Height != tc.height {
			t.Fatalf("%v: %+v", tc, got)
		}
	}
	m := tauri.Monitor{Size: dpi.PhysicalSize{Width: 1280, Height: 900}}
	s := WindowState{Maximized: true, Width: 520, Height: 420, X: 1820, Y: 0, PrevX: 190, PrevY: 110}
	for _, tc := range []struct {
		version             string
		onScreen, offScreen int
	}{
		{"2.5.0", 0, 2}, {"2.5.1", 1, 0},
	} {
		for _, prevVisible := range []bool{true, false} {
			state := s
			want := tc.onScreen
			if !prevVisible {
				state.X, state.PrevX = s.PrevX, s.X
				want = tc.offScreen
			}
			calls := 0
			err := apiForVersion(tc.version).restorePosition(state, []tauri.Monitor{m, m}, func(p dpi.Position) error {
				calls++
				if p != (dpi.PhysicalPosition{X: state.PrevX, Y: state.PrevY}) {
					t.Fatalf("restored %+v", p)
				}
				return nil
			})
			if err != nil || calls != want {
				t.Fatalf("%s prevVisible=%t, calls=%d, err=%v", tc.version, prevVisible, calls, err)
			}
		}
	}
}

func TestWindowEventDuringStateRead(t *testing.T) {
	c := &windowStateCache{states: map[string]WindowState{"main": {X: 50, Y: 90, Width: 600, Height: 450}}}
	err := c.refresh("main", func(observed *WindowState) error {
		// A getter on a command goroutine is waiting for a UI thread
		// that has to finish a window event before it can answer.
		if !c.mu.TryLock() {
			t.Fatal("window callback would block behind its own getter")
		}
		event := c.states["main"]
		event.PrevX, event.PrevY = event.X, event.Y
		event.X, event.Y = 70, 120
		event.Width, event.Height = 740, 610
		c.states["main"] = event
		c.mu.Unlock()
		observed.X, observed.Y = 55, 100
		observed.Width, observed.Height = 650, 490
		observed.Visible = true
		return nil
	})
	want := WindowState{X: 70, Y: 120, PrevX: 50, PrevY: 90, Width: 740, Height: 610, Visible: true}
	if got := c.snapshot()["main"]; err != nil || got != want {
		t.Fatalf("after move and resize: %+v, %v", got, err)
	}
}

func TestWindowStatePathWithParentComponents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows resolves parent components before following a directory symlink")
	}
	config := t.TempDir()
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(child, filepath.Join(config, "redirect")); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx := &tauri.Context{}
	ctx.Config.App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{IsDirectories: true, Directories: tauriutils.AppDirectoryOverrides{Config: &config}}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	const name = "redirect/../layout.json"
	state := map[string]WindowState{"editor": {Width: 708, Height: 400, X: 141, Y: 45}}
	ps := &pluginState{filename: name, stateFlags: FlagAll}
	if err := saveWindowState(app.Handle(), ps, &windowStateCache{states: state}, FlagAll); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "layout.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{path, name} {
		got, err := loadSavedWindowStates(app.Handle(), filename)
		if err != nil || got["editor"] != state["editor"] {
			t.Errorf("load %q: %#v, %v", filename, got, err)
		}
	}
}
