// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The public menu package on internal/desktopadapter, the real application and the real menu layer of the
// port, down to menus in memory.

package tauri_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri"
	tauriipc "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

type menuDesk struct {
	*desk
	native *tauri.MemoryMenus
	menus  *desktopadapter.Menus
	trays  *desktopadapter.Trays
	macOS  bool
}

// withMenus runs test on every desktop system. Nothing native may be left at its end, when the
// application has ended.
func withMenus(t *testing.T, test func(*menuDesk)) {
	var mu sync.Mutex
	desks := map[*desk]*menuDesk{}
	systems := map[string]muda.TargetOS{"macOS": muda.TargetOSMacOS, "Windows": muda.TargetOSWindows, "Linux": muda.TargetOSLinux}
	goos := map[string]string{"macOS": "darwin", "Windows": "windows", "Linux": "linux"}
	onEach(t, func(k *desk, o *desktopadapter.Options) {
		name := k.t.Name()[strings.LastIndex(k.t.Name(), "/")+1:]
		d := &menuDesk{desk: k, menus: &desktopadapter.Menus{}, trays: &desktopadapter.Trays{}, macOS: name == "macOS"}
		d.native = &tauri.MemoryMenus{T: k.t, Os: systems[name], Thread: func() bool { return goroutine() == k.system.owner }}
		mu.Lock()
		desks[k] = d
		mu.Unlock()
		o.Settings.GOOS = goos[name]
		o.Menus, o.Trays = d.menus, d.trays
		k.hooks.OnDestroyed = nil // only the menus write down events
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			k.handle = h
			return tauri.HeadlessWindow(h, w.Config)
		}
		o.Builder = func(r tauriruntime.RuntimeType) *tauri.Builder {
			b, err := tauri.ManageMenus(k.t, tauri.NewBuilder(r), d.native)
			if err != nil {
				k.t.Fatal(err)
			}
			return b
		}
	}, func(k *desk) {
		mu.Lock()
		d := desks[k]
		mu.Unlock()
		test(d)
		if n := d.native.Left(); n != 0 {
			k.t.Errorf("%d native objects are left", n)
		}
		if k.logged("main_thread_work_dropped") != 0 {
			k.t.Error("the menus have lost work, says the log")
		}
		for i, icon := range d.native.Trays {
			if !icon.Closed {
				k.t.Errorf("tray icon %d is left", i)
			}
		}
		if err := errors.Join(d.menus.DestroyMenu(1), d.trays.Remove(1)); err != nil {
			k.t.Error("a release after the end:", err)
		}
	})
}

// bar is the menu bar that a window shows.
func (d *menuDesk) bar(label string) *tauri.MemoryMenu {
	if d.macOS {
		return d.native.Main
	}
	return d.native.Bars[label]
}

func (d *menuDesk) shows(label, want string) {
	d.t.Helper()
	if got := fmt.Sprint(d.bar(label)); got != want {
		d.t.Errorf("%s shows %s, want %s", label, got, want)
	}
}

func (d *menuDesk) ok(errs ...error) {
	d.t.Helper()
	if err := errors.Join(errs...); err != nil {
		d.t.Error(err)
	}
}

// menu makes a menu whose handlers write down each event.
func (d *menuDesk) menu(id string, items ...menu.Item) *menu.Menu {
	m := menu.New(menu.MenuOptions{ID: id, Items: items, Backend: d.menus})
	m.OnEvent(func(e menu.Event) {
		if e.Checked != nil {
			d.note("%s %s %v", id, e.ID, *e.Checked)
			return
		}
		d.note("%s %s", id, e.ID)
	})
	return m
}

func item(id string) *menu.MenuItem { return menu.NewMenuItem(menu.MenuItemOptions{ID: id, Text: id}) }

// events waits until n events were written down.
func (d *menuDesk) events(n int) {
	d.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		d.mu.Lock()
		got := len(d.desk.events)
		d.mu.Unlock()
		if got >= n {
			break
		}
	}
	time.Sleep(5 * time.Millisecond) // one too many
}

