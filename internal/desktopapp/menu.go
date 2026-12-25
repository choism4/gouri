//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

// SetMenu replaces the menu bar: that of the application on macOS, that of every window elsewhere. Without items it is
// core.DefaultMenu on macOS and no menu elsewhere. An item with a Role does what the system does for it, with the key
// of the system. It can be called from any goroutine, before and after Run.
func (a *App) SetMenu(items []core.MenuItem) error {
	items = cloneMenu(items)
	a.mu.Lock()
	a.menuItems = items
	now := a.menuSet
	a.mu.Unlock()
	if !now {
		return nil
	}
	return a.installMenu(items)
}

func cloneMenu(items []core.MenuItem) []core.MenuItem {
	items = slices.Clone(items)
	for i := range items {
		items[i].Submenu = cloneMenu(items[i].Submenu)
		for _, p := range []**bool{&items[i].Enabled, &items[i].Checked} {
			if *p != nil {
				v := **p
				*p = &v
			}
		}
	}
	return items
}

func (a *App) installMenu(items []core.MenuItem) error {
	a.mu.Lock()
	name := a.name
	a.mu.Unlock()
	if name == "" {
		name = "Gouri"
	}
	if len(items) == 0 && goruntime.GOOS == "darwin" {
		items = core.DefaultMenu(name)
	}
	b := menuMaker{app: a, name: name, goos: goruntime.GOOS, clicks: map[string]func(){}}
	bar := menu.New(menu.MenuOptions{Backend: a.menus, Items: b.items(items)})
	bar.OnEvent(func(e menu.Event) {
		if click := b.clicks[e.ID]; click != nil {
			click()
		}
	})
	if err := a.menus.SetAsAppMenu(bar); err != nil {
		return err
	}
	// AppKit adds its own items to the menus with these names.
	var window, help bool
	for _, item := range bar.Items() {
		sub, ok := item.(*menu.Submenu)
		if !ok {
			continue
		}
		title := strings.TrimSpace(sub.Text())
		role, done := menu.NSAppWindowsMenu, &window
		if strings.EqualFold(title, "Help") {
			role, done = menu.NSAppHelpMenu, &help
		} else if !strings.EqualFold(title, "Window") {
			continue
		}
		if !*done {
			*done = true
			if err := a.menus.SetSubmenuNSAppRole(bar, sub, role); err != nil {
				return err
			}
		}
	}
	return nil
}

// role is what an item with core.MenuItem.Role is.
type role struct {
	kind  menu.PredefinedKind
	label string // %s is the name of the application
	key   string // if act does it
	act   func(*App, *Window)
	where string // the systems where act does it, because muda has nothing for the kind or something else
}

var roles = map[string]role{
	"separator":  {kind: menu.PredefinedSeparator},
	"about":      {kind: menu.PredefinedAbout, label: "About %s"},
	"services":   {kind: menu.PredefinedServices, label: "Services"},
	"hide":       {kind: menu.PredefinedHide, label: "Hide %s", where: "windows", act: func(_ *App, w *Window) { _ = w.Minimize() }},
	"hideothers": {kind: menu.PredefinedHideOthers, label: "Hide Others"},
	"showall":    {kind: menu.PredefinedShowAll, label: "Show All"},
	// muda posts WM_QUIT, and then nobody is asked.
	"quit":             {kind: menu.PredefinedQuit, label: "Quit %s", where: "windows linux", act: func(a *App, _ *Window) { a.RequestExit() }},
	"undo":             {kind: menu.PredefinedUndo, label: "Undo", key: "CmdOrCtrl+Z", where: "linux", act: edit("undo")},
	"redo":             {kind: menu.PredefinedRedo, label: "Redo", key: "CmdOrCtrl+Y", where: "linux", act: edit("redo")},
	"cut":              {kind: menu.PredefinedCut, label: "Cut"},
	"copy":             {kind: menu.PredefinedCopy, label: "Copy"},
	"paste":            {kind: menu.PredefinedPaste, label: "Paste"},
	"selectall":        {kind: menu.PredefinedSelectAll, label: "Select All"},
	"minimize":         {kind: menu.PredefinedMinimize, label: "Minimize", key: "CmdOrCtrl+M", where: "linux", act: func(_ *App, w *Window) { _ = w.Minimize() }},
	"zoom":             {kind: menu.PredefinedMaximize, label: "Zoom", where: "windows linux", act: func(_ *App, w *Window) { _ = w.ToggleMaximize() }},
	"close":            {kind: menu.PredefinedCloseWindow, label: "Close Window", where: "linux", act: func(_ *App, w *Window) { _ = w.RequestClose() }},
	"togglefullscreen": {kind: menu.PredefinedFullscreen, label: "Toggle Full Screen", where: "windows linux", act: func(_ *App, w *Window) { _ = w.SetFullscreen(!w.IsFullscreen()) }},
}

