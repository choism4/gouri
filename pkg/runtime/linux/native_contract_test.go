//go:build linux

package linux

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestLinuxAppAndWindowSatisfyCoreNativeContracts(t *testing.T) {
	t.Parallel()

	var app any = &App{}
	if _, ok := app.(core.NativeWindowController); !ok {
		t.Fatal("*linux.App must implement core.NativeWindowController")
	}
	if _, ok := app.(core.MainThreadDispatcher); !ok {
		t.Fatal("*linux.App must implement core.MainThreadDispatcher")
	}
	if _, ok := app.(core.WindowLifecycleHookSetter); !ok {
		t.Fatal("*linux.App must implement core.WindowLifecycleHookSetter")
	}
	if _, ok := app.(core.MonitorProvider); !ok {
		t.Fatal("*linux.App must implement core.MonitorProvider")
	}

	var win any = &Window{}
	if _, ok := win.(core.NativeWindowProvider); !ok {
		t.Fatal("*linux.Window must implement core.NativeWindowProvider")
	}
	if _, ok := win.(core.WindowReloader); !ok {
		t.Fatal("*linux.Window must implement core.WindowReloader")
	}
}

func TestLinuxAppLifecycleHookSettersAndNilWindowAccessors(t *testing.T) {
	t.Parallel()

	a := &App{}
	var resizedLabel string
	var resizedW, resizedH int
	a.SetWindowLifecycleHooks(core.WindowLifecycleHooks{
		OnCloseRequested: func(string) bool { return false },
		OnResized: func(label string, w, h int) {
			resizedLabel = label
			resizedW = w
			resizedH = h
		},
	})
	if a.onWindowCloseRequested == nil || a.onWindowCloseRequested("main") {
		t.Fatal("OnCloseRequested hook not stored")
	}
	if a.onWindowResized == nil {
		t.Fatal("OnResized hook not stored")
	}
	a.onWindowResized("main", 640, 480)
	if resizedLabel != "main" || resizedW != 640 || resizedH != 480 {
		t.Fatalf("unexpected resize callback args: %q %dx%d", resizedLabel, resizedW, resizedH)
	}

	if got := a.WindowXID("missing"); got != 0 {
		t.Fatalf("WindowXID(missing) = %d, want 0", got)
	}
	if got := a.WindowNativeHandle("missing"); got != 0 {
		t.Fatalf("WindowNativeHandle(missing) = %d, want 0", got)
	}
	if x, y, scale := a.WindowWebViewOffset("missing"); x != 0 || y != 0 || scale != 0 {
		t.Fatalf("WindowWebViewOffset(missing) = (%d,%d,%v), want (0,0,0)", x, y, scale)
	}
	if err := a.ReloadWindow("missing"); err == nil {
		t.Fatal("ReloadWindow(missing) should return error")
	}
}

func TestLinuxCleanupGTKWindowWhileLoopRuns(t *testing.T) {
	prev := gtkLoopRunning.Swap(true)
	defer gtkLoopRunning.Store(prev)

	for _, tc := range []struct {
		name        string
		gdkWin      uintptr
		visible     int32
		wantClose   bool
		wantDestroy bool
	}{
		{"unrealized", 0, 0, false, true},
		{"realized hidden", 2, 0, false, true},
		{"realized visible", 2, 1, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var closed, destroyed bool
			l := &nativeLibs{
				gtkWidgetGetWindow:  func(uintptr) uintptr { return tc.gdkWin },
				gtkWidgetGetVisible: func(uintptr) int32 { return tc.visible },
				gtkWindowClose:      func(uintptr) { closed = true },
				gtkWidgetDestroy:    func(uintptr) { destroyed = true },
			}
			cleanupGTKWindow(l, 1, 0, 0, 0, 0, nil, nil, true)
			if closed != tc.wantClose || destroyed != tc.wantDestroy {
				t.Fatalf("closed=%t destroyed=%t, want closed=%t destroyed=%t", closed, destroyed, tc.wantClose, tc.wantDestroy)
			}
		})
	}
}
