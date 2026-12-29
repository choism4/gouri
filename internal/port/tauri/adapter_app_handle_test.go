//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestManagerHandles(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry uses a memory system and synthetic webviews")
	for _, src := range []any{nil, (*tauri.Webview)(nil), traySetupApp{}, struct{}{}} {
		if a, err := gourirt.AppHandleFor(src); a != nil || err == nil {
			t.Fatalf("unexpected app handle for %T", src)
		}
	}
	onGlass(t, nil, func(d *desk, _ *glass) {
		d.create("a")
		d.create("b")
		a, err := gourirt.AppHandleFor(traySetupApp{handle: d.handle})
		if err != nil {
			d.t.Fatal(err)
		}
		w, ok := a.GetWindow("a")
		// The window adapter must wrap the exact registered window. A
		// different pointer with the same label would lose identity.
		native, wrapped := w.(desktopadapter.ManagedWindow)
		if !ok || !wrapped || native.Window == nil || native.Window != d.handle.GetWindow("a") || w != a.Windows()["a"] {
			d.t.Fatal("missing native window")
		}
		v, ok := a.GetWebview("a")
		if !ok || v.Window() != w {
			d.t.Fatal("missing webview")
		}
		pair, ok := a.GetWebviewWindow("a")
		if !ok || pair.Label() != "a" {
			d.t.Fatal("missing webview window")
		}
		if !gourirt.Manage(a, 123) {
			d.t.Fatal("register")
		}
		for _, source := range []any{a, w, v, pair} {
			h, err := gourirt.AppHandleFor(source)
			if err != nil || h != a {
				d.t.Fatalf("wrong manager for %T (%v)", source, err)
			}
			state, ok := gourirt.TryState[int](source)
			if !ok || *state.Inner() != 123 {
				d.t.Fatalf("wrong state for %T", source)
			}
		}
		windows, views, pairs := a.Windows(), a.Webviews(), a.WebviewWindows()
		if len(windows) != 2 || len(views) != 2 || len(pairs) != 2 {
			d.t.Fatal("missing native objects")
		}
		delete(windows, "b")
		delete(views, "a")
		delete(pairs, "b")
		if len(a.Windows()) != 2 || len(a.Webviews()) != 2 || len(a.WebviewWindows()) != 2 {
			d.t.Fatal("caller changed registry")
		}
		b, _ := a.GetWindow("b")
		if err := v.Reparent(nil); err == nil {
			d.t.Fatal("accepted missing parent")
		}
		if err := v.Reparent(b); err != nil {
			d.t.Fatal(err)
		}
		if v.Window() != b || v.WindowLabel() != "b" || len(a.WebviewWindows()) != 0 {
			d.t.Error("parent or pairing after reparent")
		}
		if view, ok := a.GetWebviewWindow("a"); ok || view != nil {
			d.t.Error("child returned a whole window")
		}
		if err := v.Close(); err != nil {
			d.t.Fatal(err)
		}
		if view, ok := a.GetWebview("a"); ok || view != nil {
			d.t.Error("closed view in map")
		}
		if err := v.Reparent(w); err == nil {
			d.t.Error("moved a closed webview")
		}
		if len(a.Windows()) != 2 || len(a.WebviewWindows()) != 1 || a.WebviewWindows()["b"] == nil {
			d.t.Error("remaining window")
		}
	})
}
