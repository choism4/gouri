// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

var (
	update    = flag.Bool("update", false, "write testdata/scripts.json; see testdata/upstream/src/main.rs")
	reference = flag.String("reference", "", "the program built from testdata/upstream, to compare random scripts with")
	seed      = flag.Uint64("seed", 1000, "seed of the first random script")
	scripts   = flag.Int("scripts", 200, "how many random scripts")
)

// step is a name and arguments. testdata/upstream/src/main.rs explains them.
type step []any

func (s step) str(i int) string { v, _ := s[i].(string); return v }

func (s step) steps(i int) (out []step) {
	for _, v := range s[i].([]any) {
		out = append(out, step(v.([]any)))
	}
	return out
}

// outcome is what a step returned, and what was sent to AppKit meanwhile.
type outcome [2]any

// scriptRunner runs steps like the Rust program.
type scriptRunner struct {
	t       testing.TB
	b       *Backend
	trays   map[string]*trayicon.TrayIcon
	menus   map[string]muda.ContextMenu
	onEvent []step
	onOpen  []step
	log     func(line string)
	special func(s step) (out any, ok bool) // world, menus and the mouse
	nameOf  func(nsStatusItem id) any
}

func newScriptRunner(t testing.TB, b *Backend) *scriptRunner {
	r := &scriptRunner{t: t, b: b, trays: map[string]*trayicon.TrayIcon{}, menus: map[string]muda.ContextMenu{}}
	handle(t, func(e trayicon.TrayIconEvent) {
		line, err := json.Marshal(e)
		must(t, err)
		r.log("event " + string(line))
		steps := r.onEvent
		r.onEvent = nil
		r.nested(steps)
	})
	return r
}

func (r *scriptRunner) nested(steps []step) {
	for _, s := range steps {
		out, err := json.Marshal(r.run(s))
		must(r.t, err)
		r.log(fmt.Sprintf("  %s -> %s", s.str(0), out))
	}
}

func (r *scriptRunner) opened() {
	steps := r.onOpen
	r.onOpen = nil
	r.nested(steps)
}

func (r *scriptRunner) icon(v any) *trayicon.Icon {
	size, ok := v.([]any)
	if !ok {
		return nil
	}
	w, h := int(size[0].(float64)), int(size[1].(float64))
	rgba := make([]byte, w*h*4)
	for i := range rgba {
		rgba[i] = byte(i*37 + i/7)
	}
	icon, err := trayicon.IconFromRGBA(r.b, rgba, uint32(w), uint32(h))
	if err != nil {
		r.t.Fatal(err)
	}
	return &icon
}

func (r *scriptRunner) menu(v any) muda.ContextMenu {
	if name, ok := v.(string); ok {
		return r.menus[name]
	}
	return nil // not a typed nil
}

func text(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

func result(err error) any {
	var pngError trayicon.PngEncodingError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, trayicon.ErrBusy):
		return "busy"
	case errors.Is(err, trayicon.ErrClosed):
		return "closed"
	case errors.As(err, &pngError):
		return "png error"
	}
	return err.Error()
}

