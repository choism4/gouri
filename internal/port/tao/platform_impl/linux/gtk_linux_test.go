//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

// Only the dedicated GitHub Actions job may open a display.
func TestXvfbRustWindow(t *testing.T) {
	path := os.Getenv("TAO_XVFB_RECORDING")
	if path == "" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("requires the isolated Xvfb comparison job")
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var a tao.PlatformEventLoopAttributes = PlatformSpecificEventLoopAttributes{AnyThread: true}
	loop, err := (Backend{}).NewEventLoop(&a)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()
	attrs := tao.DefaultWindowAttributes()
	attrs.Title = "first"
	attrs.Visible = false
	opt := DefaultWindowBuilderAttributes()
	opt.DefaultVBox = false
	win, err := (Backend{}).NewWindow(loop.WindowTarget(), attrs, opt)
	if err != nil {
		t.Fatal(err)
	}
	defer win.Close()
	w := win.(*Window)
	var out strings.Builder
	snapshot := func() {
		fmt.Fprintln(&out, w.Title(), w.IsVisible(), w.IsDecorated(), w.IsClosable(), w.IsMinimizable(), w.IsMaximizable(), w.DefaultVBox() != 0)
	}
	snapshot()
	w.SetTitle("next")
	w.SetDecorations(false)
	w.SetClosable(false)
	w.SetVisible(true)
	code := loop.(*EventLoop).RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if _, ok := e.(tao.EventMainEventsCleared); ok && w.Title() == "next" && w.IsVisible() && !w.IsDecorated() && !w.IsClosable() {
			snapshot()
			*flow = tao.ControlFlowExitWithCode{Code: 7}
		}
	})
	fmt.Fprintln(&out, "exit", code)
	if code != 7 || out.String() != string(want) {
		t.Fatalf("Rust %q Go %q", want, out.String())
	}
}

// Exercise the native layouts without loading GTK or opening a display.
func TestLinuxSignalABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("LP64 layout")
	}
	var x xEvent
	var raw rawInput
	if unsafe.Sizeof(x) != 192 || unsafe.Offsetof(x.header().data) != 48 || unsafe.Offsetof(x.header().number) != 40 ||
		unsafe.Offsetof(raw.detail) != 56 || unsafe.Sizeof(xiMask{}) != 16 || unsafe.Sizeof(pollFD{}) != 8 ||
		unsafe.Sizeof(gList{}) != 24 {
		t.Fatal("Xlib or GLib layout")
	}
	// GdkEventAny ends at send_event, followed by padding up to a 32-bit field.
	var buf [6]uint64
	p := unsafe.Pointer(&buf[0])
	*(*GdkRectangle)(unsafe.Add(p, 20)) = GdkRectangle{X: -7, Y: 23, Width: 1024, Height: 768}
	f := new(gtkSymbols)
	if r := f.decode("configure-event", p).rect; r != (GdkRectangle{X: -7, Y: 23, Width: 1024, Height: 768}) {
		t.Fatal(r)
	}
	*(*uint32)(unsafe.Add(p, 20)) = 16
	*(*uint32)(unsafe.Add(p, 24)) = 22
	if e := f.decode("window-state-event", p); e.changed != 16 || e.state != 22 {
		t.Fatal(e)
	}
	f.deltas = func(_ signalPtr, x, y *float64) int32 { *x, *y = 1.5, -3; return 1 }
	if e := f.decode("scroll-event", p); !e.smooth || e.x != 1.5 || e.y != -3 {
		t.Fatal(e)
	}
}

func TestSignalTokenLifetime(t *testing.T) {
	var id uintptr
	id = registerClosure(func(signalPtr) bool { closures.Delete(id); return true })
	if invokeSignal(nil, id) != 1 || invokeSignal(nil, id) != 0 {
		t.Fatal("stale token ran again")
	}
	id = registerClosure(func(signalPtr) bool { panic("callback") })
	defer closures.Delete(id)
	if invokeSignal(nil, id) != 0 {
		t.Fatal("panic crossed GLib")
	}
}
