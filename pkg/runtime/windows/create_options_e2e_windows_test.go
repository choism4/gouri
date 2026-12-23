//go:build windows

package windows

import (
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
)

var (
	e2eGetWindowDisplayAffinity = e2eUser32.NewProc("GetWindowDisplayAffinity")
	e2eIsWindow                 = e2eUser32.NewProc("IsWindow")
	e2eIsWindowVisible          = e2eUser32.NewProc("IsWindowVisible")
)

// A window that cannot be kept out of screen captures is not created: it is never
// shown, nobody is told about it, and the application goes on.
func TestE2EFailedContentProtectionFailsTheCreation(t *testing.T) {
	guitest.Require(t)
	var mu sync.Mutex
	var destroyed []string
	h := startE2EApp(t, WithOnWindowDestroyed(func(label string) {
		mu.Lock()
		destroyed = append(destroyed, label)
		mu.Unlock()
	}))
	h.openWindow(t, "main", e2eBlankHTML, core.WindowOptions{})

	real := setContentProtected
	var hwnd, visible uintptr
	h.onMain(func() {
		setContentProtected = func(w uintptr, _ bool) error {
			hwnd = w
			visible, _, _ = e2eIsWindowVisible.Call(w)
			return errors.New("refused")
		}
	})
	_, err := h.app.CreateWindow(core.WindowOptions{Label: "secret", Width: 300, Height: 200, ContentProtected: true})
	h.onMain(func() { setContentProtected = real })
	if err == nil || !strings.Contains(err.Error(), "contentProtected") || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("err = %v, want the failed option", err)
	}
	if hwnd == 0 || visible != 0 {
		t.Fatalf("hwnd %#x visible %d when the option was applied", hwnd, visible)
	}
	if r, _, _ := e2eIsWindow.Call(hwnd); r != 0 {
		t.Fatal("the native window is still there")
	}
	if h.app.WindowExists("secret") {
		t.Fatal("the window is registered")
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(destroyed) != 0 {
		t.Fatalf("destroyed events for %v", destroyed)
	}

	// The label is free again.
	w := h.openWindow(t, "secret", e2eBlankHTML, core.WindowOptions{ContentProtected: true})
	var affinity uint32
	h.onMain(func() { affinity = displayAffinity(w.HWND()) })
	if affinity != wdaExcludeFromCapture {
		t.Fatalf("affinity = %#x, want %#x", affinity, wdaExcludeFromCapture)
	}
}

func TestE2ECreationOptions(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	x, y, no := 30.0, 60.0, false
	main := h.openWindow(t, "main", e2eBlankHTML, core.WindowOptions{})
	waitFor(t, 10*time.Second, "the first window in front", func() bool {
		var fg uintptr
		h.onMain(func() {
			_, _, _ = e2eSetForegroundWindow.Call(main.HWND())
			fg, _, _ = e2eGetForegroundWindow.Call()
		})
		return fg == main.HWND()
	})

	w := h.openWindow(t, "quiet", e2eBlankHTML, core.WindowOptions{X: &x, Y: &y, Focus: &no, Closable: &no, AlwaysOnBottom: true, Focusable: &no, Resizable: true})
	scale := w.ScaleFactor()
	gotX, gotY := w.OuterPosition()
	if wantX, wantY := int(math.Round(x*scale)), int(math.Round(y*scale)); gotX != wantX || gotY != wantY {
		t.Errorf("position = %d,%d, want %d,%d", gotX, gotY, wantX, wantY)
	}
	var fg uintptr
	h.onMain(func() { fg, _, _ = e2eGetForegroundWindow.Call() })
	if fg == w.HWND() {
		t.Error("a window opened with focus: false took the focus")
	}
	for flag, want := range map[string]bool{windowFlagAlwaysOnBottom: true, windowFlagFocusable: false, "closable": false} {
		if got, err := h.app.WindowFlag("quiet", flag); err == nil && got != want {
			t.Errorf("%s = %v, want %v", flag, got, want)
		}
	}

	h.openWindow(t, "big", e2eBlankHTML, core.WindowOptions{Maximized: true, Resizable: true})
	if on, err := h.app.IsWindowMaximized("big"); err != nil || !on {
		t.Errorf("maximized = %v, %v", on, err)
	}
}

func TestE2EParentAndMaximumSize(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	h.openWindow(t, "main", e2eBlankHTML, core.WindowOptions{})
	parent := h.openWindow(t, "parent", e2eBlankHTML, core.WindowOptions{})
	if _, err := h.app.CreateWindow(core.WindowOptions{Label: "orphan", Parent: "gone"}); err == nil || !strings.Contains(err.Error(), "window not found") || h.app.WindowExists("orphan") {
		t.Fatalf("missing parent: %v", err)
	}

	maxW, maxH := 300.0, 200.0
	child := h.openWindow(t, "child", e2eBlankHTML, core.WindowOptions{Parent: "parent", Width: 500, Height: 150, MaxWidth: &maxW, MaxHeight: &maxH, Resizable: true})
	const gwOwner = 4
	var owner uintptr
	var mmi MINMAXINFO
	h.onMain(func() {
		owner, _, _ = e2eUser32.NewProc("GetWindow").Call(child.HWND(), gwOwner)
		_, _, _ = syswin32.ProcSendMessageW.Call(child.HWND(), WM_GETMINMAXINFO, 0, uintptr(unsafe.Pointer(&mmi)))
	})
	if owner != parent.HWND() {
		t.Errorf("owner = %#x, want %#x", owner, parent.HWND())
	}
	scale := child.ScaleFactor()
	w, hh := child.InnerSize()
	if wantW, wantH := int(math.Round(300*scale)), int(math.Round(150*scale)); w != wantW || hh != wantH {
		t.Errorf("inner size = %dx%d, want %dx%d", w, hh, wantW, wantH)
	}
	ow, oh := child.OuterSize()
	if wantW, wantH := int(math.Round(300*scale))+ow-w, int(math.Round(200*scale))+oh-hh; int(mmi.MaxTrackSize.X) != wantW || int(mmi.MaxTrackSize.Y) != wantH {
		t.Errorf("largest size the user can drag to = %v, want %dx%d", mmi.MaxTrackSize, wantW, wantH)
	}

	// The system destroys an owned window with its owner.
	if err := h.app.DestroyWindow("parent"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "the owned window to go with its owner", func() bool { return !h.app.WindowExists("child") })
	if !h.app.WindowExists("main") {
		t.Error("the other window is gone")
	}
}

func displayAffinity(hwnd uintptr) uint32 {
	var affinity uint32
	_, _, _ = e2eGetWindowDisplayAffinity.Call(hwnd, uintptr(unsafe.Pointer(&affinity)))
	return affinity
}