// in runs f away from the main thread while the loop turns, and ends the application after it.
func (d *menuDesk) in(f func()) {
	go func() {
		defer d.Quit()
		d.running()
		f()
	}()
	d.run(nil)
}

func TestAdapterMenuItems(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		off := false
		check := menu.NewCheckMenuItem(menu.CheckMenuItemOptions{ID: "wrap", Text: "Wrap", Accelerator: "Alt+W"})
		open := menu.NewMenuItem(menu.MenuItemOptions{ID: "open", Text: "Open & read", Accelerator: "CmdOrCtrl+O"})
		gray := menu.NewMenuItem(menu.MenuItemOptions{ID: "gray", Text: "Gray", Enabled: &off})
		file := menu.NewSubmenu(menu.SubmenuOptions{Text: "File", Items: []menu.Item{open, menu.Separator(), gray, menu.Copy("Copy it")}})
		m := d.menu("app", file, check)
		d.ok(m.SetAsAppMenu())
		text := "Open & read"
		cmd := "2+KeyO" // Control
		if d.macOS {
			text, cmd = "Open && read", "64+KeyO"
		}
		cmd = strings.Fields(fmt.Sprint(d.bar("main")))[len(strings.Fields(text))]
		cmd = strings.TrimSuffix(cmd, ",")
		alt := strings.TrimSuffix(strings.Fields(fmt.Sprint(d.bar("main")))[len(strings.Fields(fmt.Sprint(d.bar("main"))))-1], "]")
		if !strings.HasSuffix(cmd, "+KeyO") || !strings.HasSuffix(alt, "+KeyW") {
			t.Error("keys:", d.bar("main"))
		}
		tail := " " + cmd + ", <Separator>, (Gray), <Copy>Copy it"
		if d.native.Os == muda.TargetOSWindows {
			tail = " " + cmd + ", <Separator>, (Gray), Copy it"
		} else if key := d.bar("main").Rows[0].Rows[3].Key; key != "" {
			tail += " " + key
		}
		d.shows("main", "[File["+text+tail+"], Wrap "+alt+"]")
		d.in(func() {
			d.Call(func() {
				d.bar("main").Click(text)
				d.bar("main").Click("Gray")
				d.bar("main").Click("Wrap")
			})
			d.events(2)
			slices.Sort(d.desk.events) // the handlers of two clicks are independent, as they always were
			d.want("app open", "app wrap true")
			d.ok(open.SetText("Shut"), gray.SetEnabled(true), check.SetChecked(false), file.SetText("Data"))
			d.Call(func() {
				d.shows("main", "[Data[Shut"+strings.Replace(tail, "(Gray)", "Gray", 1)+"], Wrap "+alt+"]")
				d.bar("main").Click("Gray")
				d.bar("main").Click("Wrap")
			})
			d.events(2)
			slices.Sort(d.desk.events)
			d.want("app gray", "app wrap true")
			d.Call(func() {
				if !check.IsChecked() || !d.bar("main").Rows[1].Checked {
					t.Error("the mark is lost")
				}
			})
		})
	})
}

// Ids are unique only inside a menu. The owner of the item gets the click, and nobody else.
func TestAdapterMenuSameID(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		a, b := d.menu("a", item("quit")), d.menu("b", item("quit"))
		p := menu.NewPlugin(menu.WithBackend(d.menus), menu.WithOnEvent(func(e menu.Event) { d.note("plugin %s", e.ID) }))
		p.RegisterMenu(b)
		d.native.Shown = func(m *tauri.MemoryMenu, _, _ string) { m.Click("quit") }
		d.ok(a.SetAsAppMenu())
		d.in(func() {
			d.ok(b.PopupAt("main", nil))
			d.events(2)
			d.want("b quit", "plugin quit")
			d.Call(func() { d.bar("main").Click("quit") })
			d.events(1)
			d.want("a quit")
		})
	})
}

