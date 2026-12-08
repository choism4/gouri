//go:build linux

package linux

import "testing"

func TestWindowBackgroundCSSMatchesTao(t *testing.T) {
	if got := windowBackgroundCSS([4]uint8{255, 0, 16, 255}); got != "window { background-color: rgba(255,0,16,1); }" {
		t.Fatalf("css = %q", got)
	}
	if got := windowBackgroundCSS([4]uint8{1, 2, 3, 0}); got != "window { background-color: rgba(1,2,3,0); }" {
		t.Fatalf("css = %q", got)
	}
}

// A window destroyed by the window manager releases the reference
// setBackgroundColor holds on its GtkCssProvider.
func TestDestroyedWindowReleasesBackgroundProvider(t *testing.T) {
	var unrefs []uintptr
	libs := &nativeLibs{gObjectUnref: func(obj uintptr) { unrefs = append(unrefs, obj) }}
	w := &Window{id: "main", app: &App{}, libs: libs, bgCSSProvider: 0xbeef}
	w.cleanupFromDestroySignal()
	if len(unrefs) != 1 || unrefs[0] != 0xbeef {
		t.Fatalf("g_object_unref calls = %#x, want the provider once", unrefs)
	}
	if w.bgCSSProvider != 0 {
		t.Fatal("provider still recorded after destroy")
	}
}