func (r *scriptRunner) run(s step) any {
	switch s.str(0) {
	case "on_event":
		r.onEvent = s.steps(1)
		return nil
	case "on_open":
		r.onOpen = s.steps(1)
		return nil
	case "tray":
		if r.trays[s.str(1)] != nil {
			return "exists"
		}
		a := s[2].(map[string]any)
		attrs := trayicon.TrayIconAttributes{Tooltip: text(a["tooltip"]), Title: text(a["title"]), Menu: r.menu(a["menu"]),
			Icon: r.icon(a["icon"]), IconIsTemplate: a["template"].(bool), MenuOnLeftClick: a["left"].(bool),
			MenuOnRightClick: a["right"].(bool)}
		t, err := trayicon.NewTrayIconWithID(r.b, trayicon.NewTrayIconId(s.str(1)), attrs)
		closeIcon(attrs.Icon)
		if err != nil {
			return result(err)
		}
		r.trays[s.str(1)] = t
		return nil
	}
	if out, ok := r.special(s); ok {
		return out
	}

	t := r.trays[s.str(1)]
	if t == nil {
		return "closed"
	}
	withIcon := func(fn func(icon *trayicon.Icon) error) any {
		icon := r.icon(s[2])
		defer closeIcon(icon)
		return result(fn(icon))
	}
	switch s.str(0) {
	case "icon":
		return withIcon(t.SetIcon)
	case "icon_as":
		return withIcon(func(icon *trayicon.Icon) error { return t.SetIconWithAsTemplate(icon, s[3].(bool)) })
	case "template":
		return result(t.SetIconAsTemplate(s[2].(bool)))
	case "menu":
		return result(t.SetMenu(r.menu(s[2])))
	case "tooltip":
		return result(t.SetTooltip(text(s[2])))
	case "title":
		return result(t.SetTitle(text(s[2])))
	case "visible":
		return result(t.SetVisible(s[2].(bool)))
	case "left":
		return result(t.SetShowMenuOnLeftClick(s[2].(bool)))
	case "right":
		return result(t.SetShowMenuOnRightClick(s[2].(bool)))
	case "show":
		return result(t.ShowMenu())
	case "rect":
		var out any
		var busy error
		// The method Rect does not tell a hidden tray icon from a busy one.
		if busy = t.WithPlatform(func(p trayicon.PlatformTrayIcon) {
			if rect, ok := p.Rect(); ok {
				out = rect
			}
		}); busy != nil {
			return result(busy)
		}
		return out
	case "item":
		if item := id(NSStatusItem(t)); item != 0 {
			return r.nameOf(item)
		}
		return nil
	case "close":
		delete(r.trays, s.str(1))
		t.Close()
		return nil
	}
	r.t.Fatalf("no step %v", s)
	return nil
}

func newFakeRunner(t testing.TB) (*scriptRunner, *fakeAppKit) {
	f := newFake(t)
	r := newScriptRunner(t, f.b)
	r.log = func(line string) { f.log = append(f.log, line) }
	r.nameOf = func(item id) any { return f.get(item, "name").name }
	f.open = r.opened
	r.special = func(s step) (any, bool) {
		switch s.str(0) {
		case "world":
			data, err := json.Marshal(s[1])
			must(t, err)
			must(t, json.Unmarshal(data, &f.world))
		case "new_menu":
			r.menus[s.str(1)] = f.menu(s.str(1))
		case "add_item":
			f.objects[r.menus[s.str(1)].(*fakeMenu).native].number++
		case "remove_item":
			if m := f.objects[r.menus[s.str(1)].(*fakeMenu).native]; m.number > 0 {
				m.number--
			}
		case "mouse", "track":
			tray := r.trays[s.str(1)]
			if tray == nil {
				return "closed", true
			}
			item := id(NSStatusItem(tray))
			if item == 0 {
				return "hidden", true
			}
			target := f.objects[f.objects[item].button].views[0]
			if s.str(0) == "track" {
				f.pool(func() { f.b.nativeUpdateTrackingAreas(target) })
			} else {
				f.mouse(target, sel(s.str(2)), int(s[3].(float64)))
			}
		default:
			return nil, false
		}
		return nil, true
	}
	return r, f
}

// normal is v without the ways in which two JSON encoders differ, and in which the logs have JSON.
func normal(t testing.TB, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	must(t, err)
	var decoded any
	must(t, json.Unmarshal(data, &decoded))
	var walk func(v any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
		case string:
			// An event, or the place that a nested step returned.
			at := strings.Index(v, "{\"")
			if at < 0 || !strings.HasPrefix(v, "event {") && !strings.Contains(v, " -> {") {
				return v
			}
			var inner any
			must(t, json.Unmarshal([]byte(v[at:]), &inner))
			out, err := json.Marshal(inner)
			must(t, err)
			return v[:at] + string(out)
		}
		return v
	}
	out, err := json.Marshal(walk(decoded))
	must(t, err)
	return string(out)
}