func TestAdapterMenuChanges(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		a, b, c, x := item("a"), item("b"), item("c"), item("x")
		sub := menu.NewSubmenu(menu.SubmenuOptions{Text: "sub", Items: []menu.Item{x}})
		m := d.menu("m", a, sub, c)
		d.ok(m.SetAsAppMenu())
		first := d.bar("main")
		d.ok(m.Insert(1, b), m.Append(item("d")), sub.Append(item("y")), m.Remove(a), m.Prepend(item("z")))
		d.shows("main", "[z, b, sub[x, y], c, d]")
		d.ok(sub.Remove(x), m.Remove(sub), m.Append(sub), m.Append(a))
		d.shows("main", "[z, b, c, d, sub[y], a]")
		if d.bar("main") != first {
			t.Error("the menu was replaced")
		}
		copy := menu.Copy("Copy")
		d.ok(m.Append(copy))
		rows := func() []*tauri.MemoryMenu { return d.bar("main").Rows }
		role := "Copy"
		if d.native.Os == muda.TargetOSWindows {
			role = ""
		}
		if r := rows()[6]; r.Role != role || !r.Enabled || r.Label != "Copy" {
			t.Error("Copy", r)
		}
		d.ok(copy.SetEnabled(false))
		if r := rows()[6]; r.Role != "" || r.Enabled || r.Label != "Copy" {
			t.Error("disabled Copy", r)
		}
		d.ok(copy.SetEnabled(true))
		if r := rows()[6]; r.Role != role || !r.Enabled || r.Label != "Copy" || len(rows()) != 7 {
			t.Error("Copy again", r)
		}
		// An error of the system leaves what is shown and what is known the same.
		broken := errors.New("no room")
		d.native.Fail = broken
		if err := m.Prepend(item("late")); !errors.Is(err, broken) {
			t.Error(err)
		}
		d.ok(m.SetAsAppMenu())
		if len(rows()) != 8 || rows()[0].Label != "late" {
			t.Error("after an error:", d.bar("main"))
		}
		d.in(func() {})
	})
}

func TestAdapterMenuPerWindow(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		main := d.create("main")
		app, own := d.menu("app", item("one")), d.menu("own", item("two"))
		d.ok(app.SetAsAppMenu())
		d.create("other")
		d.shows("other", "[one]")
		if err := own.SetAsWindowMenu("none"); d.macOS != (err == nil) || !d.macOS && err.Error() != `window "none" not found` {
			t.Error(err)
		}
		d.ok(own.SetAsWindowMenu("other"))
		d.shows("other", "[two]")
		if d.macOS { // one bar
			d.in(func() {})
			return
		}
		d.shows("main", "[one]")
		d.in(func() {
			// The bar goes with its window, and that of the other window stays.
			main.Close()
			d.running()
			d.running()
			d.create("third")
			d.ok(app.Append(item("three")), own.Append(item("four")))
			d.Call(func() {
				d.shows("main", "none")
				d.shows("third", "[one, three]")
				d.shows("other", "[two, four]")
				d.bar("third").Click("three")
				d.bar("other").Click("four")
			})
			d.events(2)
			slices.Sort(d.desk.events)
			d.want("app three", "own four")
			d.ok(app.SetAsAppMenu()) // it takes over windows with a menu of their own
			d.Call(func() { d.shows("other", "[one, three]") })
			// Destroy releases the popup side; the bars stay.
			d.ok(app.Destroy())
			d.Call(func() { d.shows("third", "[one, three]") })
		})
	})
}

