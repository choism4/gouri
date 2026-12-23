//go:build linux && !android

// Opt-in real Xvfb/GDK/X11 purego test executed under xvfb-run on ubuntu-latest
// with L_REAL_GDK=1.

package linux

import (
	"os"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux/x11"
	"github.com/ebitengine/purego"
)

func TestLinuxRealSmallUnderXvfb(t *testing.T) {
	if os.Getenv("L_REAL_GDK") != "1" {
		t.Skip("L_REAL_GDK != 1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Initialize Xlib before GDK. Only RandR 1.5 is optional.
	conn, err := x11.NewXConnection(x11.DefaultLoader(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if conn.Display == 0 || conn.X11FD < 0 {
		t.Fatal("invalid X11 connection")
	}
	// More registrations than the process-wide purego callback limit.
	// Restore the default before GDK installs its own Xlib handler.
	for i := 0; i < 5000; i++ {
		conn.Xlib.XSetErrorHandler(func(x11.Display, *x11.XErrorEvent) int32 { return 0 })
	}
	conn.Xlib.XSetErrorHandler(nil)
	gdkLib, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatalf("dlopen libgdk-3.so.0: %v", err)
	}
	var gdkInitCheck func(argc uintptr, argv uintptr) int32
	purego.RegisterLibFunc(&gdkInitCheck, gdkLib, "gdk_init_check")
	if gdkInitCheck(0, 0) == 0 {
		t.Fatal("gdk_init_check(0, 0) failed under xvfb-run")
	}

	// Real GDK display / monitor enumeration via purego.
	ds, err := PuregoGDKDisplaySys()
	if err != nil {
		t.Fatalf("PuregoGDKDisplaySys: %v", err)
	}
	disp := ds.GdkDisplayGetDefault()
	if disp == 0 {
		t.Fatal("GdkDisplayGetDefault returned 0 under xvfb-run")
	}
	mons := AvailableMonitors(ds, disp)
	if len(mons) == 0 {
		t.Fatal("expected at least 1 monitor under xvfb-run")
	}
	m0 := mons[0]
	sz := m0.Size()
	if sz.Width == 0 || sz.Height == 0 {
		t.Fatalf("unexpected monitor size: %+v", sz)
	}
	// GTK selects the nearest monitor even outside all rectangles.
	for _, m := range mons {
		defer m.Close()
	}
	for _, x := range []float64{0, -100000} {
		h := FromPoint(ds, disp, x, x)
		if h == nil {
			t.Fatal("missing nearest monitor")
		}
		defer h.Close()
		if len(mons) == 1 && h.Ptr() != m0.Ptr() {
			t.Fatal("wrong nearest monitor")
		}
	}

	// Missing libunity must return a descriptive error naming libunity, never panic.
	if lib, err := PuregoUnityLoader(); err == nil && lib == nil {
		t.Fatal("PuregoUnityLoader returned nil lib and nil error")
	} else if err != nil {
		t.Logf("PuregoUnityLoader cleanly reported missing libunity: %v", err)
	}
	t.Logf("real small Linux check passed: monitors=%d mon0_size=%+v scale=%v", len(mons), sz, m0.ScaleFactor())
}
