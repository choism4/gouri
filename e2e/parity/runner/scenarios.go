package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// scenario is one row of the report. do must not branch on the runtime under
// test; it may branch on the OS.
type scenario struct {
	name  string
	title string
	// windows replaces app.windows; nil keeps the centred default.
	windows []map[string]any
	args    []string // of the command line
	// setup changes the machine before the app starts, for each run and for
	// blocked. What it changes it leaves to undo. A constraint it returns blocks
	// the scenario.
	setup func(*hands, *undo) error
	// blocked returns a constraint if this machine cannot perform the scenario.
	// It is asked once, of a separate Tauri process: only Tauri decides what the
	// machine can do, so a Gouri failure is always a finding.
	blocked func(*run) error
	do      func(*run)
}

// constraint is a property of the machine that rules a scenario out. Any other
// error is a failure of the harness or of the reference app.
type constraint struct{ text string }

func (c constraint) Error() string { return c.text }

// mac and win follow the OS the traces come from; `report -os` can differ from
// the machine it runs on.
var mac, win = runtime.GOOS == "darwin", runtime.GOOS == "windows"

func mainWindow(extra map[string]any) map[string]any {
	w := map[string]any{"label": "main", "title": "Parity App", "width": 900, "height": 640, "resizable": true, "center": true}
	for k, v := range extra {
		if v == nil {
			delete(w, k)
		} else {
			w[k] = v
		}
	}
	return w
}

// The macOS 26 runners report a work area of (0,31) 1024x677.
// AppKit clamps y=30 to 31 and a 900x640 window stops at (124,67)
// on both runtimes. Leave room for the complete gesture, including
// the title bar. Keep the same handle and distance on both systems.
func startPosition() []int {
	if mac {
		return []int{60, 40}
	}
	return []int{60, 30}
}

func dragWindows() []map[string]any {
	if !mac {
		return nil
	}
	return []map[string]any{mainWindow(map[string]any{"width": 820, "height": 570})}
}

// configured are the windows the app opens at launch.
func (s *scenario) configured() []map[string]any {
	if s.windows == nil {
		return []map[string]any{mainWindow(nil)}
	}
	return s.windows
}

func (s *scenario) config() string {
	data, _ := json.Marshal(s.configured())
	return string(data)
}

// activate clicks an empty part of the page, as a user would, so later input
// goes to the app. What the first click does is itself recorded.
//
// The window is first put at a fixed place through the JS API, so a different
// default position is one difference (in "launch" and "place"), not one in
// every coordinate that follows.
func (r *run) activate() {
	r.step("place", r.windowCall("main", "setPosition", map[string]any{"logicalPosition": startPosition()}))
	r.step("activate", func() error {
		p, err := r.at("main", point{740, 500})
		if err != nil {
			return err
		}
		return r.clickAt(p, 1)
	})
}

func (r *run) hover(selector string) func() error {
	return func() error {
		p, err := r.element("main", selector)
		if err != nil {
			return err
		}
		// Two moves: an engine updates the cursor on movement, not on arrival.
		if err := r.in.Move(p.X-3, p.Y); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		return r.in.Move(p.X, p.Y)
	}
}

func (r *run) edge(pick func(rect) point) func() (point, error) {
	return func() (point, error) {
		w, err := r.window("main")
		if err != nil {
			return point{}, err
		}
		return pick(w.Frame), nil
	}
}

// grip is how far outside the visible frame the resize handle is.
func grip() float64 {
	if win {
		return 3 // the invisible resize border starts at the visible edge
	}
	return 1
}

