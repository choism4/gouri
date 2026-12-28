//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginpositioner

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// positions are the answers of the Rust code to the cases below.
//
//go:embed testdata/positions.txt
var positions string

type desktop struct {
	screens []tauri.Monitor // the first one is the current one
	size    dpi.PhysicalSize
	moved   dpi.Position
}

func (d *desktop) CurrentMonitor() (*tauri.Monitor, error) {
	if len(d.screens) == 0 {
		return nil, nil
	}
	return &d.screens[0], nil
}

func (d *desktop) MonitorFromPoint(x, y float64) (*tauri.Monitor, error) {
	for _, m := range d.screens {
		left, top := float64(m.Position.X), float64(m.Position.Y)
		if x >= left && y >= top && x < left+float64(m.Size.Width) && y < top+float64(m.Size.Height) {
			return &m, nil
		}
	}
	return nil, nil
}

func (d *desktop) OuterSize() (dpi.PhysicalSize, error) { return d.size, nil }

func (d *desktop) SetPosition(p dpi.Position) error { d.moved = p; return nil }

func TestPositionsOfUpstream(t *testing.T) {
	screen := func(x, y int32, width, height uint32) tauri.Monitor {
		return tauri.Monitor{Position: dpi.PhysicalPosition{X: x, Y: y}, Size: dpi.PhysicalSize{Width: width, Height: height}}
	}
	main := screen(0, 0, 1920, 1080)
	screens := [][]tauri.Monitor{{main}, {screen(-1280, -200, 1280, 1023), main}, {screen(1920, 300, 2561, 1441), main}, {}}
	icon := func(x, y, width, height float64) *trayRect {
		return &trayRect{PhysicalPosition{x, y}, PhysicalSize{width, height}}
	}
	icons := []*trayRect{nil, icon(1700, 0, 24, 24), icon(1880.9, 1040, 33.7, 40), icon(2, 1050.5, 25, 30), icon(-700, -190, 21, 22), icon(4400, 1720, 24, 24), icon(-9000, 9000, 1, 1), icon(1e12, -1e12, 5, 5)}
	checked := 0
	for line := range strings.Lines(positions) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		var (
			goos        string
			s, i        int
			w           desktop
			constrained bool
			want        = strings.Fields(line)
		)
		if _, err := fmt.Sscanf(line, "%s %d %d %dx%d %t", &goos, &s, &i, &w.size.Width, &w.size.Height, &constrained); err != nil {
			t.Fatal(err)
		}
		w.screens = screens[s]
		for p, want := range want[5:] {
			at, err := calculatePosition(&w, icons[i], Position(p), goos)
			if err == nil && constrained && Position(p) >= TrayLeft {
				at, err = constrain(&w, icons[i], at)
			}
			got := fmt.Sprintf("%d,%d", at.X, at.Y)
			if err != nil {
				got = map[string]string{"Tray position not set": "unset", "No monitor found for the window": "none"}[err.Error()]
			}
			if got != want {
				t.Errorf("%s screens %d icon %d window %v constrained %t position %d = %s, want %s", goos, s, i, w.size, constrained, p, got, want)
			}
			checked++
		}
	}
	if checked != 8640 {
		t.Errorf("%d answers were compared", checked)
	}
}

func TestMoveWindow(t *testing.T) {
	w := &desktop{screens: []tauri.Monitor{{Size: dpi.PhysicalSize{Width: 1000, Height: 800}}}, size: dpi.PhysicalSize{Width: 200, Height: 100}}
	icon := &trayRect{PhysicalPosition{990, 780}, PhysicalSize{20, 20}}
	for _, c := range []struct {
		p           Position
		constrained bool
		want        dpi.PhysicalPosition
	}{
		{BottomRight, false, dpi.PhysicalPosition{X: 800, Y: 700}},
		{BottomRight, true, dpi.PhysicalPosition{X: 800, Y: 700}},
		{TrayLeft, false, dpi.PhysicalPosition{X: 990, Y: 680}},
		{TrayLeft, true, dpi.PhysicalPosition{X: 800, Y: 680}},
	} {
		if err := moveWindow(w, icon, c.p, c.constrained); err != nil || w.moved != dpi.Position(c.want) {
			t.Errorf("position %d constrained %t: %v, %v", c.p, c.constrained, w.moved, err)
		}
	}
	w.moved = nil
	if err := moveWindow(w, nil, TrayLeft, true); err == nil || w.moved != nil {
		t.Errorf("without a tray icon: %v, %v", w.moved, err)
	}
}

