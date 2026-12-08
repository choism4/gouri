package global_shortcut

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type mockShortcutBackend struct {
	mu         sync.Mutex
	registered map[uint32]Accelerator
	callbacks  map[uint32]func(ShortcutState)
}

func newMockShortcutBackend() *mockShortcutBackend {
	return &mockShortcutBackend{
		registered: make(map[uint32]Accelerator),
		callbacks:  make(map[uint32]func(ShortcutState)),
	}
}

func (b *mockShortcutBackend) Register(id uint32, accel Accelerator, onTrigger func(ShortcutState)) error {
	b.mu.Lock()
	b.registered[id] = accel
	b.callbacks[id] = onTrigger
	b.mu.Unlock()
	return nil
}

func (b *mockShortcutBackend) Unregister(id uint32) error {
	b.mu.Lock()
	delete(b.registered, id)
	delete(b.callbacks, id)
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

func TestParseAcceleratorCanonical(t *testing.T) {
	macAcc, err := ParseAcceleratorForOS("CommandOrControl+Shift+V", "darwin")
	if err != nil {
		t.Fatalf("ParseAcceleratorForOS darwin: %v", err)
	}
	if macAcc.Canonical != "Shift+Super+V" || macAcc.MacKeyCode != 0x09 || macAcc.WinVKCode != 0x56 {
		t.Fatalf("unexpected darwin accelerator: %+v", macAcc)
	}

	winAcc, err := ParseAcceleratorForOS("CommandOrControl+Shift+V", "windows")
	if err != nil {
		t.Fatalf("ParseAcceleratorForOS windows: %v", err)
	}
	if winAcc.Canonical != "Control+Shift+V" {
		t.Fatalf("unexpected windows canonical: %q", winAcc.Canonical)
	}

	for _, tc := range []struct {
		in      string
		wantKey string
	}{
		{"Alt+Space", "Space"},
		{"Super+K", "K"},
		{"Ctrl+F1", "F1"},
		{"Shift+F12", "F12"},
		{"Cmd++", "Equal"},
	} {
		a, err := ParseAccelerator(tc.in)
		if err != nil {
			t.Fatalf("ParseAccelerator(%q): %v", tc.in, err)
		}
		if a.Key != tc.wantKey {
			t.Errorf("ParseAccelerator(%q).Key = %q, want %q", tc.in, a.Key, tc.wantKey)
		}
	}

	if _, err := ParseAccelerator("InvalidMod+K"); err == nil {
		t.Fatal("expected error for invalid modifier")
	}
	if _, err := ParseAccelerator("Ctrl+NotAKey"); err == nil {
		t.Fatal("expected error for invalid key")
	}
}

func TestGlobalShortcutPluginAndIPC(t *testing.T) {
	be := newMockShortcutBackend()
	app := newMockApp()
	p := New(WithBackend(be))
	if err := p.Register(app); err != nil {
		t.Fatal(err)
	}

	var triggered []ShortcutEvent
	if err := p.RegisterShortcut("Alt+Space", func(ev ShortcutEvent) {
		triggered = append(triggered, ev)
	}); err != nil {
		t.Fatalf("RegisterShortcut: %v", err)
	}

	if ok, err := p.IsRegistered("Option+Space"); err != nil || !ok {
		t.Fatalf("expected Option+Space alias to be registered, ok=%v err=%v", ok, err)
	}

	if !p.Trigger("Alt+Space", StatePressed) {
		t.Fatal("Trigger returned false")
	}
	if len(triggered) != 1 || triggered[0].State != StatePressed {
		t.Fatalf("unexpected triggered events: %+v", triggered)
	}

	app.mu.Lock()
	emittedCount := len(app.emitted)
	lastEventName := ""
	if emittedCount > 0 {
		lastEventName = app.emitted[emittedCount-1].name
	}
	app.mu.Unlock()
	if emittedCount != 1 || lastEventName != EventGlobalShortcut {
		t.Fatalf("expected %s event emission, got count=%d name=%q", EventGlobalShortcut, emittedCount, lastEventName)
	}

	// IPC commands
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

	invoke(CmdRegister, map[string]any{"shortcut": "CommandOrControl+Shift+V"})
	if got := invoke(CmdIsRegistered, map[string]any{"shortcut": "CommandOrControl+Shift+V"}).(bool); !got {
		t.Fatal("expected shortcut registered via IPC")
	}

	invoke(CmdRegisterAll, map[string]any{"shortcuts": []string{"Super+K", "Alt+F12"}})
	if got := invoke(CmdIsRegistered, map[string]any{"shortcut": "Super+K"}).(bool); !got {
		t.Fatal("expected Super+K registered")
	}

	invoke(CmdUnregister, map[string]any{"shortcut": "Super+K"})
	if got := invoke(CmdIsRegistered, map[string]any{"shortcut": "Super+K"}).(bool); got {
		t.Fatal("expected Super+K unregistered")
	}

	invoke(CmdUnregisterAll, map[string]any{})
	if got := invoke(CmdIsRegistered, map[string]any{"shortcut": "Alt+Space"}).(bool); got {
		t.Fatal("expected all shortcuts unregistered")
	}
	if len(be.registered) != 0 {
		t.Fatalf("backend still has %d registered entries", len(be.registered))
	}
}
