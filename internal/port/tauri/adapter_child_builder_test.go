//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestNativeChildBuilder(t *testing.T) {
	guitest.Headless(t, "all windows and child views use runtimetest.Fake")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := tauriutils.DefaultWindowConfig()
	cfg.Label, cfg.Title, cfg.Create = "editor", "from config", false
	ctx := &tauri.Context{HostCreatesWindows: true}
	ctx.Config.App.Windows = []tauriutils.WindowConfig{cfg}
	native, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer native.Close()
	app, err := gourirt.AppHandleFor(native.Handle())
	if err != nil {
		t.Fatal(err)
	}
	if w, err := gourirt.WindowBuilderFromConfig(app, -1).Build(); w != nil || err == nil {
		t.Fatal("invalid index")
	}
	var noIcon *gourirt.Image
	if missing, err := gourirt.WindowBuilderFromConfig(app, 0).Icon(noIcon).BuildOptional(); missing != nil || err == nil {
		t.Fatal("discarded a missing icon error")
	}
	frame, err := gourirt.WindowBuilderFromConfig(app, 0).Icon(gourirt.NewImage([]byte{12, 23, 34, 255}, 1, 1)).Build()
	if err != nil {
		t.Fatal(err)
	}
	if title, err := frame.Title(); err != nil || title != "from config" {
		t.Fatalf("title %q %v", title, err)
	}
	if _, ok := app.GetWebview("editor"); ok {
		t.Fatal("bare window created an implicit view")
	}
	if duplicate, err := gourirt.NewWindowBuilder(app, "editor").Build(); duplicate != nil || err == nil {
		t.Fatal("duplicate window")
	}
	if duplicate, err := gourirt.NewWindowBuilder(app, "editor").BuildOptional(); duplicate != nil || err != nil {
		t.Fatal("discarded duplicate", err)
	}
	if missing, err := gourirt.WindowBuilderFromConfig(app, 2).BuildOptional(); missing != nil || err == nil {
		t.Fatal("discarded configuration error")
	}
	pos := gourirt.LogicalPosition{X: 4, Y: 5}
	size := gourirt.LogicalSize{Width: 240, Height: 180}
	if v, err := gourirt.WebviewBuilderFromConfig(1).Build(frame, pos, size); v != nil || err == nil {
		t.Fatal("invalid child index")
	}
	editor, err := gourirt.WebviewBuilderFromConfig(0).Build(frame, pos, size)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := app.GetWebviewWindow("editor"); !ok {
		t.Fatal("missing single pair")
	}
	var events []gourirt.PageLoadEventType
	panel, err := gourirt.NewWebviewBuilder("panel", "panel.html").Focused(false).AutoResize().
		OnNavigation(func(u gourirt.NavigationURL) bool { return u.Path() != "/deny" }).
		OnPageLoad(func(v gourirt.Webview, e gourirt.PageLoadEvent) {
			if v.Label() != "panel" || e.WindowLabel != "editor" {
				t.Error("wrong page receiver")
			}
			events = append(events, e.Event)
		}).Build(frame, pos, size)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := app.GetWebviewWindow("editor"); ok {
		t.Fatal("child made a full window")
	}
	if w, ok := gourirt.GetWindow(panel, "editor"); !ok || w != frame {
		t.Fatal("window lookup lost the parent")
	}
	if v, ok := gourirt.GetWebview(frame, "panel"); !ok || v != panel {
		t.Fatal("webview lookup used the parent label")
	}
	if w, ok := gourirt.GetWindow(frame, "panel"); ok || w != nil {
		t.Fatal("child resolved as native window")
	}
	if views := gourirt.WebviewsForWindow(frame); len(views) != 2 || !slices.Contains(views, editor) || !slices.Contains(views, panel) {
		t.Fatal("wrong views")
	}
	if err := panel.Navigate("tauri://localhost/deny"); err != nil {
		t.Fatal(err)
	}
	if err := panel.Navigate("tauri://localhost/notes"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(events, []gourirt.PageLoadEventType{gourirt.PageLoadStarted, gourirt.PageLoadFinished}) {
		t.Fatalf("received %v", events)
	}
	other, err := gourirt.NewWindowBuilder(panel, "notes").Title("Notes").InnerSize(500, 400).Visible(false).Build()
	if err != nil {
		t.Fatal(err)
	}
	if err := panel.Reparent(other); err != nil {
		t.Fatal(err)
	}
	if panel.Window() != other || len(gourirt.WebviewsForWindow(other)) != 1 || len(gourirt.WebviewsForWindow(frame)) != 1 {
		t.Fatal("wrong owner")
	}
	if err := panel.Close(); err != nil {
		t.Fatal(err)
	}
	if v, ok := gourirt.GetWebview(app, "panel"); ok || v != nil {
		t.Fatal("stale webview lookup")
	}
	if _, ok := app.GetWebview("panel"); ok {
		t.Fatal("closed view")
	}
	if v, err := gourirt.NewWebviewBuilder("ghost", "index.html").Build(nil, pos, size); v != nil || err == nil {
		t.Fatal("accepted nil parent")
	}
}

func TestNativeWindowMenuActions(t *testing.T) {
	guitest.Headless(t, "the window, menu and event loop live in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		spec := gourirt.AppMenu{ID: "tools", Items: []core.MenuItem{{ID: "brush", Label: "Brush"}}}
		build := gourirt.NewWindowBuilder(d.handle, "editor").Menu(spec).OnMenuEvent(func(w gourirt.MenuWindow, id string) {
			d.note("built %s %s", w.Label(), id)
		})
		spec.Items[0].Label = "Changed"
		win, err := build.Build()
		if err != nil {
			d.t.Fatal(err)
		}
		if d.macOS {
			// The visible bar on macOS belongs to the app.
			if ok, err := win.IsMenuVisible(); err != nil || ok {
				d.t.Errorf("window menu visible: %v %v", ok, err)
			}
			d.in(func() {})
			return
		}
		// A new window passes only RawWindow to initForWindow. The
		// memory backend learns the label on subsequent withWindow calls.
		d.shows("", "[Brush]")
		m, ok := gourirt.GetWindowMenu(win)
		if !ok {
			d.t.Fatal("missing window menu")
		}
		if m.ID() != "tools" {
			d.t.Errorf("menu ID: %q", m.ID())
		}
		m.Close()
		d.in(func() {
			d.Call(func() {
				if m := d.bar(""); m != nil {
					m.Click("Brush")
				}
			})
			d.events(1)
			win.OnMenuEvent(func(w gourirt.MenuWindow, id string) { d.note("changed %s %s", w.Label(), id) })
			d.ok(win.SetMenu(spec))
			d.Call(func() {
				d.shows("editor", "[Changed]")
				if m := d.bar("editor"); m != nil {
					m.Click("Changed")
				}
			})
			d.events(2)
			d.want("built editor brush", "changed editor brush")
			d.ok(win.RemoveMenu())
			if m, ok := gourirt.GetWindowMenu(win); ok {
				m.Close()
				d.t.Error("stale menu")
			}
			// Quit with a live window and a menu still attached.
			// withMenus verifies that both native owners are released.
			spec.ID = "at-exit"
			d.ok(win.SetMenu(spec))
		})
	})
}
