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

func TestLinuxRequestCloseRunsFlowWithoutGtkWindowClose(t *testing.T) {
	t.Parallel()

	allow := false
	var events []string
	var destroyed bool
	a := &App{
		onWindowCloseRequested: func(label string) bool {
			events = append(events, "close-requested:"+label)
			return allow
		},
		onWindowDestroyed: func(label string) {
			events = append(events, "destroyed:"+label)
		},
	}
	libs := &nativeLibs{
		gtkWindowClose: func(uintptr) {
			t.Fatal("RequestClose must not rely on gtk_window_close")
		},
		gtkWidgetDestroy: func(uintptr) {
			destroyed = true
		},
	}
	w := &Window{id: "tray", app: a, libs: libs, gtkWin: 1}
	a.windows = []*Window{w}

	if err := a.CloseWindow("tray"); err != nil {
		t.Fatalf("first CloseWindow(tray): %v", err)
	}
	if !a.WindowExists("tray") || destroyed {
		t.Fatal("window closed although OnWindowCloseRequested returned false")
	}

	w.jsCloseListener.Store(true)
	allow = true
	if err := a.CloseWindow("tray"); err != nil {
		t.Fatalf("second CloseWindow(tray): %v", err)
	}
	if !a.WindowExists("tray") || destroyed {
		t.Fatal("window closed although a JS onCloseRequested listener is active")
	}

	w.jsCloseListener.Store(false)
	if err := a.CloseWindow("tray"); err != nil {
		t.Fatalf("third CloseWindow(tray): %v", err)
	}
	if a.WindowExists("tray") || !destroyed {
		t.Fatal("window did not close once close-requested allowed it")
	}
	if len(events) != 4 || events[3] != "destroyed:tray" {
		t.Fatalf("unexpected events: %v", events)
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