func runOnFake(t *testing.T, script []step, want []outcome) {
	r, f := newFakeRunner(t)
	done := func(i int, s step) {
		out := r.run(s)
		log := f.take()
		if log == nil {
			log = []string{}
		}
		if got, want := normal(t, outcome{out, log}), normal(t, want[i]); got != want {
			t.Fatalf("step %d, %v:\n  %s\nupstream:\n  %s", i, s, lines(got), lines(want))
		}
	}
	for i, s := range script {
		done(i, s)
	}
	left := slices.Sorted(maps.Keys(r.trays))
	for i, name := range left {
		done(len(script)+i, step{"close", name})
	}
	equal(t, "steps", len(want), len(script)+len(left))
	for _, m := range r.menus {
		m.Close()
	}
}

func lines(s string) string { return strings.ReplaceAll(s, `","`, "\",\n  \"") }

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	must(t, json.Unmarshal(data, v))
}

// attributes are those of a tray icon with everything.
func attributes(changes map[string]any) map[string]any {
	a := map[string]any{"icon": []int{2, 3}, "template": true, "title": "Title", "tooltip": "Tip", "menu": "m", "left": true, "right": true}
	for k, v := range changes {
		a[k] = v
	}
	return a
}

var mouseMethods = []string{"mouseDown:", "mouseUp:", "rightMouseDown:", "rightMouseUp:", "otherMouseDown:", "otherMouseUp:",
	"mouseEntered:", "mouseExited:", "mouseMoved:"}

