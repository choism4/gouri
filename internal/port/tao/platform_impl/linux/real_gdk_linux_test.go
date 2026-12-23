//go:build linux && !android

// Opt-in real GDK/GLib/GdkPixbuf purego ABI test executed under xvfb-run on
// ubuntu-latest with L_REAL_GDK=1.

package linux

import (
	"os"
	"testing"

	"github.com/ebitengine/purego"
)

func TestLinuxRealGDKPuregoABI(t *testing.T) {
	if os.Getenv("L_REAL_GDK") != "1" {
		t.Skip("L_REAL_GDK != 1")
	}
	gdkLib, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatalf("dlopen libgdk-3.so.0: %v", err)
	}
	var gdkInitCheck func(argc uintptr, argv uintptr) int32
	purego.RegisterLibFunc(&gdkInitCheck, gdkLib, "gdk_init_check")
	if gdkInitCheck(0, 0) == 0 {
		t.Fatal("gdk_init_check(0, 0) failed under xvfb-run")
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
	// Icon rowstride + ToPixbuf + GObjectUnref roundtrip.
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
	gdkKeySys.GObjectUnref(pb)
	t.Logf("real purego GDK/GLib/GdkPixbuf verified: keymap=%#x hw38_entries=%d stride=%d", km, len(keys), icon.RowStride())
}
