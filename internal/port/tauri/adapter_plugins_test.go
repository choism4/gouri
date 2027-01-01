// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

func onPlugins(t *testing.T, test func(*desk, *glass, *ipc.Router)) {
	var r *ipc.Router
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		r = ipc.NewRouter()
		r.SetPolicy(ipc.AllowAll())
		o.WindowEvents = &desktopadapter.WindowEvents{Commands: r}
	}, func(d *desk, g *glass) { d.create("first"); test(d, g, r) })
}

func showOwn(pages ...*page) {
	for _, p := range pages {
		p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "gouri://localhost/")
	}
}

func invokePlugin(r *ipc.Router, name, args string) core.InvokeResponse {
	ctx := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "first"), "gouri://localhost")
	return r.Handle(ctx, core.InvokeRequest{ID: "17", Cmd: name, Args: json.RawMessage(args)})
}

// dom takes the DOM events that a page got since the last call, each as its name and payload.
func dom(p *page) (events []string) {
	for _, line := range p.log {
		rest, ok := strings.CutPrefix(line, `eval window.dispatchEvent(new CustomEvent("gouri://`)
		if name, data, _ := strings.Cut(strings.TrimSuffix(rest, ` }));`), `", { detail: `); ok {
			events = append(events, name+" "+data)
		} else {
			events = append(events, line)
		}
	}
	p.log = nil
	return events
}

// The page hears of its window as from the current backends, without any plugin.
func TestAdapterPageEvents(t *testing.T) {
	guitest.Headless(t, "events of memory windows")
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, c *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			c.AllowDrop = func(string, bool, bool) {} // the file scope, which comes with step 6
			return b, nil
		})
	}, func(d *desk, g *glass) {
		d.create("first")
		d.create("other")
		showOwn(g.pages[0], g.pages[1])
		size := dpi.PhysicalSize{Width: 30, Height: 20}
		drop := []string{"/nowhere/a b"}
		focus := func(on bool) {
			g.panes[0].event(tao.WindowEventFocused{Focused: on})
			for i, f := range g.focus["first"] { // On Windows the webview tells, and the runtime ignores the window.
				if f != nil && on == (i == 0) {
					f()
				}
			}
		}
		steps := []struct {
			do   func()
			want []string
		}{
			{func() { g.panes[0].size = size; g.panes[0].event(tao.WindowEventResized{Size: size}) }, []string{`tauri://resize {"width":30,"height":20}`}},
			{func() { g.panes[0].size = dpi.PhysicalSize{}; g.panes[0].event(tao.WindowEventResized{}) }, nil},
			{func() { g.panes[0].size.Width = 30; g.panes[0].event(tao.WindowEventResized{Size: g.panes[0].size}) }, nil},
			{func() { g.panes[0].event(tao.WindowEventMoved{Position: dpi.PhysicalPosition{X: -4, Y: 5}}) }, []string{`tauri://move {"x":-4,"y":5}`}},
			{func() { focus(true) }, []string{"tauri://focus true"}},
			{func() { focus(false) }, []string{"tauri://blur false"}},
			{func() { g.panes[0].event(tao.WindowEventScaleFactorChanged{ScaleFactor: 1.5, NewInnerSize: &size}) },
				[]string{`tauri://scale-change {"scaleFactor":1.5,"size":{"width":30,"height":20}}`}},
			{func() { g.panes[0].event(tao.WindowEventThemeChanged{Theme: tao.ThemeDark}) }, []string{`tauri://theme-changed "dark"`}},
			{func() { g.pages[0].attrs.DragDropHandler(wry.DragDropEnter{Paths: drop, Position: [2]int32{1, 2}}) },
				[]string{`tauri://drag-enter {"paths":["/nowhere/a b"],"position":{"x":1,"y":2}}`}},
			{func() { g.pages[0].attrs.DragDropHandler(wry.DragDropOver{Position: [2]int32{3, 4}}) },
				[]string{`tauri://drag-over {"position":{"x":3,"y":4}}`}},
			{func() { g.pages[0].attrs.DragDropHandler(wry.DragDropDrop{Paths: drop, Position: [2]int32{3, 4}}) },
				[]string{`tauri://drag-drop {"paths":["/nowhere/a b"],"position":{"x":3,"y":4}}`}},
			{func() { g.pages[0].attrs.DragDropHandler(wry.DragDropLeave{}) }, []string{"tauri://drag-leave null"}},
		}
		go func() {
			defer d.Quit()
			for i, s := range steps {
				_ = d.Call(func() { g.pages[0].log, g.pages[1].log = nil, nil; s.do() })
				_ = d.Call(func() {}) // the loop has handled the event before this
				_ = d.Call(func() {
					if got := dom(g.pages[0]); !slices.Equal(got, s.want) {
						d.t.Errorf("event %d: %q, want %q", i, got, s.want)
					}
					if got := dom(g.pages[1]); got != nil {
						d.t.Errorf("event %d in another window: %q", i, got)
					}
				})
			}
			_ = d.Call(func() { g.panes[0].event(tao.WindowEventCloseRequested{}) })
			for range 3 {
				_ = d.Call(func() {})
			}
			_ = d.Call(func() {
				if got := dom(g.pages[0]); !slices.Equal(got, []string{"tauri://close-requested null"}) {
					d.t.Errorf("the window that closes: %q", got)
				}
				if got := dom(g.pages[1]); !slices.Equal(got, []string{`tauri://destroyed {"label":"first"}`}) {
					d.t.Errorf("the other window: %q", got)
				}
			})
		}()
		d.run(nil)
	})
}

