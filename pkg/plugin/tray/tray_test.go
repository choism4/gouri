package tray

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

type mockTrayState struct {
	title    string
	tooltip  string
	icon     []byte
	template bool
	menu     *menu.Menu
	visible  bool
	removed  bool
}

type mockTrayBackend struct {
	mu     sync.Mutex
	next   atomic.Uintptr
	states map[uintptr]*mockTrayState
}

func newMockTrayBackend() *mockTrayBackend {
	return &mockTrayBackend{states: make(map[uintptr]*mockTrayState)}
}

func (b *mockTrayBackend) Create(icon *TrayIcon) (uintptr, error) {
	h := b.next.Add(1)
	b.mu.Lock()
	b.states[h] = &mockTrayState{
		title:    icon.Title(),
		tooltip:  icon.Tooltip(),
		icon:     icon.Icon(),
		template: icon.IsIconAsTemplate(),
		menu:     icon.Menu(),
		visible:  icon.IsVisible(),
	}
	b.mu.Unlock()
	return h, nil
}

func (b *mockTrayBackend) SetTitle(h uintptr, title string) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.title = title
	}
	b.mu.Unlock()
	return nil
}

func (b *mockTrayBackend) SetTooltip(h uintptr, tooltip string) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.tooltip = tooltip
	}
	b.mu.Unlock()
	return nil
}

func (b *mockTrayBackend) SetIcon(h uintptr, pngBytes []byte, tmpl bool) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.icon = append([]byte(nil), pngBytes...)
		st.template = tmpl
	}
	b.mu.Unlock()
	return nil
}

func (b *mockTrayBackend) SetIconAsTemplate(h uintptr, tmpl bool) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.template = tmpl
	}
	b.mu.Unlock()
	return nil
}

func (b *mockTrayBackend) SetMenu(h uintptr, m *menu.Menu) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.menu = m
	}
	b.mu.Unlock()
	return nil
}

func (b *mockTrayBackend) SetVisible(h uintptr, vis bool) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.visible = vis
	}
	b.mu.Unlock()
	return nil
}

func (b *mockTrayBackend) Remove(h uintptr) error {
	b.mu.Lock()
	if st := b.states[h]; st != nil {
		st.removed = true
		st.visible = false
	}
	b.mu.Unlock()
	return nil
}

type mockApp struct {
	mu      sync.Mutex
	router  *ipc.Router
	emitted []struct {
		name    string
		payload any
	}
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
	a.emitted = append(a.emitted, struct {
		name    string
		payload any
	}{name: event, payload: payload})
	a.mu.Unlock()
	return nil
}

type noopMenuBackend struct{}

func (noopMenuBackend) SyncMenu(*menu.Menu) (uintptr, error)                { return 1, nil }
func (noopMenuBackend) SetAsAppMenu(*menu.Menu) error                       { return nil }
func (noopMenuBackend) SetAsWindowMenu(*menu.Menu, string) error            { return nil }
func (noopMenuBackend) Popup(*menu.Menu, string, *menu.PopupPosition) error { return nil }
func (noopMenuBackend) UpdateItem(menu.Item) error                          { return nil }
func (noopMenuBackend) DestroyMenu(uintptr) error                           { return nil }

