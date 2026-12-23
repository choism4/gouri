//go:build linux && !android

// Opt-in real GDK/GLib/GdkPixbuf purego ABI test executed under xvfb-run on
// ubuntu-latest with L_REAL_GDK=1.

package linux

import (
	"os"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
)

func TestLinuxRealGDKPuregoABI(t *testing.T) {
	if os.Getenv("L_REAL_GDK") != "1" {
		t.Skip("L_REAL_GDK != 1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	gdkLib, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatalf("dlopen libgdk-3.so.0: %v", err)
	}
	var gdkInitCheck func(argc uintptr, argv uintptr) int32
	purego.RegisterLibFunc(&gdkInitCheck, gdkLib, "gdk_init_check")
	if gdkInitCheck(0, 0) == 0 {
		t.Fatal("gdk_init_check(0, 0) failed under xvfb-run")
	}
	if err := GDKLoadError(); err != nil {
		t.Fatalf("GDKLoadError: %v", err)
	}
	if err := GLibLoadError(); err != nil {
		t.Fatalf("GLibLoadError: %v", err)
	}
	if err := GObjectLoadError(); err != nil {
		t.Fatalf("GObjectLoadError: %v", err)
	}
	if err := PixbufLoadError(); err != nil {
		t.Fatalf("PixbufLoadError: %v", err)
	}
	if r := gdkKeySys.GdkKeyvalToUnicode('a'); r != 'a' {
		t.Fatalf("gdk_keyval_to_unicode('a') = %q", r)
	}
	if r := gdkKeySys.GdkKeyvalToUnicode(0xfe52); r != 0 {
		t.Fatalf("gdk_keyval_to_unicode(dead_circumflex) = %#x, want 0", r)
	}
	km := gdkKeySys.GdkKeymapGetDefault()
	if km == 0 {
		t.Fatal("gdk_keymap_get_default returned 0 under xvfb-run")
	}
	keys, vals, ok := gdkKeySys.GdkKeymapGetEntriesForKeycode(km, 38) // KeyA on evdev
	if !ok || len(keys) == 0 || len(vals) == 0 {
		t.Fatalf("gdk_keymap_get_entries_for_keycode(38) failed: ok=%v len=%d/%d", ok, len(keys), len(vals))
	}
	// Short icon buffer must be rejected before returning a handle.
	if _, err := FromRGBA([]byte{1, 2, 3, 255}, 3, 3); err == nil {
		t.Fatal("FromRGBA accepted short 4-byte buffer for 3x3 icon")
	}
	if pb := (PlatformIcon{raw: []byte{1, 2, 3, 255}, width: 3, height: 3, rowStride: 12}).ToPixbuf(); pb != 0 {
		UnrefPixbuf(pb)
		t.Fatal("ToPixbuf accepted short buffer for 3x3 icon")
	}
	// Icon rowstride + ToPixbuf + UnrefPixbuf roundtrip.
	rgba := make([]byte, 3*3*4)
	icon, err := FromRGBA(rgba, 3, 3)
	if err != nil {
		t.Fatalf("FromRGBA failed: %v", err)
	}
	if icon.RowStride() <= 0 {
		t.Fatalf("unexpected rowstride: %d", icon.RowStride())
	}
	pb := icon.ToPixbuf()
	if pb == 0 {
		t.Fatal("ToPixbuf returned 0")
	}
	UnrefPixbuf(pb)
	t.Logf("real purego GDK/GLib/GdkPixbuf verified: keymap=%#x hw38_entries=%d stride=%d", km, len(keys), icon.RowStride())
}