// A page that listens to its window in both ways gets one script for an event, as in Tauri: first the
// callback IDs, then the DOM. Each script costs time while the window changes. Go listeners come after
// both, so what they send to the page comes after the event.
func TestAdapterPageEventIsOneScript(t *testing.T) {
	guitest.Headless(t, "events of memory windows")
	onGlass(t, nil, func(d *desk, g *glass) {
		d.create("first")
		d.create("other")
		showOwn(g.pages[0], g.pages[1])
		for _, name := range []string{"tauri://resize", "tauri://move"} {
			for _, label := range []string{"first", "other"} { // the other page listens to this window too
				if _, err := d.handle.GetWebview(label).ListenJS(event.EventNameFromStatic(name), event.TargetOfWindow("first"), 7); err != nil {
					d.t.Fatal(err)
				}
			}
		}
		if _, err := d.handle.GetWindow("first").Listen("tauri://resize", func(event.Event) {
			_ = d.handle.GetWebview("first").Eval("from Go")
		}); err != nil {
			d.t.Fatal(err)
		}
		size := dpi.PhysicalSize{Width: 30, Height: 20}
		const ids, page = "window['_", `window.dispatchEvent(new CustomEvent("gouri://`
		go func() {
			defer d.Quit()
			for _, s := range []struct {
				name string
				do   func()
				want [2][]string // what the scripts of each page have, in this order
			}{
				{"resize", func() { g.panes[0].size = size; g.panes[0].event(tao.WindowEventResized{Size: size}) },
					[2][]string{{ids + "|" + page, "from Go"}, {ids}}},
				{"no size", func() { g.panes[0].size = dpi.PhysicalSize{}; g.panes[0].event(tao.WindowEventResized{}) },
					[2][]string{{ids, "from Go"}, {ids}}},
				{"move", func() { g.panes[0].event(tao.WindowEventMoved{}) }, [2][]string{{ids + "|" + page}, {ids}}},
				{"only the DOM", func() { g.panes[0].event(tao.WindowEventThemeChanged{Theme: tao.ThemeDark}) }, [2][]string{{page}, nil}},
			} {
				_ = d.Call(func() { g.pages[0].log, g.pages[1].log = nil, nil; s.do() })
				_ = d.Call(func() {}) // the loop has handled the event before this
				_ = d.Call(func() {
					for i, want := range s.want {
						got := g.pages[i].log
						ok := len(got) == len(want)
						for j := 0; ok && j < len(got); j++ {
							rest := got[j]
							for _, part := range []string{ids, page, "from Go"} {
								_, after, found := strings.Cut(rest, part)
								if ok = ok && found == strings.Contains(want[j], part); found {
									rest = after
								}
							}
						}
						if !ok {
							d.t.Errorf("%s, page %d: %q, want %q", s.name, i, got, want)
						}
					}
				})
			}
		}()
		d.run(nil)
	})
}

