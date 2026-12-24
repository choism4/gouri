// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

func (f *fake) motion(v ID, x, y int32) {
	emit(f, v, "drag-motion", func(h func(x, y int32) bool) bool {
		if h(x, y) {
			f.t.Error("the motion was answered")
		}
		return false
	})
}

func (f *fake) data(v ID, info uint32, uris ...string) {
	d := f.make("selection")
	f.objects[d].uris = uris
	emit(f, v, "drag-data", func(h func(ID, uint32)) bool { h(d, info); return false })
	f.Unref(d)
}

func (f *fake) dragIn(v ID, uris ...string) { f.motion(v, 1, 2); f.data(v, 2, uris...) }

func (f *fake) leave(v ID) { emit(f, v, "drag-leave", func(h func()) bool { h(); return false }) }

func (f *fake) drop(v ID) (answered bool) {
	c := f.make("drag")
	emit(f, v, "drag-drop", func(h func(ID, int32, int32, uint32) bool) bool { return handled(&answered, h(c, 5, 6, 7)) })
	f.Unref(c)
	return answered
}

func TestDragAndDrop(t *testing.T) {
	for name, c := range map[string]struct {
		do    func(f *fake, v ID)
		want  string
		calls int
	}{
		"in and out":           {func(f *fake, v ID) { f.dragIn(v, "file:///a%20b", "file://host/c"); f.motion(v, 3, 4); f.leave(v) }, "enter [/a b host/c] [1 2]; over [3 4]; leave", 0},
		"drop":                 {func(f *fake, v ID) { f.dragIn(v, "file:///a"); f.leave(v); eq(f.t, "drop", f.drop(v), true) }, "enter [/a] [1 2]; drop [/a] [5 6]", 1},
		"drop without a leave": {func(f *fake, v ID) { f.dragIn(v, "file:///a"); eq(f.t, "drop", f.drop(v), false) }, "enter [/a] [1 2]", 0},
		"leave without data":   {func(f *fake, v ID) { f.motion(v, 1, 2); f.leave(v) }, "", 0},
		"drop after the leave": {func(f *fake, v ID) { f.dragIn(v, "file:///a"); f.leave(v); f.loop(); eq(f.t, "drop", f.drop(v), false) }, "enter [/a] [1 2]; leave", 0},
		"other data":           {func(f *fake, v ID) { f.motion(v, 1, 2); f.data(v, 1, "file:///a") }, "", 0},
		"twice in": {func(f *fake, v ID) {
			f.dragIn(v, "file:///a")
			f.leave(v)
			f.dragIn(v, "file:///b")
			f.loop()
			f.leave(v)
		}, "enter [/a] [1 2]; enter [/b] [1 2]; leave", 0},
		"two leaves":            {func(f *fake, v ID) { f.dragIn(v, "file:///a"); f.leave(v); f.leave(v) }, "enter [/a] [1 2]; leave", 0},
		"loop refuses the idle": {func(f *fake, v ID) { f.dragIn(v, "file:///a"); f.idleErr = errFake; f.leave(v); f.idleErr = nil }, "enter [/a] [1 2]", 0},
		"no files":              {func(f *fake, v ID) { f.dragIn(v); f.leave(v) }, "enter [] [1 2]; leave", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			var got []string
			w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
				a.DragDropHandler = func(e wry.DragDropEvent) bool {
					switch e := e.(type) {
					case wry.DragDropEnter:
						got = append(got, fmt.Sprint("enter ", e.Paths, " ", e.Position))
						if len(e.Paths) > 0 {
							e.Paths[0] = "changed by the application"
						}
					case wry.DragDropOver:
						got = append(got, fmt.Sprint("over ", e.Position))
					case wry.DragDropDrop:
						got = append(got, fmt.Sprint("drop ", e.Paths, " ", e.Position))
					case wry.DragDropLeave:
						got = append(got, "leave")
					}
					return true
				}
			})
			c.do(f, w.webview)
			f.loop()
			eq(t, "events", strings.Join(got, "; "), c.want)
			eq(t, "finished", f.count("drop finish true 7"), c.calls)
		})
	}
}