func scenarios() []scenario {
	list := []scenario{
		{name: "launch", title: "Launch with the default window options",
			windows: []map[string]any{mainWindow(map[string]any{"center": nil})},
			do:      func(r *run) {}},
		{name: "chrome", title: "Default window chrome, icon and cursor", do: func(r *run) {
			r.activate()
			r.step("hover-pointer", r.hover("#cursor-pointer"))
			r.step("hover-text", r.hover("#cursor-text"))
			r.step("hover-right-edge", func() error {
				w, err := r.window("main")
				if err != nil {
					return err
				}
				x, y := w.Frame.X+w.Frame.W+grip(), w.Frame.Y+w.Frame.H/2
				if err := r.in.Move(x, y-4); err != nil {
					return err
				}
				time.Sleep(100 * time.Millisecond)
				return r.in.Move(x, y)
			})
		}},
		{name: "accel-edit", title: "Edit accelerators (select all, copy, paste, undo)", do: func(r *run) {
			r.step("focus-field", r.click("main", "#text"))
			r.step("type", func() error { return r.in.Type("abc") })
			r.step("select-all", r.chord('a', osinput.Primary()))
			r.step("copy", r.chord('c', osinput.Primary()))
			r.step("caret-right", r.press1(osinput.KeyRight, 0))
			r.step("paste", r.chord('v', osinput.Primary()))
			r.step("undo", r.chord('z', osinput.Primary()))
		}},
		{name: "resize-edge", title: "Resize by dragging an edge and a corner", do: func(r *run) {
			r.activate()
			r.dragSteps("right", r.edge(func(f rect) point { return point{f.X + f.W + grip(), f.Y + f.H/2} }), -120, 0)
			r.dragSteps("corner", r.edge(func(f rect) point { return point{f.X + f.W, f.Y + f.H} }), 60, -80)
			r.dragSteps("left", r.edge(func(f rect) point { return point{f.X - grip(), f.Y + f.H/2} }), 70, 0)
		}},
		{name: "min-size", title: "Resizing below the configured minimum size",
			windows: []map[string]any{mainWindow(map[string]any{"minWidth": 700, "minHeight": 500})},
			do: func(r *run) {
				r.activate()
				r.dragSteps("right", r.edge(func(f rect) point { return point{f.X + f.W + grip(), f.Y + f.H/2} }), -400, 0)
			}},
		{name: "maximize", title: "Maximize and restore", do: func(r *run) {
			r.activate()
			r.step("api-maximize", r.click("main", "#btn-maximize"))
			r.step("api-restore", r.click("main", "#btn-maximize"))
			title := func() error {
				w, err := r.window("main")
				if err != nil {
					return err
				}
				return r.clickAt(point{w.Frame.X + w.Frame.W/2, w.Frame.Y + 14}, 2)
			}
			r.step("titlebar-maximize", title)
			r.step("titlebar-restore", title)
			if win {
				r.step("button-maximize", r.button("main", zoomButton))
				r.step("button-restore", r.button("main", zoomButton))
				r.step("button-maximize-again", r.button("main", zoomButton))
				r.step("unminimize-maximized", r.windowCall("main", "unminimize"))
			}
		}},
		{name: "os-fullscreen", title: "OS fullscreen in and out", do: func(r *run) {
			r.activate()
			r.step("api-enter", r.click("main", "#btn-os-fullscreen"))
			r.step("api-leave", r.click("main", "#btn-os-fullscreen"))
			if mac {
				r.step("button-enter", r.button("main", zoomButton))
				r.step("api-leave-again", r.click("main", "#btn-os-fullscreen"))
			}
		}},
		{name: "html-fullscreen", title: "HTML5 fullscreen in and out", do: func(r *run) {
			r.activate()
			r.step("supported", r.page("main", "fullscreenEnabled", nil))
			r.step("enter", r.click("main", "#btn-html-fullscreen"))
			r.step("escape", r.press1(osinput.KeyEscape, 0))
			r.step("click-after", r.click("main", "#btn-noop"))
		}},
		{name: "minimize", title: "Minimize and restore", do: func(r *run) {
			r.activate()
			r.step("api-minimize", r.click("main", "#btn-minimize"))
			r.step("api-unminimize", r.windowCall("main", "unminimize"))
			r.step("api-set-focus", r.windowCall("main", "setFocus"))
			r.step("button-minimize", r.button("main", minimizeButton))
			r.step("api-unminimize-again", r.windowCall("main", "unminimize"))
			r.step("api-set-focus-again", r.windowCall("main", "setFocus"))
			r.step("click-after", r.click("main", "#btn-noop"))
		}},
		{name: "focus", title: "Focus changes between windows and apps", do: func(r *run) {
			r.activate()
			// Below the second window wherever it opens: at the place asked for, or centred.
			corner := func() error {
				p, err := r.at("main", point{100, 590})
				if err != nil {
					return err
				}
				return r.clickAt(p, 1)
			}
			r.expect("main", "second")
			r.step("open-second", r.page("main", "open", map[string]any{"label": "second", "width": 420, "height": 420, "x": 30, "y": 60}))
			r.step("click-second", r.click("second", "#drop-zone"))
			r.step("click-main", corner)
			r.step("other-app", func() error {
				_, err := r.otherApp()
				return err
			})
			r.step("back-to-main", corner)
		}},
		{name: "second-window", title: "A second window: open, inspect, close", do: func(r *run) {
			r.activate()
			r.step("watch", r.page("main", "watchClose", map[string]any{"window": "second"}))
			r.expect("main", "second")
			r.step("open", r.click("main", "#btn-second"))
			r.expect("main")
			r.step("close-button", r.button("second", closeButton))
			r.step("click-main", r.click("main", "#btn-noop"))
		}},
		{name: "close-veto", title: "Closing with a close-requested veto", do: func(r *run) {
			r.activate()
			r.step("guard", r.page("main", "guardClose", map[string]any{"veto": true}))
			r.step("vetoed-button", r.button("main", closeButton))
			r.step("vetoed-api", r.click("main", "#btn-close"))
			r.step("unguard", r.page("main", "guardClose", map[string]any{"veto": false}))
			r.ends(0)
			r.step("allowed-button", r.button("main", closeButton))
		}},
		{name: "last-close", title: "Closing the last window and process exit", do: func(r *run) {
			r.activate()
			r.ends(0)
			r.step("close-button", r.button("main", closeButton))
		}},
		{name: "hidden-window", title: "A hidden pre-created window",
			windows: []map[string]any{mainWindow(nil), {"label": "hidden", "title": "Parity hidden", "width": 500, "height": 400, "resizable": true, "center": true, "visible": false}},
			do: func(r *run) {
				r.activate()
				r.step("show", r.windowCall("hidden", "show"))
				r.step("hide", r.windowCall("hidden", "hide"))
				r.expect("hidden")
				r.step("close-main", r.button("main", closeButton))
			}},
		{name: "drag-region", windows: dragWindows(), title: "Dragging and double-clicking a drag region", do: func(r *run) {
			r.activate()
			region := func() (point, error) { return r.element("main", "#drag-region") }
			r.dragSteps("drag", region, 70, 40)
			double := func() error {
				p, err := region()
				if err != nil {
					return err
				}
				return r.clickAt(p, 2)
			}
			r.step("double-click", double)
			r.step("double-click-again", double)
		}},
		{name: "file-drop", title: "Dropping a file from another app", do: fileDrop},
		{name: "tray", title: "Tray icon click and menu", blocked: noTray, do: tray},
		{name: "dpi", title: "Moving across a DPI change", blocked: noDPIChange, do: dpi},
		{name: "dpi-two-displays", title: "Moving a window between two displays with different scales",
			windows: []map[string]any{mainWindow(map[string]any{"width": 640, "height": 480})},
			blocked: noTwoDisplays, do: dpiTwoDisplays},
	}
	if mac {
		list = append(list,
			scenario{name: "menu-minimize", title: "Menu accelerator Cmd+M", do: accelerator('m', osinput.Meta, false)},
			scenario{name: "menu-hide", title: "Menu accelerator Cmd+H", do: accelerator('h', osinput.Meta, false)},
			scenario{name: "menu-fullscreen", title: "Menu accelerator Ctrl+Cmd+F", do: accelerator('f', osinput.Meta|osinput.Ctrl, false)},
			scenario{name: "menu-close", title: "Menu accelerator Cmd+W", do: accelerator('w', osinput.Meta, true)},
			scenario{name: "menu-quit", title: "Menu accelerator Cmd+Q", do: accelerator('q', osinput.Meta, true)},
		)
	}
	if win {
		list = append(list,
			scenario{name: "system-menu", title: "Alt+Space system menu", do: func(r *run) {
				r.activate()
				r.silentStep("open", r.press1(osinput.KeySpace, osinput.Alt))
				// The first Escape closes the menu, the second one leaves the menu loop.
				r.silentStep("escape", r.press1(osinput.KeyEscape, 0))
				r.step("escape-again", r.press1(osinput.KeyEscape, 0))
				r.step("click-after", r.click("main", "#btn-noop"))
			}},
			scenario{name: "alt-f4", title: "Alt+F4", do: func(r *run) {
				r.activate()
				r.ends(0)
				r.step("press", r.press1(osinput.KeyF4, osinput.Alt))
			}},
			scenario{name: "ctrl-w", title: "Ctrl+W (no menu, so nothing should close)", do: accelerator('w', osinput.Ctrl, false)},
		)
	}
	list = append(list,
		scenario{name: "key-reload", title: "Browser reload key (Cmd/Ctrl+R)", do: accelerator('r', osinput.Primary(), false)},
		scenario{name: "key-find", title: "Browser find key (Cmd/Ctrl+F)", do: accelerator('f', osinput.Primary(), false)},
		scenario{name: "storage", title: "Storage handoff from Tauri to Gouri", do: storageScenario},
	)
	list = append(list, stage6Scenarios()...)
	list = append(list, imeScenarios()...)
	list = append(list, nativeViewScenarios()...)
	list = append(list, scenario{name: "drag-command", windows: dragWindows(), title: "Moving the window from a mousedown command", do: dragCommand})
	if win {
		list = append(list, scenario{name: "menu-key", title: "Window menu shortcut with focus in WebView2", do: func(r *run) {
			r.activate()
			r.step("install", r.page("main", "pageMenu", nil))
			r.step("focus-field", r.click("main", "#text"))
			r.step("press", r.chord('k', osinput.Ctrl|osinput.Shift))
			r.step("press-again", r.chord('k', osinput.Ctrl|osinput.Shift))
		}})
	}
	list = append(list, scenario{name: "tray-setup", title: "Tray icon created in setup, click listeners and menu", blocked: checkTrayPoint, do: func(r *run) {
		r.activate()
		driveTray(r)
	}})
	return list
}

