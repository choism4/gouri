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
	frame, err := gourirt.WindowBuilderFromConfig(app, 0).Build()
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