// A page of the window that takes no script keeps the event from nobody else. If it is the page of
// another window, the Go listeners do not get the event, as in Tauri.
func TestAdapterPageTakesNoScript(t *testing.T) {
	guitest.Headless(t, "events of memory windows")
	onGlass(t, nil, func(d *desk, g *glass) {
		labels := []string{"first", "other"}
		for _, label := range labels {
			d.create(label)
		}
		showOwn(g.pages[0], g.pages[1])
		for _, label := range labels {
			if _, err := d.handle.GetWebview(label).ListenJS(event.EventNameFromStatic("tauri://move"), event.TargetOfWindow("first"), 7); err != nil {
				d.t.Fatal(err)
			}
		}
		heard := 0
		if _, err := d.handle.GetWindow("first").Listen("tauri://move", func(event.Event) { heard++ }); err != nil {
			d.t.Fatal(err)
		}
		go func() {
			defer d.Quit()
			for i, want := range []int{1, 0} { // what the Go listener hears if this page takes none
				var stop func()
				_ = d.Call(func() {
					heard, g.pages[0].log, g.pages[1].log = 0, nil, nil
					stop = tauri.RefuseScripts(d.handle.GetWebview(labels[i]), errors.New("no script"))
					g.panes[0].event(tao.WindowEventMoved{})
				})
				_ = d.Call(func() {}) // the loop has handled the event before this
				_ = d.Call(func() {
					stop()
					if heard != want {
						d.t.Errorf("%s takes no script: the Go listener heard %d events, want %d", labels[i], heard, want)
					}
					if refused, other := g.pages[i].log, g.pages[1-i].log; len(refused) != 0 || len(other) != 1 {
						d.t.Errorf("%s takes no script: it got %q, the other page %q, want none and one", labels[i], refused, other)
					}
				})
			}
		}()
		d.run(nil)
	})
}

// Sending needs neither the loop nor the owner thread.
func TestAdapterEmitAnywhere(t *testing.T) {
	guitest.Headless(t, "events on the memory system before, during and after the loop")
	onGlass(t, nil, func(d *desk, g *glass) {
		if err := errors.Join(d.Emit("early", nil), d.EmitTo("*", "early", nil)); err != nil {
			d.t.Error("without windows:", err)
		}
		if err := d.EmitTo("first", "early", nil); err == nil || err.Error() != `window "first" not found` {
			d.t.Error(err)
		}
		if err := d.Emit("", nil); err == nil {
			d.t.Error("sent an event without a name")
		}
		if err := d.Emit("bad", func() {}); err == nil {
			d.t.Error("sent a function")
		}
		d.create("first")
		showOwn(g.pages[0])
		heard := 0
		if _, err := d.handle.ListenAny("tick", func(event.Event) { heard++ }); err != nil {
			d.t.Fatal(err)
		}
		// The owner thread waits for the goroutine, so this ends only if sending does not wait for it.
		sent := make(chan error)
		go func() { sent <- errors.Join(d.Emit("tick", 1), d.EmitTo(" first ", "tick", 2)) }()
		if err := <-sent; err != nil {
			d.t.Error(err)
		}
		if err := d.EmitTo("missing", "tick", 3); err == nil || heard != 2 {
			d.t.Error("a window that does not exist:", err, heard)
		}
		go func() {
			defer d.Quit()
			_ = d.Call(func() {})
			_ = d.Call(func() {
				if got := dom(g.pages[0]); !slices.Equal(got, []string{"tick 1", "tick 2"}) {
					d.t.Errorf("%q", got)
				}
			})
		}()
		d.run(nil)
		if err := d.Emit("late", nil); err != nil {
			d.t.Error("after the end:", err)
		}
		if err := d.EmitTo("first", "late", nil); err == nil {
			d.t.Error("sent to a window that is gone")
		}
	})
}

// A page closes a window and opens another one with its label. The commands come from goroutines.
func TestAdapterPluginRecreate(t *testing.T) {
	guitest.Headless(t, "public window commands on memory windows")
	onPlugins(t, func(d *desk, g *glass, r *ipc.Router) {
		d.create("other")
		go func() {
			defer d.Quit()
			for range 3 {
				if res := invokePlugin(r, plugin.CmdWindowDestroy, `{"label":"other"}`); !res.OK {
					d.t.Error(res.Error)
				}
				if res := invokePlugin(r, plugin.CmdWindowCreate, `{"label":"other"}`); !res.OK {
					d.t.Error(res.Error)
				}
			}
			if res := invokePlugin(r, plugin.CmdWindowDestroy, `{"label":"nobody"}`); res.OK || !strings.Contains(res.Error, "ERR_NOT_FOUND") {
				d.t.Error(res)
			}
		}()
		d.run(nil)
		if len(g.panes) != 5 {
			d.t.Error(len(g.panes), "windows")
		}
	})
}