func TestCommands(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := &tauri.Context{}
	window := tauriutils.DefaultWindowConfig()
	c.Config.App.Windows = []tauriutils.WindowConfig{window}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(c)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	run := func() {
		if err := app.RunIteration(func(*tauri.AppHandle, tauri.RunEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	run() // makes the window
	view := app.WebviewWindows()["main"].Webview
	plugin := Init()
	call := func(command, args string) string {
		answer := make(chan ipc.InvokeResponse, 1)
		resolver := ipc.NewInvokeResolver(view, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { answer <- r }, command, 0, 1)
		if !plugin.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(view, command, ipc.NewInvokeBodyJSON([]byte(args)), nil), Resolver: resolver}) {
			t.Fatalf("%s is no command", command)
		}
		for {
			select {
			case r := <-answer:
				if r.IsErr {
					text, _ := json.Marshal(r.Err.Value)
					return string(text)
				}
				return string(r.Ok.JSON)
			default:
				run()
			}
		}
	}
	at := func() string {
		done := make(chan string, 1)
		go func() {
			p, err := view.Window().OuterPosition()
			done <- fmt.Sprintf("%d,%d %v", p.X, p.Y, err)
		}()
		for {
			select {
			case s := <-done:
				return s
			default:
				run()
			}
		}
	}
	// The screen of the fake has 1920 x 1080 pixels, its window 800 x 600.
	for _, c := range []struct{ command, args, answer, at string }{
		{"move_window", `{"position":3}`, "null", "1120,480 <nil>"},
		{"move_window", `{"position":13}`, `"Tray position not set"`, "1120,480 <nil>"},
		{"move_window", `{"position":15}`, "\"invalid args `position` for command `move_window`: invalid value: 15, expected one of: 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14\"", "1120,480 <nil>"},
		{"set_tray_icon_state", `{"position":{"x":1800,"y":1040},"size":3}`, "\"invalid args `size` for command `set_tray_icon_state`: invalid type: integer `3`, expected struct PhysicalSize\"", "1120,480 <nil>"},
		{"set_tray_icon_state", `{"position":{"x":1800,"y":1040},"size":{"width":24,"height":24}}`, "null", "1120,480 <nil>"},
		{"move_window", `{"position":13}`, "null", "1412,440 <nil>"},
		{"move_window_constrained", `{"position":13}`, "null", "1120,440 <nil>"},
	} {
		if got := call(c.command, c.args); got != c.answer {
			t.Errorf("%s %s = %s, want %s", c.command, c.args, got, c.answer)
		}
		if got := at(); got != c.at {
			t.Errorf("after %s %s the window is at %s, want %s", c.command, c.args, got, c.at)
		}
	}
}

// The texts are those of serde_repr 0.1.21 and serde_json.
func TestScreenPositionWithoutTray(t *testing.T) {
	var p screenPosition
	if err := p.UnmarshalJSON([]byte("8")); err != nil || Position(p) != Center {
		t.Fatalf("center %v: %v", p, err)
	}
	for _, value := range []string{"9", "14", "15"} {
		err := p.UnmarshalJSON([]byte(value))
		if err == nil || err.Error() != "invalid value: "+value+", expected one of: 0, 1, 2, 3, 4, 5, 6, 7, 8" {
			t.Errorf("position %s: %v", value, err)
		}
	}
	plugin := InitWithTrayIcon(false)
	for _, cmd := range []string{"set_tray_icon_state", "move_window_constrained"} {
		if plugin.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(nil, cmd, ipc.NewInvokeBodyJSON([]byte(`{}`)), nil)}) {
			t.Errorf("registered %s without tray-icon", cmd)
		}
	}
}

func TestPositionFromPage(t *testing.T) {
	for text, want := range map[string]string{
		"14":        "",
		"15":        "invalid value: 15, expected one of: 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14",
		"-1":        "invalid value: integer `-1`, expected u16",
		"70000":     "invalid value: integer `70000`, expected u16",
		"1.5":       "invalid type: floating point `1.5`, expected u16",
		`"TopLeft"`: `invalid type: string "TopLeft", expected u16`,
		"null":      "invalid type: null, expected u16",
		"true":      "invalid type: boolean `true`, expected u16",
		"[]":        "invalid type: sequence, expected u16",
		"{}":        "invalid type: map, expected u16",
	} {
		var p Position
		got := ""
		if err := p.UnmarshalJSON(json.RawMessage(text)); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}