// Upstream quirk: a drag that has just left is reported although the web view was closed in between.
func TestDragLeaveAfterClose(t *testing.T) {
	f := newFake(t)
	leaves := 0
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.DragDropHandler = func(e wry.DragDropEvent) bool {
			if _, ok := e.(wry.DragDropLeave); ok {
				leaves++
			}
			return false
		}
	})
	f.dragIn(w.webview, "file:///a")
	f.leave(w.webview)
	ok(t, w.Close())
	f.loop()
	eq(t, "leaves", leaves, 1)
}

func TestSyntheticMouseEvents(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	v := w.webview
	send := func(pressed bool, e native.ButtonEvent) string {
		answered := false
		n := len(f.objects[v].scripts)
		emit(f, v, fmt.Sprint("button ", pressed), func(h func(native.ButtonEvent) bool) bool { return handled(&answered, h(e)) })
		scripts := f.objects[v].scripts[n:]
		if !answered || len(scripts) != 1 {
			return fmt.Sprint(answered, len(scripts))
		}
		fields := []string{capturedButtonAction(t, scripts[0])}
		for _, name := range []string{" button: ", "buttons: ", " x: ", " y: ", "detail: ", "ctrlKey: ", "shiftKey: ", "altKey: ", "metaKey: "} {
			fields = append(fields, regexp.MustCompile(name + "([^',]*)").FindStringSubmatch(scripts[0])[1])
		}
		if strings.Contains(scripts[0], "{x}") || strings.Contains(scripts[0], "_key}") {
			t.Error("a placeholder is left")
		}
		return strings.Join(fields, " ")
	}
	eq(t, "left button", send(true, native.ButtonEvent{Button: 1}), "false 0")
	eq(t, "back", send(true, native.ButtonEvent{Button: 8, X: 10, Y: 20}), "mousedown 3 8 10 20 1 false false false false")
	all := native.ShiftMask | native.ControlMask | native.Mod1Mask | native.SuperMask | native.Button1Mask | native.Button2Mask | native.Button3Mask
	eq(t, "forward", send(true, native.ButtonEvent{Button: 9, X: 10.5, Y: 20.25, State: all, ClickCount: ptr(uint32(2))}), "mousedown 4 31 10.5 20.25 2 true true true true")
	ok(t, w.Zoom(2))
	eq(t, "back up", send(false, native.ButtonEvent{Button: 8, X: 10, Y: 21, State: native.Button3Mask}), "mouseup 3 18 5 10.5 1 false false false false")
	f.objects[f.ViewSettings(v)].props["text only"] = "yes"
	eq(t, "text zoom", send(false, native.ButtonEvent{Button: 9, X: 10, Y: 21, State: native.Button2Mask}), "mouseup 4 4 10 21 1 false false false false")
	delete(f.objects[f.ViewSettings(v)].props, "text only")
	ok(t, w.Zoom(0))
	eq(t, "no zoom", send(false, native.ButtonEvent{Button: 9, X: 10, State: native.Button1Mask}), "mouseup 4 1 10 0 1 false false false false")

	for v, want := range map[float64]string{1e-7: "0.0000001", 1e21: "1000000000000000000000", math.Inf(1): "inf", math.Inf(-1): "-inf", -0.5: "-0.5"} {
		eq(t, "number", number(v), want)
	}
	eq(t, "not a number", number(math.NaN()), "NaN")
}

// Read the constructor in the captured JavaScript. The fake never executes it.
func capturedButtonAction(t *testing.T, script string) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^\s*const ev = new MouseEvent\('(mousedown|mouseup)', \{$`).FindStringSubmatch(script)
	if match == nil {
		t.Fatalf("missing mouse event constructor in %q", script)
	}
	return match[1]
}