func TestAdapterMenuWrongKey(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		bad := func(key string) *menu.MenuItem {
			return menu.NewMenuItem(menu.MenuItemOptions{Text: "bad", Accelerator: key})
		}
		m := d.menu("m", item("a"))
		d.ok(m.SetAsAppMenu())
		for _, key := range []string{"Ctrl+Nokey", "Nomod+K"} {
			i := bad(key)
			err := m.Append(i)
			if d.macOS != (err == nil) || !d.macOS && !strings.HasPrefix(err.Error(), `menu item "bad": accelerator "`+key+`": `) {
				t.Error(key, err)
			}
			if !d.macOS {
				d.shows("main", "[a]")
			}
			d.ok(m.Remove(i))
		}
		if !d.macOS { // a wrong key further down leaves the rows above alone
			sub := menu.NewSubmenu(menu.SubmenuOptions{Text: "sub"})
			i, late := bad("Nokey"), item("late")
			d.ok(m.Append(sub))
			if sub.Append(i) == nil || m.Append(late) == nil {
				t.Error("no error")
			}
			d.shows("main", "[a, sub]")
			d.ok(sub.Remove(i), m.Remove(sub), m.Remove(late))
		}
		for key, want := range map[string]string{"Ctrl++": "Equal", "Plus": "Equal", "Ctrl+-": "Minus", "Shift+Return": "Enter", "Esc": "Escape", "Alt+Up": "ArrowUp", "F5": "F5"} {
			i := bad(key)
			d.ok(m.Append(i))
			if got := d.bar("main").Rows[1].Key; !strings.HasSuffix(got, "+"+want) {
				t.Errorf("%s is %q, want %s", key, got, want)
			}
			d.ok(m.Remove(i))
		}
		err := m.Append(bad("Super+K"))
		if windows := d.native.Os == muda.TargetOSWindows; windows != (err != nil) {
			t.Error("Super+K:", err)
		}
		d.in(func() {})
	})
}

func TestAdapterMenuPopup(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		m := d.menu("m", item("a"))
		if err := m.Popup(); !errors.Is(err, desktopadapter.ErrNoWindow) {
			t.Error(err)
		}
		d.create("side")
		d.create("main")
		place := func(label string, at *menu.PopupPosition, want string) {
			t.Helper()
			d.native.Shown = func(_ *tauri.MemoryMenu, w, p string) {
				if got := w + " " + p; got != want {
					t.Errorf("%q, want %q", got, want)
				}
			}
			d.ok(m.PopupAt(label, at))
		}
		place("", nil, "main None")
		d.system.windows[0].focused = true
		place("", nil, "side None")
		d.system.windows[0].focused = false
		place(" side ", nil, "side None")
		place("gone", nil, "main None")
		place("side", &menu.PopupPosition{X: 1.5, Y: 2}, "side Some(Logical(LogicalPosition { x: 1.5, y: 2.0 }))")
		place("side", &menu.PopupPosition{X: 3, Y: 4, Physical: true}, "side Some(Physical(PhysicalPosition { x: 3, y: 4 }))")
		at := &menu.PopupPosition{X: 1, Y: 1}
		if d.macOS {
			place("gone", at, "main Some(Logical(LogicalPosition { x: 1.0, y: 1.0 }))")
		} else if err := m.PopupAt("gone", at); err == nil || err.Error() != `window "gone" not found` {
			t.Error(err)
		}
		d.in(func() {})
	})
}

// A page opens a submenu as a context menu. The public package makes a menu for that, which is gone
// before the event loop comes to the click.
func TestAdapterMenuPopupOfASubmenu(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		r := ipc.NewRouter()
		p := menu.NewPlugin(menu.WithBackend(d.menus), menu.WithOnEvent(func(e menu.Event) { d.note("%s %v", e.ID, *e.Checked) }))
		d.ok(p.RegisterOnRouter(r))
		check := menu.NewCheckMenuItem(menu.CheckMenuItemOptions{ID: "c", Text: "c"})
		sub := menu.NewSubmenu(menu.SubmenuOptions{ID: "s", Text: "s", Items: []menu.Item{check}})
		m := menu.New(menu.MenuOptions{Items: []menu.Item{sub}, Backend: d.menus})
		p.RegisterMenu(m)
		d.ok(m.SetAsAppMenu())
		d.native.Shown = func(shown *tauri.MemoryMenu, _, _ string) { shown.Click("c") }
		d.in(func() {
			for _, want := range []string{"c true", "c false"} {
				answer := r.Handle(t.Context(), requestOf("plugin:menu|popup", map[string]any{"rid": sub.RID()}))
				if !answer.OK {
					t.Error(answer.Error)
				}
				d.events(1)
				d.want(want)
				d.running()
				d.Call(func() {
					if mark := d.bar("main").Rows[0].Rows[0].Checked; mark != (want == "c true") {
						t.Error("the mark in the bar is", mark)
					}
				})
			}
		})
	})
}

