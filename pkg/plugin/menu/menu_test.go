package menu

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type mockBackend struct {
	mu             sync.Mutex
	nextHandle     atomic.Uintptr
	synced         []*Menu
	appMenu        *Menu
	windowMenus    map[string]*Menu
	popupCount     int
	lastPopupPos   *PopupPosition
	updatedItems   []Item
	destroyedCount int
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		windowMenus: make(map[string]*Menu),
	}
}

func (b *mockBackend) SyncMenu(m *Menu) (uintptr, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.synced = append(b.synced, m)
	return b.nextHandle.Add(1), nil
}

func (b *mockBackend) SetAsAppMenu(m *Menu) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.appMenu = m
	return nil
}

func (b *mockBackend) SetAsWindowMenu(m *Menu, windowLabel string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.windowMenus[windowLabel] = m
	return nil
}

func (b *mockBackend) Popup(_ *Menu, _ string, pos *PopupPosition) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.popupCount++
	b.lastPopupPos = pos
	return nil
}

func (b *mockBackend) UpdateItem(item Item) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.updatedItems = append(b.updatedItems, item)
	return nil
}

func (b *mockBackend) DestroyMenu(_ uintptr) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.destroyedCount++
	return nil
}

type mockApp struct {
	mu      sync.Mutex
	router  *ipc.Router
	emitted []emittedEvent
}

type emittedEvent struct {
	name    string
	payload any
}

func newMockApp() *mockApp {
	return &mockApp{router: ipc.NewRouter()}
}

func (a *mockApp) Configure(core.Config) error                          { return nil }
func (a *mockApp) Bind(cmd string, h core.InvokeHandler)                { a.router.Bind(cmd, h) }
func (a *mockApp) BindStruct(r any) error                               { return a.router.BindStruct(r) }
func (a *mockApp) CreateWindow(core.WindowOptions) (core.Window, error) { return nil, nil }
func (a *mockApp) Run() error                                           { return nil }
func (a *mockApp) Quit()                                                {}
func (a *mockApp) Emit(event string, payload any) error {
	a.mu.Lock()
	a.emitted = append(a.emitted, emittedEvent{name: event, payload: payload})
	a.mu.Unlock()
	return nil
}

func TestAcceleratorParsing(t *testing.T) {
	p := ParseAccelerator("CommandOrControl+Shift+V")
	if p.Key != "V" {
		t.Fatalf("Key = %q, want V", p.Key)
	}
	if p.Modifiers&ModCommandOrControl == 0 || p.Modifiers&ModShift == 0 {
		t.Fatalf("unexpected modifiers: %v", p.Modifiers)
	}

	p2 := ParseAccelerator("Cmd++")
	if p2.Key != "+" || p2.Modifiers&ModSuper == 0 {
		t.Fatalf("Cmd++ parse mismatch: %+v", p2)
	}

	p3 := ParseAccelerator("Alt+F12")
	if p3.Key != "F12" || p3.Modifiers&ModAlt == 0 {
		t.Fatalf("Alt+F12 parse mismatch: %+v", p3)
	}
}