// dragCommand uses the handle position, displacement and input timing of
// Gate 4's TestDragRegionMovesWindow. Unlike drag-region the page starts the
// drag explicitly. Keep the press, travel and release in one step so the
// recorder never stops to query a window in the middle of the gesture.
func dragCommand(r *run) {
	r.activate()
	r.step("add-handle", r.page("main", "dragHandle", nil))
	r.step("drag", func() error {
		p, err := r.element("main", "#drag-handle")
		if err != nil {
			return err
		}
		if err := r.press(p); err != nil {
			return err
		}
		time.Sleep(200 * time.Millisecond) // 400 ms on the button including press.
		end := point{p.X + 80, p.Y + 60}
		if err := osinput.Path(r.in, osinput.Left, p.X, p.Y, end.X, end.Y, 20, 30*time.Millisecond); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
		return r.in.Up(osinput.Left, end.X, end.Y)
	})
}

// accelerator presses a shortcut twice; ends says that it ends the app.
func accelerator(ch rune, m osinput.Mod, ends bool) func(*run) {
	return func(r *run) {
		r.activate()
		if ends {
			r.ends(0)
		}
		r.step("press", r.chord(ch, m))
		r.step("press-again", r.chord(ch, m))
	}
}

func (r *run) droppedFile() string { return filepath.Join(r.app.opts.scratch, "dropped file.txt") }