// scriptInputs is one script for each group of functions, and some random ones.
func scriptInputs() (out [][]step) {
	menu := []step{{"new_menu", "m"}, {"add_item", "m"}, {"new_menu", "empty"}}
	add := func(steps ...step) { out = append(out, append(slices.Clone(menu), steps...)) }

	add(step{"tray", "t", attributes(nil)}, step{"rect", "t"}, step{"item", "t"}, step{"close", "t"}, step{"rect", "t"})
	add(step{"tray", "t", attributes(map[string]any{"icon": nil, "title": nil, "tooltip": nil, "menu": nil})}, step{"show", "t"})
	add(step{"tray", "t", attributes(map[string]any{"icon": []int{0, 0}})}, step{"tray", "t", attributes(nil)})
	add(step{"tray", "t", attributes(nil)}, step{"icon", "t", []int{5, 2}}, step{"visible", "t", false}, step{"visible", "t", false},
		step{"visible", "t", true}, step{"visible", "t", true}, step{"icon", "t", []int{0, 0}}, step{"icon", "t", nil},
		step{"template", "t", false}, step{"icon_as", "t", []int{1, 7}, true}, step{"template", "t", false},
		step{"icon_as", "t", []int{0, 0}, true}, step{"icon_as", "t", nil, true}, step{"icon", "t", []int{16, 16}},
		step{"visible", "t", false}, step{"visible", "t", true})
	// Everything that is set while the tray icon is hidden shows afterwards.
	add(step{"tray", "t", attributes(nil)}, step{"visible", "t", false}, step{"title", "t", "é\x00🎉\"\\"}, step{"tooltip", "t", ""},
		step{"icon", "t", []int{3, 3}}, step{"template", "t", false}, step{"menu", "t", nil}, step{"left", "t", false},
		step{"right", "t", false}, step{"rect", "t"}, step{"item", "t"}, step{"show", "t"}, step{"mouse", "t", "mouseDown:", 0},
		step{"visible", "t", true}, step{"mouse", "t", "mouseDown:", 0}, step{"visible", "t", false},
		step{"icon_as", "t", []int{0, 0}, true}, step{"visible", "t", true}, step{"icon", "t", []int{1, 1}}, step{"visible", "t", true})
	add(step{"tray", "t", attributes(nil)}, step{"title", "t", "a"}, step{"title", "t", nil}, step{"tooltip", "t", "a"},
		step{"world", map[string]any{"button": []float64{1, 2.5, 60.25, 24}}}, step{"tooltip", "t", nil})

	mouse := []step{{"tray", "t", attributes(nil)}, {"world", map[string]any{"window": []float64{-20.5, 700.25, 31.3, 24}, "scale": 1.5,
		"mouse": []float64{-3.75, 711.125}, "height": 900}}, {"rect", "t"}}
	for button := range 4 {
		for _, method := range mouseMethods {
			mouse = append(mouse, step{"mouse", "t", method, button})
		}
	}
	add(mouse...)

	// Which click opens the menu.
	for _, name := range []any{"m", "empty", nil} {
		clicks := []step{{"tray", "t", attributes(map[string]any{"menu": name, "left": false})}}
		for i := range 4 {
			clicks = append(clicks, step{"mouse", "t", "mouseDown:", 0}, step{"mouse", "t", "rightMouseDown:", 1},
				step{"left", "t", i&1 == 0}, step{"right", "t", i&2 == 0})
		}
		add(append(clicks, step{"show", "t"})...)
	}
	add(step{"tray", "t", attributes(nil)}, step{"track", "t"}, step{"track", "t"}, step{"track", "t"})

	// The tray icon changes or goes inside of an event, and while its menu is open.
	inside := []step{{"close", "t"}, {"visible", "t", false}, {"menu", "t", nil}, {"menu", "t", "empty"}, {"left", "t", false},
		{"title", "t", "x"}, {"icon", "t", nil}, {"show", "t"}, {"tray", "u", attributes(nil)}, {"rect", "t"}, {"item", "t"}}
	for _, s := range inside {
		for _, when := range []string{"on_event", "on_open"} {
			add(step{"tray", "t", attributes(nil)}, step{when, []step{s}}, step{"mouse", "t", "mouseDown:", 0},
				step{"mouse", "t", "mouseUp:", 0}, step{"rect", "t"})
		}
		add(step{"tray", "t", attributes(nil)}, step{"on_open", []step{s}}, step{"show", "t"}, step{"rect", "t"})
	}
	add(step{"tray", "t", attributes(nil)}, step{"on_event", []step{{"visible", "t", false}, {"visible", "t", true}, {"track", "t"}}},
		step{"mouse", "t", "rightMouseDown:", 1}, step{"mouse", "t", "rightMouseDown:", 1})

	for i := range uint64(8) {
		out = append(out, randomScript(rand.New(rand.NewPCG(i, 25)), 40))
	}
	return out
}

func randomScript(r *rand.Rand, n int) []step {
	pick := func(v ...any) any { return v[r.IntN(len(v))] }
	flip := func() bool { return r.IntN(2) == 0 }
	name := func() any { return pick("t", "u", "t") }
	icon := func() any {
		if r.IntN(6) == 0 {
			return pick(nil, []int{0, 0})
		}
		return []int{1 + r.IntN(20), 1 + r.IntN(20)}
	}
	menu := func() any { return pick("m", "n", "empty", nil) }
	str := func() any { return pick("", "a", "Größe", "🎉", nil) }
	tray := func() step {
		return step{"tray", name(), attributes(map[string]any{"icon": icon(), "template": flip(), "title": str(), "tooltip": str(),
			"menu": menu(), "left": flip(), "right": flip()})}
	}
	number := func() float64 { return float64(r.IntN(8000)-2000) / 4 }
	var any_ func(depth int) step
	some := func(depth int) (out []step) {
		for range 1 + r.IntN(3) {
			out = append(out, any_(depth+1))
		}
		return out
	}
	any_ = func(depth int) step {
		for {
			switch r.IntN(22) {
			case 0, 1:
				return tray()
			case 2:
				return step{"icon", name(), icon()}
			case 3:
				return step{"icon_as", name(), icon(), flip()}
			case 4:
				return step{"template", name(), flip()}
			case 5:
				return step{"menu", name(), menu()}
			case 6:
				return step{"tooltip", name(), str()}
			case 7:
				return step{"title", name(), str()}
			case 8, 9:
				return step{"visible", name(), r.IntN(3) > 0}
			case 10:
				return step{pick("left", "right"), name(), r.IntN(3) > 0}
			case 11:
				return step{"show", name()}
			case 12:
				return step{pick("rect", "item", "track"), name()}
			case 13:
				return step{"close", name()}
			case 14:
				return step{pick("add_item", "remove_item"), pick("m", "n")}
			case 15, 16:
				if depth < 2 {
					return step{pick("on_event", "on_open"), some(depth)}
				}
			case 17:
				return step{"world", map[string]any{"window": []float64{number(), number(), number() + 600, number() + 600},
					"button": []float64{number(), 0, number() + 600, 22}, "scale": pick(1.0, 2.0, 1.25),
					"mouse": []float64{number(), number()}, "height": r.IntN(3000)}}
			default:
				return step{"mouse", name(), mouseMethods[r.IntN(len(mouseMethods))], r.IntN(4)}
			}
		}
	}
	out := []step{{"new_menu", "m"}, {"add_item", "m"}, {"new_menu", "n"}, {"new_menu", "empty"}, tray()}
	for range n {
		out = append(out, any_(0))
	}
	return out
}