func TestMenuTreeCheckItemsAndEvents(t *testing.T) {
	be := newMockBackend()
	m := New(MenuOptions{ID: "main-menu", Backend: be})

	openItem := NewMenuItem(MenuItemOptions{ID: "open", Text: "Open", Accelerator: "CommandOrControl+O"})
	autoSave := NewCheckMenuItem(CheckMenuItemOptions{ID: "autosave", Text: "Auto Save", Checked: false})
	sep := Separator()
	quit := Quit("Quit App")

	fileSub := NewSubmenu(SubmenuOptions{
		ID:    "file",
		Text:  "File",
		Items: []Item{openItem, autoSave, sep, quit},
	})

	if err := m.Append(fileSub); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := m.SetAsAppMenu(); err != nil {
		t.Fatalf("SetAsAppMenu: %v", err)
	}
	if be.appMenu != m {
		t.Fatal("expected SetAsAppMenu to register m on backend")
	}

	// Verify nested Get lookup.
	if got := m.Get("autosave"); got != autoSave {
		t.Fatalf("Get(autosave) = %v, want autoSave", got)
	}

	// Verify live mutation notifies backend.
	if err := openItem.SetText("Open File..."); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	if openItem.Text() != "Open File..." {
		t.Fatalf("Text() = %q", openItem.Text())
	}
	if err := openItem.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if openItem.IsEnabled() {
		t.Fatal("expected openItem disabled")
	}

	var events []Event
	m.OnEvent(func(ev Event) {
		events = append(events, ev)
	})

	// Disabled item click must be ignored.
	m.DispatchClick("open")
	if len(events) != 0 {
		t.Fatalf("disabled item emitted event: %+v", events)
	}

	// Enabled check item click toggles checked state and fires event.
	m.DispatchClick("autosave")
	if !autoSave.IsChecked() {
		t.Fatal("expected autosave to toggle to true")
	}
	if len(events) != 1 || events[0].ID != "autosave" || events[0].Checked == nil || !*events[0].Checked {
		t.Fatalf("unexpected events: %+v", events)
	}

	// Prepend, Insert, Remove ordering.
	a := NewMenuItem(MenuItemOptions{ID: "a", Text: "A"})
	bItem := NewMenuItem(MenuItemOptions{ID: "b", Text: "B"})
	if err := m.Prepend(a); err != nil {
		t.Fatalf("Prepend: %v", err)
	}
	if err := m.Insert(1, bItem); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	items := m.Items()
	if len(items) != 3 || items[0].ID() != "a" || items[1].ID() != "b" || items[2].ID() != "file" {
		t.Fatalf("unexpected item order: %+v", items)
	}
	if err := m.Remove(bItem); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if len(m.Items()) != 2 {
		t.Fatalf("len after remove = %d, want 2", len(m.Items()))
	}
}

func TestMenuPluginIPCCommands(t *testing.T) {
	be := newMockBackend()
	app := newMockApp()
	p := NewPlugin(WithBackend(be))
	if err := p.Register(app); err != nil {
		t.Fatalf("Register: %v", err)
	}

	invoke := func(cmd string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		resp := app.router.Handle(context.Background(), core.InvokeRequest{
			ID:   "1",
			Cmd:  cmd,
			Args: raw,
		})
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
		return resp.Data
	}

	// Create MenuItem, CheckMenuItem, PredefinedMenuItem, Submenu, and Menu via IPC.
	miRes := invoke(CmdNew, map[string]any{
		"kind": "MenuItem",
		"options": map[string]any{
			"id":          "new-doc",
			"text":        "New Document",
			"accelerator": "CommandOrControl+N",
		},
	}).([]any)
	miRID := miRes[0].(uint64)

	chkRes := invoke(CmdNew, map[string]any{
		"kind": "Check",
		"options": map[string]any{
			"id":      "word-wrap",
			"text":    "Word Wrap",
			"checked": true,
		},
	}).([]any)
	chkRID := chkRes[0].(uint64)

	preRes := invoke(CmdNew, map[string]any{
		"kind": "Predefined",
		"options": map[string]any{
			"item": "Separator",
		},
	}).([]any)
	preRID := preRes[0].(uint64)

	menuRes := invoke(CmdNew, map[string]any{
		"kind": "Menu",
		"options": map[string]any{
			"id": "root",
		},
	}).([]any)
	menuRID := menuRes[0].(uint64)

	// Append, Prepend, Insert, Items, Get, Remove.
	invoke(CmdAppend, map[string]any{
		"rid":   menuRID,
		"kind":  "Menu",
		"items": []any{[]any{miRID, "MenuItem"}, []any{preRID, "Predefined"}},
	})
	invoke(CmdPrepend, map[string]any{
		"rid":   menuRID,
		"kind":  "Menu",
		"items": []any{[]any{chkRID, "Check"}},
	})

	itemsRes := invoke(CmdItems, map[string]any{"rid": menuRID, "kind": "Menu"}).([][]any)
	if len(itemsRes) != 3 || itemsRes[0][1] != "word-wrap" || itemsRes[1][1] != "new-doc" {
		t.Fatalf("unexpected items list: %+v", itemsRes)
	}

	// What a command finds is a new resource for the same item.
	gotRes := invoke(CmdGet, map[string]any{"rid": menuRID, "kind": "Menu", "id": "new-doc"}).([]any)
	if gotRes[0].(uint64) == miRID || invoke(CmdText, map[string]any{"rid": gotRes[0], "kind": "MenuItem"}) != "New Document" || gotRes[2].(string) != "MenuItem" {
		t.Fatalf("unexpected get result: %+v", gotRes)
	}

	// Text, Enabled, Checked getters & setters.
	if got := invoke(CmdText, map[string]any{"kind": "MenuItem", "rid": miRID}).(string); got != "New Document" {
		t.Fatalf("text = %q", got)
	}
	invoke(CmdSetText, map[string]any{"kind": "MenuItem", "rid": miRID, "text": "New File"})
	if got := invoke(CmdText, map[string]any{"kind": "MenuItem", "rid": miRID}).(string); got != "New File" {
		t.Fatalf("text after set = %q", got)
	}

	if got := invoke(CmdIsEnabled, map[string]any{"kind": "MenuItem", "rid": miRID}).(bool); !got {
		t.Fatal("expected enabled=true")
	}
	invoke(CmdSetEnabled, map[string]any{"kind": "MenuItem", "rid": miRID, "enabled": false})
	if got := invoke(CmdIsEnabled, map[string]any{"kind": "MenuItem", "rid": miRID}).(bool); got {
		t.Fatal("expected enabled=false")
	}

	if got := invoke(CmdIsChecked, map[string]any{"rid": chkRID}).(bool); !got {
		t.Fatal("expected checked=true")
	}
	invoke(CmdSetChecked, map[string]any{"rid": chkRID, "checked": false})
	if got := invoke(CmdIsChecked, map[string]any{"rid": chkRID}).(bool); got {
		t.Fatal("expected checked=false")
	}

	// Popup, SetAsAppMenu, SetAsWindowMenu.
	invoke(CmdPopup, map[string]any{"kind": "Menu", "rid": menuRID, "at": map[string]any{"x": 100, "y": 200}})
	if be.popupCount != 1 || be.lastPopupPos == nil || be.lastPopupPos.X != 100 {
		t.Fatalf("unexpected popup state: count=%d pos=%+v", be.popupCount, be.lastPopupPos)
	}
	invoke(CmdSetAsAppMenu, map[string]any{"rid": menuRID})
	invoke(CmdSetAsWindowMenu, map[string]any{"rid": menuRID, "window": "main"})
	if be.windowMenus["main"] == nil {
		t.Fatal("expected window menu to be set for main")
	}

	// Emit tauri://menu-event when item clicked.
	managedMenu, ok := p.MenuByRID(menuRID)
	if !ok {
		t.Fatal("MenuByRID failed")
	}
	managedMenu.DispatchClick("word-wrap")
	app.mu.Lock()
	emitted := append([]emittedEvent(nil), app.emitted...)
	app.mu.Unlock()
	if len(emitted) != 1 || emitted[0].name != EventMenuEvent {
		t.Fatalf("expected %s emission, got %+v", EventMenuEvent, emitted)
	}

	// Remove item.
	invoke(CmdRemove, map[string]any{"kind": "Menu", "rid": menuRID, "item": []any{preRID, "Predefined"}})
	afterRemove := invoke(CmdItems, map[string]any{"rid": menuRID, "kind": "Menu"}).([][]any)
	if len(afterRemove) != 2 {
		t.Fatalf("len after remove = %d, want 2", len(afterRemove))
	}
}