// otherApp starts the Gate 4 drag source: a small native window of another
// process that takes focus when it opens. It returns where to press on it. The
// process ends with the run.
func (r *run) otherApp() (point, error) {
	file := r.droppedFile()
	if err := os.WriteFile(file, []byte("parity\n"), 0o644); err != nil {
		return point{}, err
	}
	cmd := exec.Command(r.app.opts.dragSource, "-file", file)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return point{}, err
	}
	if err := cmd.Start(); err != nil {
		return point{}, err
	}
	r.undo.push("the drag source", func() error {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil
	})
	first := make(chan point, 1)
	go func() {
		dec := json.NewDecoder(out)
		for {
			var m map[string]any
			if dec.Decode(&m) != nil {
				return
			}
			if m["x"] != nil && m["ended"] == nil {
				select {
				case first <- point{num(m["x"]), num(m["y"])}:
				default:
				}
			}
		}
	}()
	select {
	case p := <-first:
		time.Sleep(500 * time.Millisecond)
		return p, nil
	case <-time.After(15 * time.Second):
		return point{}, errors.New("the drag source window did not appear")
	}
}

func fileDrop(r *run) {
	r.activate()
	var from, target point
	r.step("source-opens", func() error {
		var err error
		if from, err = r.otherApp(); err != nil {
			return err
		}
		target, err = r.element("main", "#drop-zone")
		return err
	})
	// The page may use a file only after the person has given it.
	read := func(name string) {
		r.step(name, func() error {
			_, err := r.ask("files", "plugin", map[string]any{"name": "fs.readTextFile", "args": []any{r.droppedFile()}})
			return err
		})
	}
	read("read-before")
	outside := func() point { return point{from.X, from.Y - 40} }
	begin := func() error {
		if err := r.press(from); err != nil {
			return err
		}
		// Pass the drag threshold slowly first, or no drag session starts.
		near := point{from.X + 12, from.Y - 6}
		if err := osinput.Path(r.in, osinput.Left, from.X, from.Y, near.X, near.Y, 4, 30*time.Millisecond); err != nil {
			return err
		}
		return r.travel(near, target)
	}
	r.step("hover", begin)
	r.step("leave", func() error { return r.travel(target, outside()) })
	r.step("re-enter", func() error { return r.travel(outside(), target) })
	r.step("drop", func() error { return r.in.Up(osinput.Left, target.X, target.Y) })
	read("read-dropped")
	r.step("click-after", r.click("main", "#btn-noop"))
}