func TestAdapterPluginCommands(t *testing.T) {
	guitest.Headless(t, "public plugin commands on the memory system")
	onPlugins(t, func(d *desk, g *glass, r *ipc.Router) {
		check := func(cmd, args, want string) {
			res := invokePlugin(r, cmd, args)
			got, _ := json.Marshal(res.Data)
			if !res.OK || res.ID != "17" || string(got) != want {
				d.t.Errorf("%s: %s, %s", cmd, got, res.Error)
			}
		}
		g.scale = 2
		check(plugin.CmdWindowCreate, `{"label":"other","title":"second","width":90,"height":50}`, `{"label":"other"}`)
		showOwn(g.pages[0], g.pages[1])
		check(plugin.CmdWindowList, "{}", `["first","other"]`)
		check(plugin.CmdWindowGetAllWindows, "{}", `["first","other"]`)
		check(plugin.CmdWindowInnerSize, `{"label":"other"}`, `{"width":180,"height":100}`)
		check(plugin.CmdWindowSetTitle, `{"value":"one"}`, "null")
		check(plugin.CmdWindowTitle, "{}", `"one"`)
		check(plugin.CmdWindowTitle, `{"label":"other"}`, `"second"`)
		check(plugin.CmdWindowSetSize, `{"label":"other","value":{"Logical":{"width":73,"height":41}}}`, "null")
		check(plugin.CmdWindowInnerSize, `{"label":"other"}`, `{"width":146,"height":82}`)
		check(plugin.CmdWindowEmitTo, `{"target":"first","event":"a","payload":[1]}`, "null")
		check(plugin.CmdEventEmitTo, `{"target":{"kind":"Window","label":"other"},"event":"b"}`, "null")
		check(plugin.CmdEventEmit, `{"event":"c","payload":{"key":true}}`, "null")
		if res := invokePlugin(r, plugin.CmdEventEmitTo, `{"target":"missing","event":"x"}`); res.OK || !strings.Contains(res.Error, "ERR_NOT_FOUND") {
			d.t.Error(res)
		}
		for i, p := range g.pages {
			first := []string{`eval window.dispatchEvent(new CustomEvent("gouri://a", { detail: [1] }));`, `eval window.dispatchEvent(new CustomEvent("gouri://b", { detail: null }));`}[i]
			want := []string{first, `eval window.dispatchEvent(new CustomEvent("gouri://c", { detail: {"key":true} }));`}
			if !slices.Equal(p.log, want) {
				d.t.Errorf("page %d: %q", i, p.log)
			}
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterPluginSubscriptions(t *testing.T) {
	guitest.Headless(t, "page callbacks and a manager backed by the memory system")
	onPlugins(t, func(d *desk, g *glass, r *ipc.Router) {
		d.create("other")
		showOwn(g.pages[0], g.pages[1])
		v := d.handle.GetWebview("first")
		name := event.EventNameFromStatic("tick")
		id, err := v.ListenJS(name, event.TargetOfAny(), 13)
		if err != nil {
			d.t.Fatal(err)
		}
		p := g.pages[0]
		p.log = nil
		var seen []string
		_, err = d.handle.ListenAny("tick", func(ev event.Event) {
			seen = append(seen, ev.Payload())
			if ev.Payload() == "[]" {
				if e := d.EmitTo("other", "next", nil); e != nil {
					d.t.Error(e)
				}
			}
		})
		if err != nil {
			d.t.Fatal(err)
		}
		if e := d.Emit("tick", []string(nil)); e != nil {
			d.t.Error(e)
		}
		if len(p.log) != 2 || !strings.Contains(p.log[0], "gouri://tick") || !strings.Contains(p.log[1], fmt.Sprintf("payload: []}, [%d]", id)) {
			d.t.Errorf("delivery %q", p.log)
		}
		if q := g.pages[1].log; len(q) != 2 || !strings.Contains(q[0], "gouri://tick") || !strings.Contains(q[1], "gouri://next") {
			d.t.Errorf("nested %q", q)
		}
		p.attrs.OnPageLoadHandler(wry.PageLoadStarted, "https://example.org/next")
		p.log = nil
		if e := d.Emit("tick", 1); e != nil {
			d.t.Error(e)
		}
		if len(p.log) != 0 || !slices.Equal(seen, []string{"[]", "1"}) {
			d.t.Errorf("after navigation started: %q, %q", p.log, seen)
		}
		showOwn(p)
		if e := d.EmitTo("first", "name with spaces", nil); e != nil || len(p.log) != 1 || !strings.Contains(p.log[0], "gouri://name with spaces") {
			d.t.Error(e, p.log)
		}
		go func() {
			defer d.Quit()
			if e := d.EmitTo("first", "tick", 2); e != nil {
				d.t.Error(e)
			}
		}()
		d.run(nil)
		if !slices.Equal(seen, []string{"[]", "1", "2"}) {
			d.t.Error(seen)
		}
	})
}

// An event for one window does not reach the callback of a page that listens to another one, and a
// window that is being reported as destroyed cannot get one.
func TestAdapterEmitTarget(t *testing.T) {
	guitest.Headless(t, "targeted events on memory windows")
	var late error
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		d.hooks.OnDestroyed = func(label string) {
			if label == "other" {
				late = d.EmitTo("other", "tick", 3)
			}
		}
	}, func(d *desk, g *glass) {
		d.create("first")
		other := d.create("other")
		showOwn(g.pages[0], g.pages[1])
		if _, err := d.handle.GetWebview("other").ListenJS(event.EventNameFromStatic("tick"), event.TargetOfWindow("other"), 7); err != nil {
			d.t.Fatal(err)
		}
		g.pages[0].log, g.pages[1].log = nil, nil
		if err := errors.Join(d.EmitTo("first", "tick", 1), d.EmitTo("other", "tick", 2)); err != nil {
			d.t.Error(err)
		}
		if got := dom(g.pages[0]); !slices.Equal(got, []string{"tick 1"}) {
			d.t.Errorf("%q", got)
		}
		// The first event has no callback for this page. Tauri sends the empty list too.
		if got := dom(g.pages[1]); len(got) != 3 || !strings.Contains(got[0], "payload: 1}, []") || got[1] != "tick 2" || !strings.Contains(got[2], "payload: 2}, [") || strings.Contains(got[2], "[]") {
			d.t.Errorf("%q", got)
		}
		if err := other.Close(); err != nil || late == nil || late.Error() != `window "other" not found` {
			d.t.Error(err, late)
		}
		if got := dom(g.pages[1]); got != nil {
			d.t.Errorf("a window that has ended: %q", got)
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterPluginReopen(t *testing.T) {
	guitest.Headless(t, "memory windows sharing a label across two lifetimes")
	onPlugins(t, func(d *desk, g *glass, r *ipc.Router) {
		d.create("other")
		v := d.handle.GetWebview("other")
		name := event.EventNameFromStatic("progress")
		if _, err := v.ListenJS(name, event.TargetOfAny(), 45); err != nil {
			d.t.Fatal(err)
		}
		ctx, err := d.RequestContext("other")
		if err != nil {
			d.t.Fatal(err)
		}
		go func() {
			defer d.Quit()
			if res := invokePlugin(r, plugin.CmdWindowDestroy, `{"label":"other"}`); !res.OK || ctx.Err() == nil {
				d.t.Error("destroy did not cancel the request", res)
				return
			}
			d.create("other")
			if res := r.Handle(ctx, core.InvokeRequest{Cmd: plugin.CmdWindowSetTitle, Args: json.RawMessage(`{"value":"late"}`)}); res.OK {
				d.t.Error("accepted a canceled request")
			}
			_ = d.Call(func() { showOwn(g.pages[2]) })
			if err := d.EmitTo("other", "progress", 1); err != nil {
				d.t.Error(err)
			}
			if e := d.Call(func() {
				fresh := d.handle.GetWebview("other")
				p := g.pages[2]
				if len(p.log) != 1 || !strings.Contains(p.log[0], "gouri://progress") {
					d.t.Error("old callback on replacement", p.log)
				}
				if _, err := fresh.ListenJS(name, event.TargetOfAny(), 46); err != nil {
					d.t.Error(err)
				}
				if v.ClearDocumentListeners() {
					d.t.Error("stale cleanup")
				}
				p.log = nil
				if e := d.EmitTo("other", "progress", 2); e != nil || len(p.log) != 2 {
					d.t.Error("replacement subscription", e, p.log)
				}
			}); e != nil {
				d.t.Error(e)
			}
		}()
		d.run(nil)
	})
}

// Each public command does its own thing to the native window.
func TestAdapterPluginActions(t *testing.T) {
	guitest.Headless(t, "public window commands on a recorded window")
	onPlugins(t, func(d *desk, g *glass, r *ipc.Router) {
		window := d.handle.GetWindow("first")
		for _, c := range []struct{ cmd, args, data, calls string }{
			{"show", "", "null", "Show"},
			{"hide", "", "null", "Hide"},
			{"set_focus", "", "null", "SetFocus"},
			{"close", "", "null", "Close"},
			{"start_dragging", "", "null", "StartDragging"},
			{"minimize", "", "null", "Minimize"},
			{"unminimize", "", "null", "Unminimize"},
			{"maximize", "", "null", "Maximize"},
			{"unmaximize", "", "null", "Unmaximize"},
			{"center", "", "null", "Center"},
			{"toggle_maximize", "", "null", "IsMaximized Maximize"},
			{"title", "", `"recorded"`, "Title"},
			{"scale_factor", "", "2", "ScaleFactor"},
			{"inner_position", "", `{"x":1,"y":2}`, "InnerPosition"},
			{"outer_position", "", `{"x":3,"y":4}`, "OuterPosition"},
			{"inner_size", "", `{"width":5,"height":6}`, "InnerSize"},
			{"outer_size", "", `{"width":7,"height":8}`, "OuterSize"},
			{"set_position", `"value":{"Logical":{"x":-4,"y":5}}`, "null", "ScaleFactor SetPosition(dpi.PhysicalPosition{X:-8 Y:10})"},
			{"set_position", `"value":{"Physical":{"x":-4,"y":5}}`, "null", "SetPosition(dpi.PhysicalPosition{X:-4 Y:5})"},
			{"set_size", `"value":{"Physical":{"width":4,"height":5}}`, "null", "SetSize(dpi.PhysicalSize{Width:4 Height:5})"},
			{"set_min_size", `"value":{"Physical":{"width":4,"height":0}}`, "null", "SetMinSize(dpi.PhysicalSize{Width:4 Height:0})"},
			{"set_min_size", `"value":null`, "null", "SetMinSize(<nil><nil>)"},
			{"set_theme", `"value":"dark"`, "null", "SetTheme(dark)"},
			{"set_theme", `"value":null`, "null", "SetTheme(nil)"},
			{"set_fullscreen", `"value":true`, "null", "SetFullscreen(true)"},
			{"set_resizable", `"value":false`, "null", "SetResizable(false)"},
			{"set_always_on_top", `"value":true`, "null", "SetAlwaysOnTop(true)"},
			{"set_decorations", `"value":false`, "null", "SetDecorations(false)"},
			{"set_maximizable", `"value":true`, "null", "SetMaximizable(true)"},
			{"set_minimizable", `"value":true`, "null", "SetMinimizable(true)"},
			{"set_closable", `"value":true`, "null", "SetClosable(true)"},
			{"set_enabled", `"value":true`, "null", "SetEnabled(true)"},
			{"set_focusable", `"value":true`, "null", "SetFocusable(true)"},
			{"set_always_on_bottom", `"value":true`, "null", "SetAlwaysOnBottom(true)"},
			{"set_ignore_cursor_events", `"value":true`, "null", "SetIgnoreCursorEvents(true)"},
			{"set_content_protected", `"value":true`, "null", "SetContentProtected(true)"},
			{"set_skip_taskbar", `"value":true`, "null", "SetSkipTaskbar(true)"},
			{"set_visible_on_all_workspaces", `"value":true`, "null", "SetVisibleOnAllWorkspaces(true)"},
			{"current_monitor", "", `{"name":null,"position":{"x":-9,"y":10},"size":{"width":11,"height":12},"workArea":{"position":{"x":13,"y":14},"size":{"width":15,"height":16}},"scaleFactor":1.5}`, "CurrentMonitor"},
		} {
			calls := tauri.RecordWindow(window, "")
			res := invokePlugin(r, "plugin:window|"+c.cmd, "{"+c.args+"}")
			data, _ := json.Marshal(res.Data)
			if got := strings.Join(calls(), " "); !res.OK || string(data) != c.data || got != c.calls {
				d.t.Errorf("%s {%s}: %s %s, calls %s", c.cmd, c.args, data, res.Error, got)
			}
		}
		flags := []string{"maximized", "minimized", "fullscreen", "focused", "visible", "decorated", "resizable", "enabled",
			"always_on_top", "maximizable", "minimizable", "closable"}
		for _, on := range flags {
			tauri.RecordWindow(window, on)
			for _, flag := range flags {
				if res := invokePlugin(r, "plugin:window|is_"+flag, "{}"); !res.OK || res.Data != (flag == on) {
					d.t.Errorf("is_%s of a window that is %s: %v %s", flag, on, res.Data, res.Error)
				}
			}
		}
		calls := tauri.RecordWindow(window, "maximized")
		invokePlugin(r, plugin.CmdWindowInternalToggleMaximize, "{}")
		if got := calls(); !slices.Equal(got, []string{"IsMaximized", "Unmaximize"}) {
			d.t.Error(got)
		}
		d.Quit()
		d.run(nil)
	})
}

type injectedEvents struct{ calls []string }

func (e *injectedEvents) Emit(name string, payload any) error { return e.EmitTo("*", name, payload) }
func (e *injectedEvents) EmitTo(label, name string, payload any) error {
	e.calls = append(e.calls, label+"/"+name)
	return nil
}

type injectedWindow struct {
	plugin.WindowController
	label string
	owner uint64
}

func (w *injectedWindow) SetWindowTitle(label, title string) error {
	w.label = label + "/" + title
	w.owner = goroutine()
	return nil
}

func TestAdapterPluginInjection(t *testing.T) {
	guitest.Headless(t, "custom plugin backends on a memory system")
	var r *ipc.Router
	var events injectedEvents
	var window injectedWindow
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		r = ipc.NewRouter()
		r.SetPolicy(ipc.AllowAll())
		events.calls = nil
		window.label = ""
		o.WindowEvents = &desktopadapter.WindowEvents{Commands: r, Window: []plugin.WindowOption{plugin.WithWindowPluginController(&window)}, Event: []plugin.EventOption{plugin.WithEventPluginEmitter(&events)}}
	}, func(d *desk, g *glass) {
		d.create("first")
		for cmd, data := range map[string]string{plugin.CmdWindowSetTitle: `{"title":"test"}`, plugin.CmdEventEmitTo: `{"label":"other","event":"custom"}`} {
			if res := invokePlugin(r, cmd, data); !res.OK {
				d.t.Error(res)
			}
		}
		if !slices.Equal(events.calls, []string{"other/custom"}) || window.label != "first/test" || len(g.pages[0].log) > 0 || g.panes[0].title == "test" {
			d.t.Error(events.calls, window.label, g.pages[0].log)
		}
		// They run where they are called, also while the owner thread is busy.
		called := make(chan uint64)
		go func() {
			invokePlugin(r, plugin.CmdWindowSetTitle, `{"title":"again"}`)
			called <- goroutine()
		}()
		if id := <-called; window.owner != id || window.label != "first/again" {
			d.t.Error("the function of the application moved to another goroutine")
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterPluginCloseDuringEmit(t *testing.T) {
	guitest.Headless(t, "the memory window closes inside a manager callback")
	onPlugins(t, func(d *desk, g *glass, r *ipc.Router) {
		doomed := d.create("other")
		showOwn(g.pages[0], g.pages[1])
		_, err := d.handle.ListenAny("finish", func(e event.Event) {
			if err := doomed.Close(); err != nil {
				d.t.Error(err)
			}
		})
		if err != nil {
			d.t.Fatal(err)
		}
		if err := d.EmitTo("*", "finish", nil); err != nil {
			d.t.Error(err)
		}
		if got := dom(g.pages[0]); !slices.Equal(got, []string{`finish null`, `tauri://destroyed {"label":"other"}`}) {
			d.t.Error(got)
		}
		if got := dom(g.pages[1]); !slices.Equal(got, []string{`finish null`}) {
			d.t.Error(got)
		}
		d.Quit()
		d.run(nil)
	})
}
