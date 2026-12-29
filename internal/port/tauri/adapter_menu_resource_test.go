//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/pkg/core"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

func TestRuntimeMenuResource(t *testing.T) {
	guitest.Headless(t, "in-memory app, webview, menu and event loop")
	if _, err := gourirt.NewMenu(nil, gourirt.AppMenu{}); err == nil {
		t.Fatal("missing owner")
	}
	if _, err := gourirt.NewMenuItem(nil, core.MenuItem{}); err == nil {
		t.Fatal("missing owner")
	}
	if _, err := gourirt.SetWindowMenu("main", nil); err == nil {
		t.Fatal("bare label")
	}
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		owner, err := gourirt.AppHandleFor(traySetupApp{handle: d.handle})
		if err != nil {
			d.t.Fatal(err)
		}
		view, ok := owner.GetWebview("main")
		if !ok {
			d.t.Fatal("webview")
		}
		win, ok := owner.GetWebviewWindow("main")
		if !ok {
			d.t.Fatal("webview window")
		}
		table, err := gourirt.ResourcesFor(view)
		if err != nil {
			d.t.Fatal(err)
		}
		native := d.handle.GetWebview("main").ResourcesTable()
		checked := true
		// Model the entries installed by the JS menu plugin.
		check, err := tauri.NewCheckMenuItemWithID(d.handle, "show", "Show", true, checked, nil)
		if err != nil {
			d.t.Fatal(err)
		}
		id := native.Add(check)
		if _, err := gourirt.TakeResource[*gourirt.Menu](table, id); err == nil || !table.Has(id) {
			d.t.Fatal("took a check item as a menu")
		}
		item, err := gourirt.GetResource[*gourirt.CheckMenuItem](table, id)
		if err != nil {
			d.t.Fatal(err)
		}
		d.ok(item.SetChecked(false))
		if v, err := check.IsChecked(); v || err != nil {
			d.t.Error(v, err)
		}
		item.Close()
		if err := check.SetText("Show toolbar"); err != nil {
			d.t.Error("Get borrowed the table owner", err)
		}
		bar, err := gourirt.NewMenu(owner, gourirt.AppMenu{ID: "custom", Items: []core.MenuItem{{ID: "file", Label: "File", Submenu: []core.MenuItem{}}}})
		if err != nil {
			d.t.Fatal(err)
		}
		file, ok := bar.Get("file")
		if !ok {
			d.t.Fatal("file")
		}
		list, ok := file.AsSubmenu()
		if !ok {
			d.t.Fatal("submenu")
		}
		d.ok(list.Append(check))
		file.Close()
		d.ok(table.Replace(id, bar))
		bar.Close()
		saved, err := resources.Get[*tauri.Menu](native, id)
		if err != nil || saved.ID() != "custom" {
			d.t.Fatal("JS cannot look up menu", err)
		}
		menu, err := gourirt.TakeResource[*gourirt.Menu](table, id)
		if err != nil || table.Has(id) {
			d.t.Fatal("failed to transfer menu", err)
		}
		if err := table.Replace(id, menu); err == nil {
			d.t.Fatal("missing ID")
		}
		old, err := menu.SetAsAppMenu()
		d.ok(err)
		if old != nil {
			old.Close()
		}
		menu.Close()
		active, ok := gourirt.GetAppMenu(view)
		if !ok || active.ID() != "custom" {
			d.t.Fatal("application menu")
		}
		d.ok(gourirt.HideAppMenu(win), gourirt.ShowAppMenu(view))
		if err := gourirt.PopupMenu(owner, active, nil); err == nil {
			d.t.Error("popup without window")
		}
		calls := 0
		d.native.Shown = func(_ *tauri.MemoryMenu, w, p string) {
			want := "None"
			if calls == 1 {
				want = "Some(Logical(LogicalPosition { x: 1.5, y: 2.0 }))"
			}
			if w != "main" || p != want {
				d.t.Error(w, p)
			}
			calls++
		}
		d.ok(gourirt.PopupMenu(view, active, nil), gourirt.PopupMenu(win, active, gourirt.LogicalPosition{X: 1.5, Y: 2}))
		if calls != 2 {
			d.t.Errorf("popup count = %d", calls)
		}
		d.native.Shown = nil
		prior, err := gourirt.SetWindowMenu(win, active)
		d.ok(err)
		if prior != nil {
			prior.Close()
		}
		if !d.macOS {
			for _, o := range []any{win, view, view.Window()} {
				current, ok := gourirt.GetWindowMenu(o)
				if !ok || current.ID() != active.ID() {
					d.t.Errorf("%T lost window menu", o)
					continue
				}
				current.Close()
			}
		}
		set, err := gourirt.SetWindowMenu(view, nil)
		d.ok(err)
		if set != nil {
			set.Close()
		}
		prior, err = gourirt.RemoveAppMenu(owner)
		d.ok(err)
		if prior == nil || prior.ID() != active.ID() {
			d.t.Error("removed wrong menu")
		} else {
			prior.Close()
		}
		active.Close()
		d.in(func() {})
	})
}

func TestRuntimeMenuItems(t *testing.T) {
	guitest.Headless(t, "in-memory menu items and event loop")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		owner := traySetupApp{handle: d.handle}
		table, err := gourirt.ResourcesFor(owner)
		if err != nil {
			d.t.Fatal(err)
		}
		flag := false
		for _, spec := range []core.MenuItem{
			{ID: "open", Label: "Open"},
			{ID: "more", Label: "More", Submenu: []core.MenuItem{}},
			{ID: "pin", Label: "Pin", Checked: &flag},
			{Role: "Copy"},
		} {
			item, err := gourirt.NewMenuItem(owner, spec)
			if err != nil {
				d.t.Fatal(err)
			}
			id := table.Add(item)
			item.Close()
			c, err := gourirt.GetResource[gourirt.IsMenuItem](table, id)
			if err != nil {
				d.t.Fatal(spec, err)
			}
			d.ok(table.Close(id))
			if spec.ID != "" && c.ID() != spec.ID {
				d.t.Error(c.ID())
			}
			c.Close()
		}
		icon := gourirt.NewImage([]byte{80, 20, 30, 255}, 1, 1)
		item, err := gourirt.NewIconMenuItem(owner, core.MenuItem{ID: "folder", Label: "Open folder"}, icon)
		if err != nil {
			d.t.Fatal(err)
		}
		id := table.Add(item)
		item.Close()
		other, err := gourirt.GetResource[*gourirt.IconMenuItem](table, id)
		if err != nil {
			d.t.Fatal(err)
		}
		d.ok(gourirt.SetMenuItemIcon(other, nil), gourirt.SetMenuItemIcon(other, icon))
		other.Close()
		d.ok(table.Close(id))
		d.in(func() {})
	})
}