func noTray(r *run) error {
	if _, err := r.app.ask("main", "tray", map[string]any{"menuOnLeft": true}, 10*time.Second); err != nil {
		return fmt.Errorf("creating the tray icon failed on Tauri: %w", err)
	}
	return checkTrayPoint(r)
}

func checkTrayPoint(r *run) error {
	time.Sleep(time.Second)
	_, err := r.app.trayPoint()
	// Quit through the app, so its icon goes away with it.
	_, _ = r.app.ask("main", "win", map[string]any{"window": "main", "method": "destroy"}, time.Second)
	time.Sleep(time.Second)
	if err != nil {
		return constraint{"the runner gives the tray icon no clickable place: " + err.Error()}
	}
	return nil
}

func tray(r *run) {
	r.activate()
	r.step("create", r.page("main", "tray", map[string]any{"menuOnLeft": true}))
	driveTray(r)
}

func driveTray(r *run) {
	click := func(b osinput.Button) func() error {
		return func() error {
			p, err := r.revealTray()
			if err != nil {
				return err
			}
			if err := r.in.Move(p.X, p.Y); err != nil {
				return err
			}
			time.Sleep(300 * time.Millisecond)
			return r.in.Click(b, p.X, p.Y, 1)
		}
	}
	r.step("left-click", click(osinput.Left))
	r.step("choose-first", func() error {
		if err := r.in.Press(osinput.KeyDown, 0); err != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond)
		return r.in.Press(osinput.KeyReturn, 0)
	})
	r.step("right-click", click(osinput.Right))
	r.step("escape", r.press1(osinput.KeyEscape, 0))
	// A killed process leaves its icon behind until the pointer crosses it,
	// which would move the next run's icon.
	r.ends(0)
	r.step("quit", r.tell("main", "win", map[string]any{"window": "main", "method": "destroy"}))
}

// revealTray returns the point of the tray icon. Windows puts new icons in the
// overflow flyout and reports the taskbar chevron as their place until it is open.
func (r *run) revealTray() (point, error) {
	p, err := r.app.trayPoint()
	if err != nil {
		return p, findingf("no tray icon: %v", err)
	}
	if !win {
		return p, nil
	}
	const taskbar = 720 // top of the taskbar on the 1024x768 runner desktop
	if p.Y < taskbar {
		return p, nil
	}
	if err := r.clickAt(p, 1); err != nil {
		return p, err
	}
	time.Sleep(1200 * time.Millisecond)
	q, err := r.app.trayPoint()
	if err != nil {
		return q, findingf("no tray icon: %v", err)
	}
	if q.Y >= taskbar {
		return q, findingf("the overflow flyout did not show the tray icon")
	}
	return q, nil
}

func dpi(r *run) {
	r.activate()
	r.step("scale-up", func() error { return r.scaleUp(changeScale) })
	r.step("scale-back", r.undo.pop)
}

