//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestDesktopEvents(t *testing.T) {
	guitest.Headless(t, "in-memory Tauri event registry")
	for _, src := range []any{nil, struct{}{}, traySetupApp{}, (*tauri.Window)(nil)} {
		if h, err := gourirt.EventsFor(src); h != nil || err == nil {
			t.Fatalf("accepted %T without a desktop handle", src)
		}
	}
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		get := func(src any) gourirt.Events {
			d.t.Helper()
			h, err := gourirt.EventsFor(src)
			if err != nil {
				d.t.Fatal(err)
			}
			return h
		}
		app := get(traySetupApp{handle: d.handle})
		win := get(d.handle.GetWindow("main"))
		web := get(d.handle.GetWebviewWindow("main"))
		var seen []string
		record := func(label string) func(gourirt.Event) {
			return func(e gourirt.Event) {
				seen = append(seen, label)
				if e.Payload() != `{"text":"한글🐟"}` {
					d.t.Errorf("%s received %s", label, e.Payload())
				}
			}
		}
		subscribe := func(id gourirt.EventID, err error) gourirt.EventID {
			d.t.Helper()
			if err != nil {
				d.t.Fatal(err)
			}
			return id
		}
		if _, err := web.Listen("bad name", record("invalid")); err == nil {
			d.t.Error("accepted invalid event name")
		}
		subscribe(app.Once("msg", record("app")))
		subscribe(app.OnceAny("msg", record("first")))
		subscribe(win.Listen("msg", record("window")))
		id := subscribe(web.ListenAny("msg", record("all")))
		subscribe(web.Listen("msg", func(e gourirt.Event) {
			record("webviewWindow")(e)
			app.Unlisten(e.ID())
			if err := app.EmitStr("echo", e.Payload()); err != nil {
				d.t.Error(err)
			}
		}))
		subscribe(app.Listen("echo", record("reply")))
		check := func(err error, want ...string) {
			d.t.Helper()
			slices.Sort(seen)
			if err != nil || !slices.Equal(seen, want) {
				d.t.Errorf("received %v, want %v, error %v", seen, want, err)
			}
			seen = nil
		}
		data := map[string]string{"text": "한글🐟"}
		check(web.EmitTo(gourirt.EventTarget{Kind: gourirt.TargetWindow, Label: "main"}, "msg", data), "all", "first", "window")
		check(app.EmitStrTo(gourirt.EventTarget{Kind: gourirt.TargetWebviewWindow, Label: "main"}, "msg", `{"text":"한글🐟"}`), "all", "reply", "webviewWindow")
		win.Unlisten(id)
		check(win.Emit("msg", data), "app", "window")
		check(win.Emit("msg", data), "window")
	})
}
