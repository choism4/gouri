package linux

import (
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

type fakeEventKey struct {
	hw  uint16
	val RawKey
}

func (e fakeEventKey) HardwareKeycode() uint16 { return e.hw }
func (e fakeEventKey) Keyval() RawKey          { return e.val }

type fakeLinuxSys struct {
	unicode map[RawKey]rune
	keymap  uintptr
	entries map[uint32]struct {
		keys []KeymapKey
		vals []RawKey
		ok   bool
	}
	lastColorspace int32
	lastHasAlpha   bool
	lastBits       int32
	lastW, lastH   int32
	lastStride     int32
	lastRGBA       []byte
	unrefs         []uintptr
	nextPixbuf     uintptr
}

func installFakeLinuxSys(t *testing.T, f *fakeLinuxSys) *fakeLinuxSys {
	t.Helper()
	if f.unicode == nil {
		f.unicode = make(map[RawKey]rune)
	}
	if f.entries == nil {
		f.entries = make(map[uint32]struct {
			keys []KeymapKey
			vals []RawKey
			ok   bool
		})
	}
	if f.nextPixbuf == 0 {
		f.nextPixbuf = 0xCAFE
	}
	old := gdkKeySys
	gdkKeySys = f
	ClearKeyStrings()
	t.Cleanup(func() {
		gdkKeySys = old
		ClearKeyStrings()
	})
	return f
}

func (f *fakeLinuxSys) GdkKeyvalToUnicode(kv RawKey) rune {
	if r, ok := f.unicode[kv]; ok {
		return r
	}
	if kv >= 0x20 && kv <= 0x7E {
		return rune(kv)
	}
	if kv == GDKKeyReturn {
		return '\r'
	}
	if kv == GDKKeyBackSpace {
		return '\b'
	}
	if kv == GDKKeyTab {
		return '\t'
	}
	return 0
}

func (f *fakeLinuxSys) GdkKeymapGetDefault() uintptr { return f.keymap }

func (f *fakeLinuxSys) GdkKeymapGetEntriesForKeycode(keymap uintptr, keycode uint32) ([]KeymapKey, []RawKey, bool) {
	if keymap == 0 {
		return nil, nil, false
	}
	e, ok := f.entries[keycode]
	if !ok {
		return nil, nil, false
	}
	return e.keys, e.vals, e.ok
}

func (f *fakeLinuxSys) GdkPixbufCalculateRowstride(colorspace int32, hasAlpha bool, bitsPerSample, width, height int32) int32 {
	f.lastColorspace = colorspace
	f.lastHasAlpha = hasAlpha
	f.lastBits = bitsPerSample
	f.lastW = width
	f.lastH = height
	if width <= 0 || height <= 0 {
		return -1
	}
	return width * 4
}

func (f *fakeLinuxSys) GdkPixbufNewFromRGBA(rgba []byte, width, height, rowStride int32) uintptr {
	f.lastRGBA = append([]byte(nil), rgba...)
	f.lastW = width
	f.lastH = height
	f.lastStride = rowStride
	return f.nextPixbuf
}

func (f *fakeLinuxSys) GObjectUnref(obj uintptr) {
	f.unrefs = append(f.unrefs, obj)
}

func TestLinuxKeymapKeyStructLayout(t *testing.T) {
	if unsafe.Sizeof(KeymapKey{}) != 12 {
		t.Fatalf("sizeof(KeymapKey) = %d, want 12", unsafe.Sizeof(KeymapKey{}))
	}
	var k KeymapKey
	if unsafe.Offsetof(k.Keycode) != 0 || unsafe.Offsetof(k.Group) != 4 || unsafe.Offsetof(k.Level) != 8 {
		t.Fatalf("unexpected KeymapKey offsets: %d %d %d", unsafe.Offsetof(k.Keycode), unsafe.Offsetof(k.Group), unsafe.Offsetof(k.Level))
	}
}

func TestLinuxKeycodeRoundtripAndTruncation(t *testing.T) {
	var backend ScancodeBackend
	mapped := 0
	// Upstream asymmetry: these 12 scancodes are mapped in keycode_from_scancode
	// but omitted from keycode_to_scancode in tao 0.37.3.
	asymmetricFromOnly := map[uint32]bool{
		0x0089: true, // Again
		0x008A: true, // Props
		0x008B: true, // Undo
		0x008C: true, // Select
		0x008D: true, // Copy
		0x008E: true, // Open
		0x008F: true, // Paste
		0x0090: true, // Find
		0x0091: true, // Cut
		0x0092: true, // Help
		0x0097: true, // WakeUp
		0x00A9: true, // Eject
	}
	for sc := uint32(0); sc <= 0xFF; sc++ {
		kc := tao.KeyCodeFromScancode(backend, sc)
		if kc.Kind() == tao.KeyCodeKindUnidentified {
			nat, ok := kc.Native().(tao.NativeKeyCodeGtk)
			if !ok || uint32(nat.Code) != sc {
				t.Fatalf("unidentified sc=%#x got %v", sc, kc)
			}
			back, ok := kc.ToScancode(backend)
			if !ok || back != sc {
				t.Fatalf("NativeKeyCodeGtk(%#x) roundtrip got (%#x, %v)", sc, back, ok)
			}
			continue
		}
		mapped++
		back, ok := kc.ToScancode(backend)
		if asymmetricFromOnly[sc] {
			if ok || back != 0 {
				t.Fatalf("asymmetric sc=%#x -> %v expected (0, false), got (%#x, %v)", sc, kc, back, ok)
			}
			continue
		}
		if !ok || back != sc {
			t.Fatalf("sc=%#x -> %v -> (%#x, %v)", sc, kc, back, ok)
		}
	}
	if mapped < 140 {
		t.Fatalf("expected >=140 mapped scancodes, got %d", mapped)
	}
	// Non-Gtk unidentified returns (0, false).
	if sc, ok := KeyCodeToScancode(tao.NewKeyCodeUnidentified(tao.NativeKeyCodeWindows{Code: 0x1E})); ok || sc != 0 {
		t.Fatalf("Windows native keycode got (%#x, %v), want (0, false)", sc, ok)
	}
	// Pointer form of NativeKeyCodeGtk (non-nil and nil).
	gtkPtr := &tao.NativeKeyCodeGtk{Code: 0x26}
	if sc, ok := KeyCodeToScancode(tao.NewKeyCodeUnidentified(gtkPtr)); !ok || sc != 0x26 {
		t.Fatalf("*NativeKeyCodeGtk(0x26) got (%#x, %v), want (0x26, true)", sc, ok)
	}
	var nilGtk *tao.NativeKeyCodeGtk
	if sc, ok := KeyCodeToScancode(tao.NewKeyCodeUnidentified(nilGtk)); ok || sc != 0 {
		t.Fatalf("nil *NativeKeyCodeGtk got (%#x, %v), want (0, false)", sc, ok)
	}
	if sc, ok := KeyCodeToScancode(tao.NewKeyCode(tao.KeyCodeKind(999))); ok || sc != 0 {
		t.Fatalf("unknown keycode kind got (%#x, %v), want (0, false)", sc, ok)
	}
	// Out-of-range uint32 scancodes truncate to uint16 in Unidentified(NativeKeyCode::Gtk).
	if kc := KeyCodeFromScancode(0x10026); !kc.Equal(tao.NewKeyCodeUnidentified(tao.NativeKeyCodeGtk{Code: 0x0026})) {
		t.Fatalf("0x10026 got %v", kc)
	}
	if kc := KeyCodeFromScancode(0xFFFFFFFF); !kc.Equal(tao.NewKeyCodeUnidentified(tao.NativeKeyCodeGtk{Code: 0xFFFF})) {
		t.Fatalf("0xFFFFFFFF got %v", kc)
	}
}

func TestLinuxMakeKeyEventQuirksAndModifiers(t *testing.T) {
	f := installFakeLinuxSys(t, &fakeLinuxSys{keymap: 0x1})
	f.entries[0x26] = struct {
		keys []KeymapKey
		vals []RawKey
		ok   bool
	}{
		keys: []KeymapKey{{0x26, 0, 1}, {0x26, 1, 0}, {0x26, 0, 0}},
		vals: []RawKey{'A', 'ф', 'a'},
		ok:   true,
	}

	// Upstream quirk: Shift+A gets logical "A", key_without_modifiers "a", text "a", text_with_all_modifiers "a".
	ev, ok := MakeKeyEvent(fakeEventKey{hw: 0x26, val: 'A'}, true, nil, tao.ElementStatePressed)
	if !ok {
		t.Fatal("expected event for Shift+A")
	}
	if !ev.PhysicalKey.Equal(tao.NewKeyCode(tao.KeyCodeKindKeyA)) ||
		!ev.LogicalKey.Equal(tao.KeyCharacter{Text: "A"}) ||
		!ev.KeyWithoutModifiers().Equal(tao.KeyCharacter{Text: "a"}) ||
		ev.Text == nil || *ev.Text != "a" ||
		!ev.Repeat || ev.State != tao.ElementStatePressed || ev.Location != tao.KeyLocationStandard {
		t.Fatalf("Shift+A mismatch: %+v kwm=%v", ev, ev.KeyWithoutModifiers())
	}
	if all, ok := ev.TextWithAllModifiers(); !ok || all != "a" {
		t.Fatalf("Shift+A TextWithAllModifiers = (%q, %v), want ('a', true)", all, ok)
	}
	if _, ok := (KeyEventExtra{}).TextWithAllModifiers(); ok {
		t.Fatal("empty KeyEventExtra should report false")
	}

	// Key override replaces physical_key.
	ovr := tao.NewKeyCode(tao.KeyCodeKindEnter)
	evOvr, ok := MakeKeyEvent(fakeEventKey{hw: 0x26, val: 'a'}, false, &ovr, tao.ElementStateReleased)
	if !ok || !evOvr.PhysicalKey.Equal(ovr) || evOvr.State != tao.ElementStateReleased {
		t.Fatalf("override mismatch: ok=%v ev=%+v", ok, evOvr)
	}

	// Third level AltGr+Q -> '@' on German layout (group 0 level 0 = 'q').
	f.entries[0x18] = struct {
		keys []KeymapKey
		vals []RawKey
		ok   bool
	}{
		keys: []KeymapKey{{0x18, 0, 0}, {0x18, 0, 2}},
		vals: []RawKey{'q', '@'},
		ok:   true,
	}
	evAltGr, ok := MakeKeyEvent(fakeEventKey{hw: 0x18, val: '@'}, false, nil, tao.ElementStatePressed)
	if !ok || !evAltGr.LogicalKey.Equal(tao.KeyCharacter{Text: "@"}) ||
		!evAltGr.KeyWithoutModifiers().Equal(tao.KeyCharacter{Text: "q"}) ||
		evAltGr.Text == nil || *evAltGr.Text != "q" {
		t.Fatalf("AltGr+Q mismatch: ok=%v ev=%+v", ok, evAltGr)
	}

	// Dead key (to_unicode == 0) in group 0 level 0 returns false.
	f.entries[0x31] = struct {
		keys []KeymapKey
		vals []RawKey
		ok   bool
	}{
		keys: []KeymapKey{{0x31, 0, 0}},
		vals: []RawKey{0xfe52}, // GDK_KEY_dead_circumflex
		ok:   true,
	}
	if _, ok := MakeKeyEvent(fakeEventKey{hw: 0x31, val: 0xfe52}, false, nil, tao.ElementStatePressed); ok {
		t.Fatal("dead key with no unicode and no named mapping must return false")
	}

	// Return key: Named:Enter gets text "\r" from gdk_keyval_to_unicode.
	evRet, ok := MakeKeyEvent(fakeEventKey{hw: 0x24, val: GDKKeyReturn}, false, nil, tao.ElementStatePressed)
	if !ok || !evRet.LogicalKey.Equal(tao.KeyNamed{Key: tao.NamedKeyEnter}) || evRet.Text == nil || *evRet.Text != "\r" {
		t.Fatalf("Return mismatch: ok=%v ev=%+v", ok, evRet)
	}

	// Meta_L / Meta_R quirk: mapped in RawKeyToLocation, NOT in RawKeyToKey.
	if RawKeyToLocation(GDKKeyMetaL) != tao.KeyLocationLeft || RawKeyToLocation(GDKKeyMetaR) != tao.KeyLocationRight {
		t.Fatal("Meta_L/Meta_R location mismatch")
	}
	if _, ok := RawKeyToKey(GDKKeyMetaL); ok {
		t.Fatal("Meta_L must not be mapped in RawKeyToKey")
	}
	if _, ok := RawKeyToKey(GDKKeyMetaR); ok {
		t.Fatal("Meta_R must not be mapped in RawKeyToKey")
	}

	// Null keymap guard and no (group=0, level=0) entry fallback.
	f.keymap = 0
	if _, ok := hardwareKeycodeToKeyval(0x26); ok {
		t.Fatal("null keymap must return false")
	}
	f.keymap = 0x1
	f.entries[0x99] = struct {
		keys []KeymapKey
		vals []RawKey
		ok   bool
	}{
		keys: []KeymapKey{{0x99, 1, 0}},
		vals: []RawKey{'z'},
		ok:   true,
	}
	if _, ok := hardwareKeycodeToKeyval(0x99); ok {
		t.Fatal("missing (group=0, level=0) must return false")
	}

	// GetModifiers returns only the modifier bit for that single key event.
	if m := GetModifiers(fakeEventKey{hw: 0x32, val: GDKKeyShiftL}); !m.ShiftKey() || m.ControlKey() || m.AltKey() || m.SuperKey() {
		t.Fatalf("ShiftL mods = %#x", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x25, val: GDKKeyControlL}); !m.ControlKey() || m.ShiftKey() {
		t.Fatalf("ControlL mods = %#x", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x40, val: GDKKeyAltL}); !m.AltKey() {
		t.Fatalf("AltL mods = %#x", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x85, val: GDKKeySuperL}); !m.SuperKey() {
		t.Fatalf("SuperL mods = %#x", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x6C, val: GDKKeyISO_Level3_Shift}); m != 0 {
		t.Fatalf("ISO_Level3_Shift mods = %#x, want 0", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x26, val: 'a'}); m != 0 {
		t.Fatalf("'a' mods = %#x, want 0", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x09, val: 0x01}); m != 0 {
		t.Fatalf("control char mods = %#x, want 0", m)
	}
	if m := GetModifiers(fakeEventKey{hw: 0x31, val: 0xfe52}); m != 0 {
		t.Fatalf("dead key mods = %#x, want 0", m)
	}
}

func TestLinuxIconFromRGBAAndToPixbuf(t *testing.T) {
	f := installFakeLinuxSys(t, &fakeLinuxSys{nextPixbuf: 0xBEEF})
	rgba := []byte{1, 2, 3, 255, 4, 5, 6, 255}
	icon, err := FromRGBA(rgba, 2, 1)
	if err != nil {
		t.Fatalf("FromRGBA failed: %v", err)
	}
	if f.lastColorspace != GDKColorspaceRGB || !f.lastHasAlpha || f.lastBits != 8 || f.lastW != 2 || f.lastH != 1 {
		t.Fatalf("unexpected calculate_rowstride args: cs=%d alpha=%v bits=%d w=%d h=%d",
			f.lastColorspace, f.lastHasAlpha, f.lastBits, f.lastW, f.lastH)
	}
	if icon.Width() != 2 || icon.Height() != 1 || icon.RowStride() != 8 {
		t.Fatalf("unexpected icon dims: w=%d h=%d stride=%d", icon.Width(), icon.Height(), icon.RowStride())
	}
	// Mutating caller slice must not mutate icon.
	rgba[0] = 99
	pb := icon.ToPixbuf()
	if pb != 0xBEEF || f.lastRGBA[0] != 1 || f.lastStride != 8 {
		t.Fatalf("ToPixbuf mismatch: pb=%#x rgba0=%d stride=%d", pb, f.lastRGBA[0], f.lastStride)
	}
	UnrefPixbuf(0) // no-op
	UnrefPixbuf(pb)
	if len(f.unrefs) != 1 || f.unrefs[0] != 0xBEEF {
		t.Fatalf("UnrefPixbuf calls = %v, want [0xBEEF]", f.unrefs)
	}

	// Accept trailing storage past the required minimum (matching tao Linux + gdk-pixbuf).
	for _, n := range []int{4, 5, 8} {
		buf := make([]byte, n)
		buf[0], buf[1], buf[2], buf[3] = 10, 20, 30, 255
		ic, err := FromRGBA(buf, 1, 1)
		if err != nil {
			t.Fatalf("FromRGBA(len=%d, 1, 1) unexpectedly failed: %v", n, err)
		}
		if pb := ic.ToPixbuf(); pb != 0xBEEF || f.lastRGBA[0] != 10 || f.lastRGBA[3] != 255 {
			t.Fatalf("ToPixbuf(len=%d, 1, 1) mismatch: pb=%#x rgba=%v", n, pb, f.lastRGBA)
		}
	}
	// Reject 3 bytes for 1x1 icon (shorter than required 4 bytes).
	if _, err := FromRGBA([]byte{1, 2, 3}, 1, 1); err == nil {
		t.Fatal("expected error for 3-byte buffer on 1x1 icon")
	}
	// Reject zero dimensions, short buffer, overflow, and bad stride.
	if _, err := FromRGBA(nil, 0, 2); err == nil {
		t.Fatal("expected error for zero width")
	}
	if _, err := FromRGBA(nil, 2, 0); err == nil {
		t.Fatal("expected error for zero height")
	}
	if _, err := FromRGBA([]byte{1, 2, 3, 255}, 3, 3); err == nil {
		t.Fatal("expected error for short 1-pixel buffer on 3x3 icon")
	}
	if _, err := FromRGBA(make([]byte, 4), 1<<31, 1); err == nil {
		t.Fatal("expected error for width > MaxInt32")
	}
	// Stride shorter than width*4 or larger than buffer requires.
	if pb := (PlatformIcon{raw: make([]byte, 36), width: 3, height: 3, rowStride: 8}).ToPixbuf(); pb != 0 {
		t.Fatalf("ToPixbuf accepted stride < width*4: %#x", pb)
	}
	if pb := (PlatformIcon{raw: make([]byte, 36), width: 3, height: 3, rowStride: 16}).ToPixbuf(); pb != 0 {
		t.Fatalf("ToPixbuf accepted buffer shorter than stride requires: %#x", pb)
	}
	if pb := (PlatformIcon{raw: []byte{1, 2, 3, 255}, width: 3, height: 3, rowStride: 12}).ToPixbuf(); pb != 0 {
		t.Fatalf("ToPixbuf accepted short 4-byte buffer for 3x3 icon: %#x", pb)
	}
	if pb := (PlatformIcon{}).ToPixbuf(); pb != 0 {
		t.Fatalf("ToPixbuf accepted zero PlatformIcon: %#x", pb)
	}
	// Stride larger than tightly packed width*4 returned by GdkPixbufCalculateRowstride.
	paddedSys := &paddedStrideFakeSys{fakeLinuxSys: fakeLinuxSys{nextPixbuf: 0xDEAD}, stride: 16}
	installFakeLinuxSys(t, &paddedSys.fakeLinuxSys)
	gdkKeySys = paddedSys
	if _, err := FromRGBA(make([]byte, 3*3*4), 3, 3); err == nil {
		t.Fatal("FromRGBA accepted 36-byte buffer when rowstride=16 requires 44 bytes")
	}
}

type paddedStrideFakeSys struct {
	fakeLinuxSys
	stride int32
}

func (p *paddedStrideFakeSys) GdkPixbufCalculateRowstride(int32, bool, int32, int32, int32) int32 {
	return p.stride
}
