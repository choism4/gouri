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

// The key names and codes follow global-hotkey (parse_key, macOS key_to_scancode,
// Windows key_to_vk), which Tauri's plugin uses. Before the fix only F1-F12 and the
// main block were accepted, so F13+, the numpad, volume and media keys were rejected.
func TestParseAcceleratorFullKeySetMatchesGlobalHotkey(t *testing.T) {
	type want struct {
		key      string
		mac      int32 // -1: no macOS key code
		media    uint32
		winVK    uint32
		modifier Modifiers
	}
	cases := map[string]want{
		"F13":                         {"F13", 0x69, 0, 0x7C, 0},
		"Shift+F16":                   {"F16", 0x6A, 0, 0x7F, ModShift},
		"F17":                         {"F17", 0x40, 0, 0x80, 0},
		"F20":                         {"F20", 0x5A, 0, 0x83, 0},
		"F21":                         {"F21", -1, 0, 0x84, 0},
		"F24":                         {"F24", -1, 0, 0x87, 0},
		"Numpad0":                     {"Numpad0", 0x52, 0, 0x60, 0},
		"Alt+Num8":                    {"Numpad8", 0x5B, 0, 0x68, ModAlt},
		"NumpadAdd":                   {"NumpadAdd", 0x45, 0, 0x6B, 0},
		"NumPlus":                     {"NumpadAdd", 0x45, 0, 0x6B, 0},
		"NumpadEnter":                 {"NumpadEnter", 0x4C, 0, 0x0D, 0},
		"NumpadEqual":                 {"NumpadEqual", 0x51, 0, 0x92, 0},
		"NumLock":                     {"NumLock", 0x47, 0, 0x90, 0},
		"Insert":                      {"Insert", 0x72, 0, 0x2D, 0},
		"CapsLock":                    {"CapsLock", 0x39, 0, 0x14, 0},
		"PrintScreen":                 {"PrintScreen", 0x46, 0, 0x2C, 0},
		"ScrollLock":                  {"ScrollLock", -1, 0, 0x91, 0},
		"Pause":                       {"Pause", -1, 0, 0x13, 0},
		"Control+Pause":               {"Pause", -1, 0, 0x03, ModControl},
		"IntlBackslash":               {"IntlBackslash", 0x0A, 0, 0xE2, 0},
		"VolumeUp":                    {"AudioVolumeUp", 0x48, 0, 0xAF, 0},
		"AudioVolumeMute":             {"AudioVolumeMute", 0x4A, 0, 0xAD, 0},
		"MediaPlayPause":              {"MediaPlayPause", -1, 16, 0xB3, 0},
		"Shift+MediaTrackPrev":        {"MediaTrackPrevious", -1, 18, 0xB1, ModShift},
		"MediaTrackNext":              {"MediaTrackNext", -1, 17, 0xB0, 0},
		"MediaFastForward":            {"MediaFastForward", -1, 19, 0, 0},
		"MediaRewind":                 {"MediaRewind", -1, 20, 0, 0},
		"MediaStop":                   {"MediaStop", -1, 0, 0xB2, 0},
		"BrowserBack":                 {"BrowserBack", -1, 0, 0xA6, 0},
		"CmdOrControl+Shift+KeyA":     {"A", 0x00, 0, 0x41, ModSuper | ModShift},
		"CommandOrCtrl+ArrowUp":       {"ArrowUp", 0x7E, 0, 0x26, ModSuper},
		"Control+Option+Super+Digit5": {"5", 0x17, 0, 0x35, ModControl | ModAlt | ModSuper},
	}
	for raw, w := range cases {
		acc, err := ParseAcceleratorForOS(raw, "darwin")
		if err != nil {
			t.Errorf("ParseAcceleratorForOS(%q): %v", raw, err)
			continue
		}
		hasMac := w.mac >= 0
		if acc.Key != w.key || acc.HasMacKeyCode != hasMac || (hasMac && acc.MacKeyCode != uint32(w.mac)) ||
			acc.MacMediaKey != w.media || acc.WinVKCode != w.winVK || acc.Modifiers != w.modifier {
			t.Errorf("%q = key %q mac %#x/%v media %d vk %#x mods %v, want %+v",
				raw, acc.Key, acc.MacKeyCode, acc.HasMacKeyCode, acc.MacMediaKey, acc.WinVKCode, acc.Modifiers, w)
		}
	}
	for _, raw := range []string{"F25", "F0", "Numpad10", "Hyper", "Ctrl+Nope"} {
		if _, err := ParseAcceleratorForOS(raw, "darwin"); err == nil {
			t.Errorf("ParseAcceleratorForOS(%q) succeeded, want unsupported key", raw)
		}
	}
}

func TestDecodeMediaKeyEvent(t *testing.T) {
	// data1 = NX_KEYTYPE << 16 | state << 8 | repeat
	for _, c := range []struct {
		data1               int64
		nx                  uint32
		pressed, wantRepeat bool
	}{
		{16<<16 | 0xA<<8, 16, true, false},
		{16<<16 | 0xB<<8, 16, false, false},
		{17<<16 | 0xA<<8 | 1, 17, true, true},
	} {
		nx, pressed, repeat := decodeMediaKeyEvent(c.data1)
		if nx != c.nx || pressed != c.pressed || repeat != c.wantRepeat {
			t.Errorf("decodeMediaKeyEvent(%#x) = %d %v %v, want %d %v %v", c.data1, nx, pressed, repeat, c.nx, c.pressed, c.wantRepeat)
		}
	}
	if got := modifiersFromNSEventFlags(1<<17 | 1<<20); got != ModShift|ModSuper {
		t.Errorf("modifiersFromNSEventFlags(shift|command) = %v", got)
	}
}