// TestScriptsMatchUpstream compares every message to AppKit with those of the published crate.
func TestScriptsMatchUpstream(t *testing.T) {
	const input = "testdata/scripts.json"
	if *update {
		var out strings.Builder
		for i, script := range scriptInputs() {
			line, err := json.Marshal(script)
			must(t, err)
			out.WriteString(map[bool]string{true: "[", false: ",\n"}[i == 0] + string(line))
		}
		must(t, os.WriteFile(input, []byte(out.String()+"]\n"), 0o644))
		t.Skip("now run testdata/upstream")
	}
	var scripts [][]step
	var want [][]outcome
	readJSON(t, input, &scripts)
	readJSON(t, "testdata/upstream_scripts.json", &want)
	generated, err := json.Marshal(scriptInputs())
	must(t, err)
	if recorded, err := json.Marshal(scripts); err != nil || normal(t, json.RawMessage(generated)) != normal(t, json.RawMessage(recorded)) {
		t.Error("testdata/scripts.json is not what scriptInputs makes; use -update")
	}
	equal(t, "scripts", len(want), len(scripts))
	for i, script := range scripts {
		t.Run(fmt.Sprint(i), func(t *testing.T) { runOnFake(t, script, want[i]) })
	}
}

// ask runs the Rust program.
func ask(t *testing.T, mode string, input, output any) {
	t.Helper()
	data, err := json.Marshal(input)
	must(t, err)
	cmd := exec.Command(*reference, mode)
	var stderr strings.Builder
	cmd.Stdin, cmd.Stderr = strings.NewReader(string(data)), &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", mode, err, stderr.String())
	}
	must(t, json.Unmarshal(out, output))
}

func TestRandomScriptsMatchUpstream(t *testing.T) {
	if *reference == "" {
		t.Skip("needs -reference")
	}
	var generated [][]step
	for i := range uint64(*scripts) {
		generated = append(generated, randomScript(rand.New(rand.NewPCG(*seed+i, 25)), 80))
	}
	var want [][]outcome
	ask(t, "scripts", generated, &want)
	// The Go side gets what a file would have in it.
	data, err := json.Marshal(generated)
	must(t, err)
	generated = nil
	must(t, json.Unmarshal(data, &generated))
	failed, busy := 0, 0
	for i, script := range generated {
		if !t.Run(fmt.Sprint(i), func(t *testing.T) { runOnFake(t, script, want[i]) }) {
			if failed++; failed == 5 {
				t.Fatal("and so on")
			}
		}
		busy += strings.Count(normal(t, want[i]), "busy")
	}
	t.Logf("%d scripts, %d conflicts", len(generated), busy)
}