func requestOf(cmd string, args any) (r core.InvokeRequest) {
	r.ID, r.Cmd = "1", cmd
	r.Args, _ = json.Marshal(args)
	return r
}

// What is done to a menu while it is open happens when it is gone.
func TestAdapterMenuOpen(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		a, extra := item("a"), item("extra")
		m := d.menu("m", a)
		next := d.menu("next", item("n"))
		d.ok(m.SetAsAppMenu())
		d.native.Shown = func(shown *tauri.MemoryMenu, _, _ string) {
			d.native.Shown = nil
			d.ok(a.SetText("A"), m.Append(extra), m.SetAsAppMenu())
			if got := fmt.Sprint(shown); got != "[A]" {
				t.Error("open:", got)
			}
			if err := m.Popup(); !errors.Is(err, muda.ErrBusy) {
				t.Error("open twice:", err)
			}
			d.ok(next.SetAsAppMenu()) // another menu takes the bar at once
			d.shows("main", "[n]")
			shown.Click("A")
			d.ok(m.Destroy(), m.Destroy())
			if got := fmt.Sprint(shown); got != "[A]" {
				t.Error("destroyed while it is open:", got)
			}
		}
		d.ok(m.Popup())
		d.shows("main", "[n]")
		d.in(func() {
			d.events(1)
			d.want("m a")
			d.ok(m.SetAsAppMenu()) // made again
			d.Call(func() { d.shows("main", "[A, extra]") })
		})
	})
}

// The application ends while a context menu is open. The menu is let go when it is gone.
func TestAdapterMenuOpenAtTheEnd(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	for _, destroy := range []bool{false, true} {
		withMenus(t, func(d *menuDesk) {
			d.create("main")
			m := d.menu("m", item("a"))
			d.ok(m.SetAsAppMenu())
			d.native.Shown = func(shown *tauri.MemoryMenu, _, _ string) {
				d.Quit()
				if destroy {
					d.ok(m.Destroy())
				}
				d.ok(m.Append(item("b")))
				shown.Click("a")
			}
			go func() {
				d.running()
				if err := m.Popup(); err != nil {
					t.Error(err)
				}
			}()
			d.run(nil)
			for what, err := range map[string]error{"SetAsAppMenu": m.SetAsAppMenu(), "Popup": m.Popup()} {
				if !errors.Is(err, desktopadapter.ErrStopped) {
					t.Error(what, "after the end:", err)
				}
			}
			d.ok(m.Destroy())
		})
	}
}

// The Window and Help menus of macOS stay what they are while the menu changes.
func TestAdapterMenuRoles(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		sub := menu.NewSubmenu(menu.SubmenuOptions{Text: "Window", Items: []menu.Item{item("a")}})
		m := d.menu("m", sub)
		d.ok(sub.SetAsNSAppMenu(menu.NSAppWindowsMenu))
		if len(d.native.Roles) != 0 {
			t.Error("a role without a menu bar")
		}
		d.ok(m.SetAsAppMenu(), sub.SetAsNSAppMenu(menu.NSAppHelpMenu), m.Prepend(item("b")))
		if !d.macOS {
			if len(d.native.Roles) != 0 {
				t.Error(d.native.Roles)
			}
		} else if row := d.bar("main").Rows[1]; d.native.Roles["windows"] != row || d.native.Roles["help"] != row {
			t.Error(d.native.Roles)
		}
		d.ok(m.Remove(sub), m.Append(sub)) // a new native submenu
		if d.macOS && (d.native.Roles["windows"] != d.bar("main").Rows[1] || d.native.Roles["help"] != d.bar("main").Rows[1]) {
			t.Error("after a change:", d.native.Roles)
		}
		if err := d.menus.SetSubmenuNSAppRole(m, sub, "other"); err == nil {
			t.Error("an unknown role")
		}
		d.in(func() {})
	})
}