func edit(command string) func(*App, *Window) {
	return func(_ *App, w *Window) { _ = w.Eval(`document.execCommand("` + command + `")`) }
}

type menuMaker struct {
	app        *App
	name, goos string
	clicks     map[string]func() // by the id of the item, which is not the one of core.MenuItem
}

func (b *menuMaker) items(specs []core.MenuItem) []menu.Item {
	var items []menu.Item
	for _, spec := range specs {
		items = append(items, b.item(spec))
	}
	return items
}

func (b *menuMaker) item(spec core.MenuItem) menu.Item {
	r, hasRole := roles[strings.ToLower(strings.ReplaceAll(strings.TrimSpace(spec.Role), "_", ""))]
	if r.kind == menu.PredefinedSeparator && hasRole {
		return menu.Separator()
	}
	text := spec.Label
	if text == "" {
		text = strings.ReplaceAll(r.label, "%s", b.name)
	}
	if text == "" {
		text = spec.ID
	}
	if len(spec.Submenu) > 0 || spec.Submenu != nil && !hasRole && spec.ID == "" { // Help is empty for AppKit to fill
		return menu.NewSubmenu(menu.SubmenuOptions{Text: text, Enabled: spec.Enabled, Items: b.items(spec.Submenu)})
	}
	key := spec.Accelerator
	if hasRole {
		if !strings.Contains(r.where, b.goos) {
			item := menu.NewPredefinedMenuItem(r.kind, text)
			if !spec.IsEnabled() {
				_ = item.SetEnabled(false)
			}
			return item
		}
		if strings.TrimSpace(key) == "" {
			key = r.key
		}
	}
	key = commandKey(key, b.goos)
	if err := b.app.menus.CheckAccelerator(key); err != nil {
		b.app.Logger().Warn("menu_accelerator_invalid", "accelerator", key, "error", err)
		key = ""
	}
	var item menu.Item
	if spec.Checked != nil && !hasRole {
		item = menu.NewCheckMenuItem(menu.CheckMenuItemOptions{Text: text, Enabled: spec.Enabled, Checked: *spec.Checked, Accelerator: key})
	} else {
		item = menu.NewMenuItem(menu.MenuItemOptions{Text: text, Enabled: spec.Enabled, Accelerator: key})
	}
	switch {
	case hasRole:
		b.clicks[item.ID()] = func() {
			if w := b.app.focused(); w != nil || r.kind == menu.PredefinedQuit {
				r.act(b.app, w)
			}
		}
	case spec.ID != "":
		b.clicks[item.ID()] = func() { b.app.menuClicked(spec.ID) }
	}
	return item
}

// commandKey makes the Cmd of core.DefaultMenu and of core.MenuItem.Accelerator the Ctrl key on Linux, as it always was.
// In pkg/plugin/menu and in the port it is the Super key there.
func commandKey(key, goos string) string {
	if goos != "linux" {
		return key
	}
	parts := strings.Split(key, "+")
	for i, part := range parts[:len(parts)-1] {
		if name := strings.TrimSpace(part); strings.EqualFold(name, "Cmd") || strings.EqualFold(name, "Command") {
			parts[i] = "CmdOrCtrl"
		}
	}
	return strings.Join(parts, "+")
}

// menuClicked runs beside the main thread, as the click does.
func (a *App) menuClicked(id string) {
	a.mu.Lock()
	handler := a.menuHandler
	a.mu.Unlock()
	if handler != nil {
		go func() {
			defer a.recovered("menu_handler_panic", "id", id)
			handler(id)
		}()
	}
	if err := a.Emit("menu-event", map[string]any{"id": id}); err != nil {
		a.Logger().Error("menu_event_emit_failed", "id", id, "error", err)
	}
}