func TestTrayIconLifecycleAndCallbacks(t *testing.T) {
	be := newMockTrayBackend()
	m := menu.New(menu.MenuOptions{
		ID:      "tray-menu",
		Backend: noopMenuBackend{},
		Items: []menu.Item{
			menu.NewMenuItem(menu.MenuItemOptions{ID: "show", Text: "Show Window"}),
		},
	})

	pngStub := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	icon, err := New(Options{
		ID:             "main-tray",
		Title:          "Ready",
		Tooltip:        "Gouri Tray",
		Icon:           pngStub,
		IconAsTemplate: true,
		Menu:           m,
		Backend:        be,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var clicked []Event
	icon.OnClick(func(ev Event) { clicked = append(clicked, ev) })

	var menuClicks []menu.Event
	icon.OnMenuItemClick(func(ev menu.Event) { menuClicks = append(menuClicks, ev) })

	icon.DispatchClick("Left", "Up")
	if len(clicked) != 1 || clicked[0].ID != "main-tray" || clicked[0].Button != "Left" {
		t.Fatalf("unexpected click events: %+v", clicked)
	}

	m.DispatchClick("show")
	if len(menuClicks) != 1 || menuClicks[0].ID != "show" {
		t.Fatalf("unexpected menu item clicks: %+v", menuClicks)
	}

	if err := icon.SetTitle("Busy"); err != nil {
		t.Fatal(err)
	}
	if err := icon.SetTooltip("Syncing..."); err != nil {
		t.Fatal(err)
	}
	if err := icon.SetIconAsTemplate(false); err != nil {
		t.Fatal(err)
	}
	if err := icon.SetVisible(false); err != nil {
		t.Fatal(err)
	}
	if icon.IsVisible() {
		t.Fatal("expected IsVisible == false")
	}

	if err := icon.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := icon.SetTitle("After remove"); err == nil {
		t.Fatal("expected error mutating removed tray icon")
	}
}

func TestTrayPluginIPCCommands(t *testing.T) {
	be := newMockTrayBackend()
	app := newMockApp()
	mp := menu.NewPlugin(menu.WithBackend(noopMenuBackend{}))
	if err := mp.Register(app); err != nil {
		t.Fatal(err)
	}
	tp := NewPlugin(WithBackend(be), WithMenuPlugin(mp))
	if err := tp.Register(app); err != nil {
		t.Fatal(err)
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

	menuRes := invoke(menu.CmdNew, map[string]any{
		"kind":    "Menu",
		"options": map[string]any{"id": "ctx"},
	}).([]any)
	menuRID := menuRes[0].(uint64)

	pngBytes := []byte{137, 80, 78, 71}
	res := invoke(CmdNew, map[string]any{
		"options": map[string]any{
			"id":             "app-tray",
			"title":          "App",
			"tooltip":        "Status",
			"icon":           base64.StdEncoding.EncodeToString(pngBytes),
			"iconAsTemplate": true,
			// Tauri >= 2.2 option name; the deprecated menuOnLeftClick is also accepted.
			"showMenuOnLeftClick": false,
		},
	}).([]any)
	trayRID := res[0].(uint64)
	if res[1].(string) != "app-tray" {
		t.Fatalf("id = %v", res[1])
	}

	// get_by_id
	gotRID := invoke(CmdGetByID, map[string]any{"id": "app-tray"}).(uint64)
	if gotRID != trayRID {
		t.Fatalf("get_by_id = %d, want %d", gotRID, trayRID)
	}

	// Mutators
	invoke(CmdSetTitle, map[string]any{"rid": trayRID, "title": "Updated"})
	invoke(CmdSetTooltip, map[string]any{"rid": trayRID, "tooltip": "New Tip"})
	invoke(CmdSetIcon, map[string]any{"rid": trayRID, "icon": []int{1, 2, 3, 4}})
	invoke(CmdSetIconAsTemplate, map[string]any{"rid": trayRID, "asTemplate": false})
	invoke(CmdSetMenu, map[string]any{"rid": trayRID, "menu": []any{menuRID, "Menu"}})
	invoke(CmdSetVisible, map[string]any{"rid": trayRID, "visible": false})

	icon, ok := tp.GetByID("app-tray")
	if !ok {
		t.Fatal("GetByID failed")
	}
	if icon.Title() != "Updated" || icon.Tooltip() != "New Tip" || !bytes.Equal(icon.Icon(), []byte{1, 2, 3, 4}) {
		t.Fatalf("unexpected icon fields: title=%q tooltip=%q icon=%v", icon.Title(), icon.Tooltip(), icon.Icon())
	}
	if icon.IsIconAsTemplate() || icon.IsVisible() || icon.Menu() == nil {
		t.Fatalf("unexpected flags/menu: tmpl=%v vis=%v menu=%v", icon.IsIconAsTemplate(), icon.IsVisible(), icon.Menu())
	}
	if icon.ShowMenuOnLeftClick() {
		t.Fatal("showMenuOnLeftClick:false option was ignored")
	}
	invoke(CmdSetShowMenuOnLeftClick, map[string]any{"rid": trayRID, "onLeft": true})
	if !icon.ShowMenuOnLeftClick() {
		t.Fatal("set_show_menu_on_left_click did not enable left-click menus")
	}

	// Click emits tauri://tray-event
	icon.DispatchClick("Right", "Up")
	app.mu.Lock()
	emitted := append([]struct {
		name    string
		payload any
	}(nil), app.emitted...)
	app.mu.Unlock()
	if len(emitted) != 1 || emitted[0].name != EventTrayEvent {
		t.Fatalf("expected %s emission, got %+v", EventTrayEvent, emitted)
	}

	// remove_by_id
	invoke(CmdRemoveByID, map[string]any{"id": "app-tray"})
	if got := invoke(CmdGetByID, map[string]any{"id": "app-tray"}); got != nil {
		t.Fatalf("expected nil after remove, got %v", got)
	}
}

// Enter/Move/Leave are serialized like Tauri's TrayIconEvent: id, type, position and
// rect, with no button fields.
func TestPointerEventsSerializeLikeTauri(t *testing.T) {
	icon, err := New(Options{ID: "hover", Backend: newMockTrayBackend()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var got []Event
	icon.OnEvent(func(ev Event) { got = append(got, ev) })
	rect := &Rect{Position: Position{X: 100, Y: 0}, Size: Size{Width: 44, Height: 44}}
	for _, kind := range []EventType{EventEnter, EventMove, EventLeave} {
		icon.dispatchEvent(icon.pointerEvent(kind, &Position{X: 110, Y: 20}, rect))
	}
	if len(got) != 3 || got[0].Type != EventEnter || got[1].Type != EventMove || got[2].Type != EventLeave {
		t.Fatalf("events = %+v, want Enter, Move, Leave", got)
	}
	raw, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["button"]; ok {
		t.Errorf("Enter payload has a button field: %s", raw)
	}
	if m["id"] != "hover" || m["type"] != "Enter" || m["position"] == nil || m["rect"] == nil {
		t.Errorf("Enter payload = %s, want id, type, position and rect", raw)
	}
}

// OnClick handlers get only clicks; OnEvent handlers and IPC listeners get every event,
// like Tauri where on_tray_icon_event and the JS action see Enter/Move/Leave too.
func TestHoverEventsDoNotReachClickHandlers(t *testing.T) {
	icon, err := New(Options{ID: "split", Backend: newMockTrayBackend()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var clicks, all, emitted []EventType
	icon.OnClick(func(ev Event) { clicks = append(clicks, ev.Type) })
	icon.OnEvent(func(ev Event) { all = append(all, ev.Type) })
	icon.mu.Lock()
	icon.onEmit = func(ev Event) { emitted = append(emitted, ev.Type) }
	icon.mu.Unlock()
	for _, ev := range []Event{
		icon.pointerEvent(EventEnter, nil, nil),
		icon.clickEvent("Left", "Up", nil, nil),
		icon.pointerEvent(EventMove, nil, nil),
		icon.pointerEvent(EventLeave, nil, nil),
	} {
		icon.dispatchEvent(ev)
	}
	if len(clicks) != 1 || clicks[0] != EventClick {
		t.Fatalf("OnClick got %v, want only the Click", clicks)
	}
	want := []EventType{EventEnter, EventClick, EventMove, EventLeave}
	if fmt.Sprint(all) != fmt.Sprint(want) || fmt.Sprint(emitted) != fmt.Sprint(want) {
		t.Fatalf("OnEvent got %v, IPC got %v, want %v for both", all, emitted, want)
	}
}

// Native events are handed over without blocking the main thread but must reach the
// handlers in the order the OS reported them (one goroutine per event reordered them).
func TestQueuedEventsKeepTheirOrder(t *testing.T) {
	icon, err := New(Options{ID: "order", Backend: newMockTrayBackend()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const n = 2000
	done := make(chan struct{})
	var got []float64
	icon.OnEvent(func(ev Event) {
		got = append(got, ev.Position.X)
		if len(got) == n {
			close(done)
		}
	})
	kinds := []EventType{EventEnter, EventMove, EventMove, EventLeave}
	for i := 0; i < n; i++ {
		if i%50 == 0 {
			runtime.Gosched()
		}
		icon.enqueueEvent(icon.pointerEvent(kinds[i%len(kinds)], &Position{X: float64(i)}, nil))
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("got %d of %d events", len(got), n)
	}
	for i, x := range got {
		if x != float64(i) {
			t.Fatalf("event %d delivered as #%d; events were reordered", int(x), i)
		}
	}
}

func TestMenuForwarderLifetime(t *testing.T) {
	m := menu.New(menu.MenuOptions{Items: []menu.Item{menu.NewMenuItem(menu.MenuItemOptions{ID: "open"})}})
	icon, err := New(Options{Backend: newMockTrayBackend(), Menu: m})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	icon.OnMenuItemClick(func(menu.Event) { calls++ })
	if err := icon.SetMenu(m); err != nil {
		t.Fatal(err)
	}
	m.DispatchClick("open")
	if calls != 1 {
		t.Errorf("one click produced %d calls", calls)
	}
	if err := icon.SetMenu(nil); err != nil {
		t.Fatal(err)
	}
	m.DispatchClick("open")
	if calls != 1 {
		t.Errorf("detached menu still fires: %d", calls)
	}
	if err := icon.SetMenu(m); err != nil {
		t.Fatal(err)
	}
	if err := icon.Remove(); err != nil {
		t.Fatal(err)
	}
	m.DispatchClick("open")
	if calls != 1 {
		t.Errorf("removed tray still fires: %d", calls)
	}
}