// TestAdapterMenuSameCheckID clicks the second of two check items with one id. The public menu changes the
// first, as today, while the port has marked the second.
func TestAdapterMenuSameCheckID(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		check := func(text string) *menu.CheckMenuItem {
			return menu.NewCheckMenuItem(menu.CheckMenuItemOptions{ID: "c", Text: text})
		}
		first, second := check("first"), check("second")
		d.ok(d.menu("m", first, second).SetAsAppMenu())
		d.in(func() {
			d.Call(func() { d.bar("main").Click("second") })
			shown := ""
			for end := time.Now().Add(5 * time.Second); shown != "[*first, second]" && time.Now().Before(end); time.Sleep(time.Millisecond) {
				d.Call(func() { shown = fmt.Sprint(d.bar("main")) })
			}
			if shown != "[*first, second]" || !first.IsChecked() || second.IsChecked() {
				t.Error(shown, first.IsChecked(), second.IsChecked())
			}
		})
	})
}

// TestAdapterMenuDestroyTheBar: macOS keeps an empty bar, a window elsewhere its own one.
func TestAdapterMenuDestroyTheBar(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		m := d.menu("m", item("a"))
		d.ok(m.SetAsAppMenu(), m.Destroy())
		want := "[a]"
		if d.macOS {
			want = "[]"
		}
		d.shows("main", want)
		d.ok(m.SetAsAppMenu())
		d.shows("main", "[a]")
		d.in(func() {})
	})
}

func TestAdapterMenuWithoutAnApplication(t *testing.T) {
	guitest.Headless(t, "menus, windows and an event loop in memory")
	m := menu.New(menu.MenuOptions{Backend: &desktopadapter.Menus{}})
	if _, err := m.NativeHandle(); !errors.Is(err, desktopadapter.ErrNoApplication) {
		t.Error(err)
	}
	if err := errors.Join(m.Destroy(), (&desktopadapter.Menus{}).DestroyMenu(3)); err != nil {
		t.Error(err)
	}
}

func TestPublicWindowsQuitStillDispatches(t *testing.T) {
	guitest.Headless(t, "menu routing in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		q := menu.Quit("Quit")
		copy := menu.Copy("Copy")
		if d.native.Os == muda.TargetOSWindows {
			d.ok(d.menus.SetAsAppMenu(d.menu("core", menu.Copy("Copy"))))
			if d.bar("main").Rows[0].Role != "Copy" {
				d.t.Error("core Copy lost its native action")
			}
		}
		m := d.menu("bar", q, copy)
		d.ok(m.SetAsAppMenu())
		d.in(func() {
			if d.native.Os != muda.TargetOSWindows {
				return
			}
			d.Call(func() { d.bar("main").Click("Quit") })
			d.events(1)
			d.want("bar " + q.ID())
			d.Call(func() {
				d.shows("main", "[Quit, Copy]")
				d.bar("main").Click("Copy")
			})
			d.events(1)
			d.want("bar " + copy.ID())
			full := menu.NewPredefinedMenuItem(menu.PredefinedFullscreen, "Full Screen")
			d.ok(full.SetEnabled(false), m.Append(full))
			d.Call(func() { d.shows("main", "[Quit, Copy, (Full Screen)]") })
		})
	})
}

