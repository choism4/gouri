package linux

import (
	"bytes"
	"image/png"
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestParseTextURIList(t *testing.T) {
	raw := []byte("# comment line\r\nfile:///tmp/hello%20world.txt\r\nhttps://example.com/ignored\r\nfile:///var/data/notes.md\r\n\r\n")
	got := ParseTextURIList(raw)
	want := []string{"/tmp/hello world.txt", "/var/data/notes.md"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTextURIList = %v, want %v", got, want)
	}

	if empty := ParseTextURIList(nil); len(empty) != 0 {
		t.Fatalf("ParseTextURIList(nil) = %v, want empty", empty)
	}
}

func TestNormalizeWindowTheme(t *testing.T) {
	dark, isDef, err := NormalizeWindowTheme("Dark")
	if err != nil || !dark || isDef {
		t.Fatalf("NormalizeWindowTheme(Dark) = (%v, %v, %v)", dark, isDef, err)
	}
	dark, isDef, err = NormalizeWindowTheme("light")
	if err != nil || dark || isDef {
		t.Fatalf("NormalizeWindowTheme(light) = (%v, %v, %v)", dark, isDef, err)
	}
	dark, isDef, err = NormalizeWindowTheme("  ")
	if err != nil || dark || !isDef {
		t.Fatalf("NormalizeWindowTheme('') = (%v, %v, %v)", dark, isDef, err)
	}
	if _, _, err := NormalizeWindowTheme("sepia"); err == nil {
		t.Fatalf("expected error for invalid theme")
	}
}

func TestDecodeGDKWindowState(t *testing.T) {
	min, max, fs := DecodeGDKWindowState(gdkWindowStateIconified | gdkWindowStateFullscreen)
	if !min || max || !fs {
		t.Fatalf("DecodeGDKWindowState = (%v, %v, %v), want (true, false, true)", min, max, fs)
	}
	min, max, fs = DecodeGDKWindowState(gdkWindowStateMaximized)
	if min || !max || fs {
		t.Fatalf("DecodeGDKWindowState = (%v, %v, %v), want (false, true, false)", min, max, fs)
	}
}

func TestCallBoolCallbackSafeRecoversPanic(t *testing.T) {
	if got := callBoolCallbackSafe(nil, "panic_test", true, func() bool { panic("oops") }); !got {
		t.Fatalf("expected fallback true on panic")
	}
	if got := callBoolCallbackSafe(nil, "ok_test", true, func() bool { return false }); got {
		t.Fatalf("expected false, got true")
	}
}

func TestDragDropControllerDropSequence(t *testing.T) {
	var c dragDropController
	pos := func(x, y float64) DragDropPosition { return DragDropPosition{X: x, Y: y} }

	if ev := c.motion(pos(1, 2)); len(ev) != 0 {
		t.Fatalf("motion before data must not emit, got %v", ev)
	}
	ev := c.dataReceived([]string{"/tmp/a.txt"})
	if len(ev) != 1 || ev[0].Name != "tauri://drag-enter" {
		t.Fatalf("dataReceived = %v, want drag-enter", ev)
	}
	if p := ev[0].Payload.(DragDropPayload); p.Position != pos(1, 2) || !reflect.DeepEqual(p.Paths, []string{"/tmp/a.txt"}) {
		t.Fatalf("drag-enter payload = %+v", p)
	}
	ev = c.motion(pos(3, 4))
	if len(ev) != 1 || ev[0].Name != "tauri://drag-over" || ev[0].Payload.(DragOverPayload).Position != pos(3, 4) {
		t.Fatalf("motion = %v, want drag-over at 3,4", ev)
	}
	// GTK sends drag-leave right before drag-drop.
	if !c.leave() {
		t.Fatalf("leave must schedule an idle check while a drag is active")
	}
	handled, ev := c.drop(pos(5, 6))
	if !handled || len(ev) != 1 || ev[0].Name != "tauri://drag-drop" {
		t.Fatalf("drop = (%v, %v), want handled drag-drop", handled, ev)
	}
	if p := ev[0].Payload.(DragDropPayload); p.Position != pos(5, 6) || len(p.Paths) != 1 {
		t.Fatalf("drag-drop payload = %+v", p)
	}
	if ev := c.leaveIdle(); len(ev) != 0 {
		t.Fatalf("leave idle after a drop must not emit drag-leave, got %v", ev)
	}
}

func TestDragDropControllerLeaveWithoutDrop(t *testing.T) {
	var c dragDropController
	c.dataReceived([]string{"/tmp/a.txt"})
	if !c.leave() {
		t.Fatalf("leave must schedule an idle check")
	}
	ev := c.leaveIdle()
	if len(ev) != 1 || ev[0].Name != "tauri://drag-leave" {
		t.Fatalf("leaveIdle = %v, want drag-leave", ev)
	}
	if handled, ev := c.drop(DragDropPosition{}); handled || len(ev) != 0 {
		t.Fatalf("drop after leave must be left to WebKit, got (%v, %v)", handled, ev)
	}
	if c.leave() {
		t.Fatalf("leave with no active drag must not schedule anything")
	}
}

func TestDragDropControllerIgnoresNonFileDrags(t *testing.T) {
	var c dragDropController
	if ev := c.dataReceived(nil); len(ev) != 0 {
		t.Fatalf("non-file data must not start a drag session, got %v", ev)
	}
	if handled, _ := c.drop(DragDropPosition{}); handled {
		t.Fatalf("drop of non-file data must be left to WebKit")
	}
}

func TestGeometryScaleConversions(t *testing.T) {
	for _, tc := range []struct {
		logical int
		scale   float64
		phys    int
	}{{400, 1, 400}, {400, 2, 800}, {-37, 2, -74}, {3, 3, 9}} {
		if got := logicalToPhysical(tc.logical, tc.scale); got != tc.phys {
			t.Fatalf("logicalToPhysical(%d, %v) = %d, want %d", tc.logical, tc.scale, got, tc.phys)
		}
		if got := physicalToLogical(tc.phys, tc.scale); int(got) != tc.logical {
			t.Fatalf("physicalToLogical(%d, %v) = %d, want %d", tc.phys, tc.scale, got, tc.logical)
		}
	}
	// Odd physical values round to the nearest logical pixel like tao.
	if got := physicalToLogical(801, 2); got != 401 {
		t.Fatalf("physicalToLogical(801, 2) = %d, want 401", got)
	}
	if got := logicalToPhysical(10, 0); got != 10 {
		t.Fatalf("zero scale must fall back to 1, got %d", got)
	}
}

func TestGTKMenuItemAccelerator(t *testing.T) {
	for _, tc := range []struct {
		role, accel string
		want        string
		register    bool
	}{
		{"", "CmdOrCtrl+Shift+K", "<Control><Shift>k", true},
		{"undo", "", "<Control>z", true},
		{"redo", "", "<Control>y", true},
		{"copy", "", "<Control>c", false},
		{"paste", "CmdOrCtrl+V", "<Control>v", false},
		{"selectall", "", "<Control>a", false},
		{"quit", "CmdOrCtrl+Q", "<Control>q", true},
		{"quit", "", "", false},
		{"", "", "", false},
		{"minimize", "", "<Control>m", true},
		{"close", "CmdOrCtrl+W", "<Control>w", true},
		// Roles that do nothing on Linux keep their keys free (muda creates
		// no item for them on GTK).
		{"hide", "Cmd+H", "", false},
		{"hideothers", "Alt+Cmd+H", "", false},
		{"showall", "Cmd+Shift+H", "", false},
		{"about", "CmdOrCtrl+I", "", false},
		{"services", "Cmd+S", "", false},
	} {
		got, register := gtkMenuItemAccelerator(tc.role, tc.accel, tc.role == "")
		if got != tc.want || register != tc.register {
			t.Fatalf("gtkMenuItemAccelerator(%q, %q) = (%q, %v), want (%q, %v)", tc.role, tc.accel, got, register, tc.want, tc.register)
		}
	}
	// A no-op role with an ID still reaches the menu handler, so it keeps its accelerator.
	if got, register := gtkMenuItemAccelerator("hide", "Cmd+H", true); got != "<Control>h" || !register {
		t.Fatalf("hide with an ID = (%q, %v), want registered", got, register)
	}
	for role, cmd := range map[string]string{"undo": "Undo", "redo": "Redo", "cut": "Cut", "copy": "Copy", "paste": "Paste", "selectall": "SelectAll"} {
		if got, ok := gtkEditingCommand(role); !ok || got != cmd {
			t.Fatalf("gtkEditingCommand(%q) = (%q, %v), want %q", role, got, ok, cmd)
		}
	}
	if _, ok := gtkEditingCommand("quit"); ok {
		t.Fatalf("quit is not an editing command")
	}
}

func TestResolveLinuxAppIdentityAndEncodeIconRGBAToPNG(t *testing.T) {
	prg, name := ResolveLinuxAppIdentity(core.Config{
		Identifier:  "  com.example.linux-app  ",
		ProductName: "  Linux Sample  ",
	})
	if prg != "com.example.linux-app" || name != "Linux Sample" {
		t.Fatalf("ResolveLinuxAppIdentity = (%q, %q), want (com.example.linux-app, Linux Sample)", prg, name)
	}

	rgba := []byte{
		0xFF, 0x00, 0x00, 0xFF,
		0x00, 0xFF, 0x00, 0x80,
		0x00, 0x00, 0xFF, 0xFF,
		0x10, 0x20, 0x30, 0x00,
	}
	pngBytes, err := EncodeIconRGBAToPNG(rgba, 2, 2)
	if err != nil {
		t.Fatalf("EncodeIconRGBAToPNG() error: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width != 2 || cfg.Height != 2 {
		t.Fatalf("encoded PNG config = (%+v, %v), want 2x2", cfg, err)
	}

	if _, err := EncodeIconRGBAToPNG(rgba, 0, 2); err == nil {
		t.Fatalf("EncodeIconRGBAToPNG(0x2) expected error")
	}
	if _, err := EncodeIconRGBAToPNG(rgba[:8], 2, 2); err == nil {
		t.Fatalf("EncodeIconRGBAToPNG(short buffer) expected error")
	}
}