func TestPopupSubmenuKeepsItemsOwnedByInstalledMenu(t *testing.T) {
	be := newMockBackend()
	p := NewPlugin(WithBackend(be))
	child := NewMenuItem(MenuItemOptions{ID: "child", Text: "Child"})
	sub := NewSubmenu(SubmenuOptions{ID: "sub", Text: "Sub", Items: []Item{child}})
	root := New(MenuOptions{ID: "root", Items: []Item{sub}, Backend: be})
	p.RegisterMenu(root)
	p.noWebview.Set(sub.RID(), sub)
	if _, err := root.NativeHandle(); err != nil {
		t.Fatalf("NativeHandle: %v", err)
	}

	payload, _ := json.Marshal(map[string]any{"rid": sub.RID(), "kind": "Submenu"})
	if _, err := p.handlePopup(context.Background(), payload); err != nil {
		t.Fatalf("popup submenu: %v", err)
	}
	if got := child.ownerMenu(); got != root {
		t.Fatalf("child owner after submenu popup = %p, want installed root menu %p", got, root)
	}

	be.mu.Lock()
	before := len(be.updatedItems)
	be.mu.Unlock()
	if err := child.SetText("Renamed"); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	be.mu.Lock()
	after := len(be.updatedItems)
	be.mu.Unlock()
	if after != before+1 {
		t.Fatalf("SetText after submenu popup did not reach the native backend (updates %d -> %d)", before, after)
	}
}