func TestReinstallAfterPageMenu(t *testing.T) {
	guitest.Headless(t, "menu replacement in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		own := d.menu("own", item("Go"))
		d.ok(own.SetAsWindowMenu("main"))
		page, err := tauri.NewMenu(d.handle)
		if err != nil {
			d.t.Fatal(err)
		}
		defer page.Close()
		var previous *tauri.Menu
		if d.macOS {
			previous, err = page.SetAsAppMenu()
		} else {
			previous, err = page.SetAsWindowMenu(d.handle.GetWindow("main"))
		}
		d.ok(err)
		if previous != nil {
			previous.Close()
		}
		d.shows("main", "[]")
		d.ok(own.SetAsWindowMenu("main"))
		d.shows("main", "[Go]")
		d.in(func() {})
	})
}

func TestCoreMenuReplacementReleasesOldTree(t *testing.T) {
	guitest.Headless(t, "native menu ownership in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		if d.macOS {
			install := func() {
				sub := menu.NewSubmenu(menu.SubmenuOptions{Text: "File", Items: []menu.Item{item("Open")}})
				d.ok(d.menus.SetAsAppMenu(d.menu("core", sub)))
			}
			popup := d.menu("popup", item("Save"))
			d.ok(popup.SetAsAppMenu())
			bar := d.bar("main")
			install()
			baseline := d.native.Left()
			for i := 0; i < 20; i++ {
				install()
			}
			if got := d.native.Left(); got != baseline {
				d.t.Errorf("live native objects grew from %d to %d", baseline, got)
			}
			d.ok(popup.SetAsAppMenu())
			if d.bar("main") != bar {
				d.t.Error("the public menu lost its native handle")
			}
		}
		d.in(func() {})
	})
}

func TestPageRestoresCoreMenu(t *testing.T) {
	guitest.Headless(t, "menu ownership and clicks in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		if !d.macOS {
			d.in(func() {})
			return
		}
		file := menu.NewSubmenu(menu.SubmenuOptions{Text: "File", Items: []menu.Item{item("Open")}})
		d.ok(d.menus.SetAsAppMenu(d.menu("core", file)))
		page, err := tauri.NewMenu(d.handle)
		d.ok(err)
		saved, err := page.SetAsAppMenu()
		d.ok(err)
		page.Close()
		d.ok(d.menus.SetAsAppMenu(d.menu("next", item("Save"))))
		d.in(func() {
			old, err := saved.SetAsAppMenu()
			d.ok(err)
			old.Close()
			saved.Close()
			d.Call(func() {
				d.shows("main", "[File[Open]]")
				d.bar("main").Click("Open")
			})
			d.events(1)
			d.want("core Open")
		})
	})
}

func TestPageLooksUpGoMenuItem(t *testing.T) {
	guitest.Headless(t, "menu items in memory and Tauri IPC serialization")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		d.ok(d.menus.SetAsAppMenu(d.menu("core", item("Open"))))
		page, err := tauri.NewMenu(d.handle)
		d.ok(err)
		var saved *tauri.Menu
		if d.macOS {
			saved, err = page.SetAsAppMenu()
		} else {
			saved, err = page.SetAsWindowMenu(d.handle.GetWindow("main"))
		}
		d.ok(err)
		page.Close()
		items, err := saved.Items()
		d.ok(err)
		if len(items) != 1 {
			d.t.Fatalf("got %d items, want one", len(items))
		}
		row := items[0]
		body, err := tauriipc.MarshalIpcResponse(row.ID())
		d.ok(err)
		var id string
		d.ok(body.DeserializeInto(&id))
		// Removing a page item with the same visible id must leave the Go item.
		other, err := tauri.NewMenuItemWithID(d.handle, id, "Page", true, nil)
		d.ok(err)
		d.ok(saved.Append(other), saved.Remove(other))
		other.Close()
		found, ok := saved.Get(id)
		if !ok || found.ID() != row.ID() {
			d.t.Errorf("get(%q) did not find %q", id, row.ID())
		}
		found.Close()
		row.Close()
		saved.Close()
		d.in(func() {})
	})
}