// scaleUp changes the display scale and registers its restoration, also when
// the change itself reports an error: it may have taken effect.
func (r *run) scaleUp(change func() (func() error, error)) error {
	restore, err := change()
	if restore != nil {
		r.undo.push("the display scale", restore)
	}
	if err != nil {
		return err
	}
	return r.toMainDisplay()
}

func noDPIChange(r *run) error {
	if err := r.scaleUp(changeScale); err != nil {
		return err
	}
	if err := r.undo.pop(); err != nil {
		return err
	}
	time.Sleep(2 * time.Second)
	return nil
}

type displayRect struct{ X, Y, W, H float64 }

func noTwoDisplays(_ *run) error {
	_, _, restore, err := addSecondDisplay()
	if restore != nil {
		_ = restore()
	}
	if err != nil {
		return err
	}
	time.Sleep(2 * time.Second)
	return nil
}

func (r *run) dragTitleTo(name string, edgeX, targetX func() float64) {
	var end point
	r.step(name+"-held", func() error {
		w, err := r.window("main")
		if err != nil {
			return err
		}
		start := point{w.Frame.X + w.Frame.W/2, w.Frame.Y + 14}
		end = point{targetX(), start.Y}
		if err := r.press(start); err != nil {
			return err
		}
		dir := 1.0
		if end.X < start.X {
			dir = -1.0
		}
		// Small first move + pause lets AppKit enter its drag loop cleanly so
		// the first move event lands at a repeatable offset.
		first := start.X + dir*20
		if err := r.in.Drag(osinput.Left, first, start.Y); err != nil {
			return err
		}
		time.Sleep(250 * time.Millisecond)
		// Pause before and after crossing the display edge so both bursts'
		// boundary move events settle deterministically around scale-change.
		edge := edgeX()
		beforeEdge := edge - dir*100
		afterEdge := edge + dir*100
		if (dir > 0 && first < beforeEdge && afterEdge < end.X) || (dir < 0 && first > beforeEdge && afterEdge > end.X) {
			if err := osinput.Path(r.in, osinput.Left, first, start.Y, beforeEdge, start.Y, 12, 25*time.Millisecond); err != nil {
				return err
			}
			time.Sleep(250 * time.Millisecond)
			if err := r.in.Drag(osinput.Left, afterEdge, start.Y); err != nil {
				return err
			}
			time.Sleep(250 * time.Millisecond)
			if err := osinput.Path(r.in, osinput.Left, afterEdge, start.Y, end.X, end.Y, 12, 25*time.Millisecond); err != nil {
				return err
			}
			time.Sleep(150 * time.Millisecond)
			return nil
		}
		return osinput.Path(r.in, osinput.Left, first, start.Y, end.X, end.Y, 25, 25*time.Millisecond)
	})
	r.step(name+"-released", func() error { return r.in.Up(osinput.Left, end.X, end.Y) })
}

func dpiTwoDisplays(r *run) {
	r.step("place", r.windowCall("main", "setPosition", map[string]any{"logicalPosition": startPosition()}))
	r.step("activate", func() error {
		p, err := r.at("main", point{320, 200})
		if err != nil {
			return err
		}
		return r.clickAt(p, 1)
	})
	var realDisp, virtDisp displayRect
	r.step("add-display", func() error {
		var restore func() error
		var err error
		realDisp, virtDisp, restore, err = addSecondDisplay()
		if restore != nil {
			r.undo.push("the second display", restore)
		}
		return err
	})
	r.step("api-to-scale-2", func() error {
		return r.windowCall("main", "setPosition", map[string]any{"logicalPosition": []float64{virtDisp.X + 80, virtDisp.Y + 60}})()
	})
	r.step("api-to-scale-1", func() error {
		return r.windowCall("main", "setPosition", map[string]any{"logicalPosition": []float64{realDisp.X + 60, realDisp.Y + 40}})()
	})
	r.dragTitleTo("drag-to-scale-2", func() float64 { return virtDisp.X }, func() float64 { return virtDisp.X + virtDisp.W/2 })
	r.dragTitleTo("drag-to-scale-1", func() float64 { return virtDisp.X }, func() float64 { return realDisp.X + realDisp.W/2 })
	r.step("remove-display", r.undo.pop)
}
