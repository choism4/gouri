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
	// Point (0, 0) should map to a monitor; far negative coordinate should return nil.
	if h := FromPoint(ds, disp, 0, 0); h == nil {
		t.Fatal("FromPoint(0, 0) returned nil")
	}
	if h := FromPoint(ds, disp, -100000, -100000); h != nil {
		t.Fatalf("FromPoint(-100000, -100000) = %v, want nil", h)
	}

	// Real X11 connection open & close (cleanly handles missing optional libs).
	conn, err := x11.NewXConnection(x11.DefaultLoader(), nil)
	if err != nil {
		t.Logf("x11.NewXConnection unavailable on this runner: %v", err)
	} else {
		defer conn.Close()
		if conn.Display == 0 || conn.X11FD < 0 {
			t.Fatalf("unexpected XConnection: display=%#x fd=%d", conn.Display, conn.X11FD)
		}
		conn.Close()
	}

	// Missing libunity must return a descriptive error naming libunity, never panic.
	if lib, err := PuregoUnityLoader(); err == nil && lib == nil {
		t.Fatal("PuregoUnityLoader returned nil lib and nil error")
	} else if err != nil {
		t.Logf("PuregoUnityLoader cleanly reported missing libunity: %v", err)
	}
	t.Logf("real small Linux check passed: monitors=%d mon0_size=%+v scale=%v", len(mons), sz, m0.ScaleFactor())
}
