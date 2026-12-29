//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri/event"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestDesktopEmitTo(t *testing.T) {
	guitest.Headless(t, "in-memory Tauri event registry")
	for _, src := range []gourirt.EventSource{nil, traySetupApp{}} {
		if gourirt.EmitTo(src, "main", "picked", true) == nil {
			t.Fatal("missing application")
		}
	}
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		w := d.handle.GetWindow("main")
		app := traySetupApp{handle: d.handle}
		var seen []string
		record := func(label string) func(event.Event) {
			return func(e event.Event) {
				if e.Payload() != `"first"` {
					d.t.Errorf("payload %s", e.Payload())
				}
				seen = append(seen, label)
			}
		}
		if _, err := d.handle.Listen("picked", record("app")); err != nil {
			d.t.Fatal(err)
		}
		if _, err := d.handle.ListenAny("picked", record("any")); err != nil {
			d.t.Fatal(err)
		}
		if _, err := w.Listen("picked", record("window")); err != nil {
			d.t.Fatal(err)
		}
		check := func(err error, want ...string) {
			d.t.Helper()
			slices.Sort(seen)
			if err != nil || !slices.Equal(seen, want) {
				d.t.Errorf("received %v, want %v, error %v", seen, want, err)
			}
			seen = nil
		}
		check(gourirt.EmitTo(app, "main", "picked", "first"), "any", "window")
		for _, label := range []string{"", "*", "other", " main "} {
			check(gourirt.EmitTo(app, label, "picked", "first"), "any")
		}
		check(gourirt.EmitTo(w, gourirt.EventTarget{Kind: gourirt.TargetAny}, "picked", "first"), "any", "app", "window")
		check(gourirt.EmitTo(w, gourirt.EventTarget{Kind: gourirt.TargetApp}, "picked", "first"), "any", "app")
		check(gourirt.EmitTo(app, gourirt.EventTarget{Kind: gourirt.TargetWebview, Label: "main"}, "picked", "first"), "any")
		if gourirt.EmitTo(app, "main", "bad event", nil) == nil || gourirt.EmitTo(w, gourirt.EventTarget{}, "picked", nil) == nil || len(seen) != 0 {
			d.t.Error("invalid target or event was accepted")
		}
	})
}