func TestPopupPositionAcceptsFlatAndTaggedShapes(t *testing.T) {
	cases := []struct {
		raw  string
		want PopupPosition
	}{
		{`{"x":10,"y":20}`, PopupPosition{X: 10, Y: 20}},
		{`{"type":"Logical","x":10,"y":20}`, PopupPosition{X: 10, Y: 20}},
		{`{"type":"Physical","x":30,"y":40}`, PopupPosition{X: 30, Y: 40, Physical: true}},
		{`{"Logical":{"x":1.5,"y":2.5}}`, PopupPosition{X: 1.5, Y: 2.5}},
		{`{"Physical":{"x":3,"y":4}}`, PopupPosition{X: 3, Y: 4, Physical: true}},
	}
	for _, tc := range cases {
		var got PopupPosition
		if err := json.Unmarshal([]byte(tc.raw), &got); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("unmarshal %s = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
	var bad PopupPosition
	if err := json.Unmarshal([]byte(`{"foo":1}`), &bad); err == nil {
		t.Fatal("expected error for popup position without coordinates")
	}
}

type nsAppRoleBackend struct {
	*mockBackend
	roles map[NSAppMenuRole]string
}

func (b *nsAppRoleBackend) SetSubmenuNSAppRole(_ *Menu, sub *Submenu, role NSAppMenuRole) error {
	b.roles[role] = sub.ID()
	return nil
}

// muda/Tauri expose Submenu.setAsWindowsMenuForNSApp / setAsHelpMenuForNSApp and the
// Services and BringAllToFront predefined items; Gouri had none of them.
func TestPredefinedServicesBringAllToFrontAndNSAppSubmenuCommands(t *testing.T) {
	if got := normalizePredefinedKind("Services"); got != PredefinedServices {
		t.Fatalf("normalizePredefinedKind(Services) = %q", got)
	}
	if got := normalizePredefinedKind("BringAllToFront"); got != PredefinedBringAllToFront {
		t.Fatalf("normalizePredefinedKind(BringAllToFront) = %q", got)
	}
	if got := defaultPredefinedText(PredefinedBringAllToFront); got != "Bring All to Front" {
		t.Fatalf("BringAllToFront text = %q", got)
	}

	be := &nsAppRoleBackend{mockBackend: newMockBackend(), roles: map[NSAppMenuRole]string{}}
	app := newMockApp()
	p := NewPlugin(WithBackend(be))
	if err := p.Register(app); err != nil {
		t.Fatal(err)
	}
	win := NewSubmenu(SubmenuOptions{ID: "window", Text: "Window", Items: []Item{
		NewPredefinedMenuItem(PredefinedBringAllToFront, ""),
	}})
	help := NewSubmenu(SubmenuOptions{ID: "help", Text: "Help"})
	root := New(MenuOptions{ID: "app", Items: []Item{win, help}, Backend: be})
	p.RegisterMenu(root)
	for _, res := range []resource{win, help, root} {
		p.noWebview.Set(res.RID(), res)
	}

	for cmd, sub := range map[string]*Submenu{CmdSetAsWindowsMenuForNSApp: win, CmdSetAsHelpMenuForNSApp: help} {
		raw, _ := json.Marshal(map[string]any{"rid": sub.RID()})
		resp := app.router.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
		if !resp.OK {
			t.Fatalf("%s failed: %s", cmd, resp.Error)
		}
	}
	if be.roles[NSAppWindowsMenu] != "window" || be.roles[NSAppHelpMenu] != "help" {
		t.Fatalf("NSApp roles = %v, want windows=window help=help", be.roles)
	}

	raw, _ := json.Marshal(map[string]any{"rid": root.RID()})
	if resp := app.router.Handle(context.Background(), core.InvokeRequest{ID: "2", Cmd: CmdSetAsWindowsMenuForNSApp, Args: raw}); resp.OK {
		t.Fatal("set_as_windows_menu_for_nsapp on a top-level Menu must be rejected")
	}
}

// muda's default accelerators for these predefined items (predefined.rs).
func TestPredefinedAcceleratorsMatchMuda(t *testing.T) {
	cases := map[PredefinedKind]string{
		PredefinedHideOthers: "CommandOrControl+Alt+H",
		PredefinedFullscreen: "Control+Super+F",
		PredefinedHide:       "CommandOrControl+H",
	}
	for kind, want := range cases {
		if got := defaultPredefinedAccelerator(kind); got != want {
			t.Fatalf("accelerator(%s) = %q, want %q", kind, got, want)
		}
	}
}
