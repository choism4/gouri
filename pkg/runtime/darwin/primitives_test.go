//go:build darwin && !ios

package darwin

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func TestExtendedWindowControllerInterfaces(t *testing.T) {
	var _ plugin.WindowStateController = (*App)(nil)
	var _ plugin.WindowMetricsController = (*App)(nil)
	var _ plugin.WindowOuterPositionController = (*App)(nil)
}

func TestAppLifecycleOptionsAndHandlers(t *testing.T) {
	guitest.Require(t)
	var closeLabel string
	var exitCalls int
	var reopenArg bool
	var openedURLs []string

	var focusEvents []string
	var terminatedLabel string

	app, err := NewApp(
		WithActivationPolicy(ActivationPolicyAccessory),
		WithOnWindowFocusChanged(func(label string, focused bool) {
			if focused {
				focusEvents = append(focusEvents, label+":focus")
			} else {
				focusEvents = append(focusEvents, label+":blur")
			}
		}),
		WithOnWebContentProcessTerminate(func(label string) {
			terminatedLabel = label
		}),
		WithOnWindowCloseRequested(func(label string) bool {
			closeLabel = label
			return false
		}),
		WithOnExitRequested(func() bool {
			exitCalls++
			return exitCalls > 1
		}),
		WithOnReopen(func(hasVisibleWindows bool) bool {
			reopenArg = hasVisibleWindows
			return true
		}),
		WithOnOpenURLs(func(urls []string) {
			openedURLs = append([]string(nil), urls...)
		}),
	)
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}

	if !app.hasActivationPolicy || app.activationPolicy != ActivationPolicyAccessory {
		t.Fatalf("unexpected activationPolicy: has=%v val=%v", app.hasActivationPolicy, app.activationPolicy)
	}

	// Close interception callback
	if cb := app.getOnWindowCloseRequested(); cb == nil || cb("editor") != false || closeLabel != "editor" {
		t.Fatalf("unexpected close callback behavior: closeLabel=%q", closeLabel)
	}

	// First exit request returns false -> termination is cancelled.
	if got := app.handleShouldTerminate(); got != nsTerminateCancel {
		t.Fatalf("handleShouldTerminate() = %d, want NSTerminateCancel when prevented", got)
	}
	select {
	case <-app.quitCh:
		t.Fatal("expected no quit when onExitRequested returns false")
	default:
	}

	// Second exit request returns true -> termination proceeds (logout must not be blocked).
	if got := app.handleShouldTerminate(); got != nsTerminateNow {
		t.Fatalf("handleShouldTerminate() = %d, want NSTerminateNow when allowed", got)
	}

	// Reopen handler receives hasVisibleWindows
	if got := app.handleReopen(true); !got || !reopenArg {
		t.Fatalf("handleReopen(true) = %v, reopenArg=%v", got, reopenArg)
	}

	// OpenURLs handler receives URLs
	wantURLs := []string{"myapp://open/1", "file:///tmp/sample.txt"}
	app.handleOpenURLs(wantURLs)
	if !reflect.DeepEqual(openedURLs, wantURLs) {
		t.Fatalf("openedURLs = %v, want %v", openedURLs, wantURLs)
	}

	// FocusChanged & WebContentProcessTerminate callbacks
	if fcb := app.getOnWindowFocusChanged(); fcb == nil {
		t.Fatal("expected onWindowFocusChanged callback to be set")
	} else {
		fcb("main", true)
		fcb("main", false)
	}
	if !reflect.DeepEqual(focusEvents, []string{"main:focus", "main:blur"}) {
		t.Fatalf("focusEvents = %v", focusEvents)
	}
	if tcb := app.getOnWebContentProcessTerminate(); tcb == nil {
		t.Fatal("expected onWebContentProcessTerminate callback to be set")
	} else {
		tcb("main")
	}
	if terminatedLabel != "main" {
		t.Fatalf("terminatedLabel = %q, want main", terminatedLabel)
	}
}

func TestExtractPasteboardFilePaths(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatalf("LoadFrameworks() error: %v", err)
	}
	objc.AutoreleasePool(func() {
		pbCls := objc.Class("NSPasteboard")
		pb := pureobjc.ID(pbCls).Send(objc.Sel("pasteboardWithUniqueName"))
		if pb == 0 {
			t.Fatal("pasteboardWithUniqueName returned nil")
		}
		defer pb.Send(objc.Sel("releaseGlobally"))

		pb.Send(objc.Sel("clearContents"))
		url1 := pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString("/tmp/gouri-drop-a.txt"))
		url2 := pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString("/tmp/gouri-drop-b.txt"))
		pb.Send(objc.Sel("writeObjects:"), objc.NSArray(url1, url2))

		got := extractPasteboardFilePaths(pb)
		want := []string{"/tmp/gouri-drop-a.txt", "/tmp/gouri-drop-b.txt"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("extractPasteboardFilePaths() = %v, want %v", got, want)
		}
	})
}

func TestClosedWindowExtendedMethodsSafety(t *testing.T) {
	w := &Window{id: "closed", closed: true}
	if err := w.Minimize(); err != ErrWindowClosed {
		t.Fatalf("Minimize() = %v, want ErrWindowClosed", err)
	}
	if err := w.Unminimize(); err != ErrWindowClosed {
		t.Fatalf("Unminimize() = %v, want ErrWindowClosed", err)
	}
	if err := w.Maximize(); err != ErrWindowClosed {
		t.Fatalf("Maximize() = %v, want ErrWindowClosed", err)
	}
	if err := w.Unmaximize(); err != ErrWindowClosed {
		t.Fatalf("Unmaximize() = %v, want ErrWindowClosed", err)
	}
	if err := w.SetFullscreen(true); err != ErrWindowClosed {
		t.Fatalf("SetFullscreen() = %v, want ErrWindowClosed", err)
	}
	if err := w.Center(); err != ErrWindowClosed {
		t.Fatalf("Center() = %v, want ErrWindowClosed", err)
	}
	if err := w.SetResizable(false); err != ErrWindowClosed {
		t.Fatalf("SetResizable() = %v, want ErrWindowClosed", err)
	}
	if err := w.SetMinSize(100, 100); err != ErrWindowClosed {
		t.Fatalf("SetMinSize() = %v, want ErrWindowClosed", err)
	}
	if err := w.SetTrafficLightPosition(14, 14); err != ErrWindowClosed {
		t.Fatalf("SetTrafficLightPosition() = %v, want ErrWindowClosed", err)
	}
	if w.IsMaximized() || w.IsMinimized() || w.IsFullscreen() || w.IsFocused() {
		t.Fatal("expected false state queries on closed window")
	}
	if w.ScaleFactor() != 1.0 {
		t.Fatalf("closed window ScaleFactor() = %v, want 1.0", w.ScaleFactor())
	}
}
