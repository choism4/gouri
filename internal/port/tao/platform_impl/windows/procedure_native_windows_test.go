// Tests of the window procedure and the drop target with the real functions of Windows.
// The window is never shown, and no input is sent.

package windows

import (
	"fmt"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

var (
	testKernel32     = syscall.NewLazyDLL("kernel32.dll")
	procGlobalAlloc  = testKernel32.NewProc("GlobalAlloc")
	procGlobalLock   = testKernel32.NewProc("GlobalLock")
	procGlobalUnlock = testKernel32.NewProc("GlobalUnlock")
	procGlobalFlags  = testKernel32.NewProc("GlobalFlags")
	procTestIsWindow = syscall.NewLazyDLL("user32.dll").NewProc("IsWindow")
	procGlobalFree   = testKernel32.NewProc("GlobalFree")
)

func dropTargetCount() int {
	dropTargetsMu.Lock()
	defer dropTargetsMu.Unlock()
	return len(dropTargets)
}

func TestNativeProcedure(t *testing.T) {
	targets := dropTargetCount()
	withNativeLoop(t, func(_ *nativeSys, l *EventLoop) {
		var w *Window
		var events []string
		send := func(msg uint32, wParam, lParam uintptr) uintptr {
			r, _, _ := procSendMessageW.Call(w.hwnd, uintptr(msg), wParam, lParam)
			return r
		}
		code := l.RunReturn(func(event tao.Event, _ *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
			switch e := event.(type) {
			case tao.EventNewEvents:
				if _, ok := e.Cause.(tao.StartCauseInit); !ok {
					return
				}
				attrs := tao.DefaultWindowAttributes()
				attrs.Title = "native test"
				attrs.Visible = false
				attrs.InnerSize = dpi.PhysicalSize{Width: 320, Height: 200}
				var err error
				if w, err = createWindow(l.target, attrs, DefaultPlatformSpecificWindowBuilderAttributes(), Hooks{}); err != nil {
					t.Errorf("CreateWindow: %v", err)
					*cf = tao.ControlFlowExit
					return
				}
				if size, err := w.InnerSize(); err != nil || size.Width != 320 || size.Height != 200 {
					t.Errorf("inner size %v", size)
				}
				if w.Title() != "native test" || sys.IsWindowVisible(w.hwnd) {
					t.Errorf("title %q, visible %v", w.Title(), sys.IsWindowVisible(w.hwnd))
				}
				data := windowDataOf(w.hwnd)
				if data == nil || data.fileDropHandler == nil || data.fileDropHandler.native == 0 {
					t.Error("the window has no drop target")
				} else if refs := dropTargetOf(data.fileDropHandler.native).refs.Load(); refs < 2 {
					t.Errorf("%d references: OLE has none", refs)
				}
				w.SetInnerSize(dpi.PhysicalSize{Width: 400, Height: 300})
				if r := send(WM_CLOSE, 0, 0); r != 0 {
					t.Errorf("WM_CLOSE returned %#x", r)
				}
			case tao.EventWindow:
				name := fmt.Sprintf("%T", e.Event)
				if size, ok := e.Event.(tao.WindowEventResized); ok {
					name += fmt.Sprintf("(%dx%d)", size.Size.Width, size.Size.Height)
				}
				events = append(events, name)
				switch e.Event.(type) {
				case tao.WindowEventCloseRequested:
					w.Close()
				case tao.WindowEventDestroyed:
					*cf = tao.ControlFlowExit
				}
			}
		})
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
		at := func(name string) int { return slices.Index(events, name) }
		resized, closing, gone := at("tao.WindowEventResized(400x300)"), at("tao.WindowEventCloseRequested"), at("tao.WindowEventDestroyed")
		if resized < 0 || closing < resized || gone != len(events)-1 || closing > gone {
			t.Errorf("events %q", events)
		}
		if w == nil {
			return
		}
		if exists, _, _ := procTestIsWindow.Call(w.hwnd); int32(exists) != 0 || windowDataOf(w.hwnd) != nil {
			t.Error("something of the window is left")
		}
	})
	if n := dropTargetCount(); n != targets {
		t.Errorf("%d drop targets left", n-targets)
	}
}

// comObject is a COM object of the test, a program that offers files.
type comObject struct{ vtbl *[12]uintptr }

// dropProvider is an IDataObject with one list of files. As a real one may, it keeps the
// memory and names an object to release instead.
type dropProvider struct {
	data, releaser comObject // must stay first: the methods find the provider through it
	keep           bool
	result         uintptr
	memory         uintptr
	released       int
}

var dropProviderNow *dropProvider

var dropProviderGetData = syscall.NewCallback(func(_, _, medium uintptr) uintptr {
	p := dropProviderNow
	if int32(p.result) >= 0 {
		m := structAt[STGMEDIUM](medium)
		*m = STGMEDIUM{Tymed: 1, HGlobal: p.memory}
		if p.keep {
			m.PUnkForRelease = uintptr(unsafe.Pointer(&p.releaser))
		}
	}
	return p.result
})

var dropProviderRelease = syscall.NewCallback(func(uintptr) uintptr {
	dropProviderNow.released++
	return 0
})

// alive reports whether the memory with the names has not been freed.
func (p *dropProvider) alive() bool {
	const GMEM_INVALID_HANDLE = 0x8000
	r, _, _ := procGlobalFlags.Call(p.memory)
	return r != GMEM_INVALID_HANDLE
}

func newDropProvider(t *testing.T, keep bool, files ...string) *dropProvider {
	t.Helper()
	list := []uint16{20, 0, 0, 0, 0, 0, 0, 0, 1, 0} // DROPFILES: names at 20, wide
	for _, f := range files {
		list = append(append(list, wideOf(f)...), 0)
	}
	list = append(list, 0)
	const GHND = 0x42
	h, _, err := procGlobalAlloc.Call(GHND, uintptr(2*len(list)))
	if h == 0 {
		t.Fatal(err)
	}
	at, _, _ := procGlobalLock.Call(h)
	copy(unsafe.Slice(structAt[uint16](at), len(list)), list)
	_, _, _ = procGlobalUnlock.Call(h)
	p := &dropProvider{keep: keep, memory: h}
	p.data.vtbl = &[12]uintptr{3: dropProviderGetData}
	p.releaser.vtbl = &[12]uintptr{2: dropProviderRelease}
	dropProviderNow = p
	return p
}

func wideOf(s string) []uint16 {
	w, _ := syscall.UTF16FromString(s)
	return w[:len(w)-1]
}

var nativeOut struct {
	object uintptr
	effect uint32
}

func TestNativeDropTarget(t *testing.T) {
	old := sys
	sys = user32{}
	defer func() { sys = old }()
	count := dropTargetCount()
	var events []string
	h := NewFileDropHandler(0x1234, func() bool { return true }, func(e tao.Event) {
		switch e := e.(tao.EventWindow).Event.(type) {
		case tao.WindowEventHoveredFile:
			events = append(events, "hover "+e.Path)
		case tao.WindowEventDroppedFile:
			events = append(events, "drop "+e.Path)
		default:
			events = append(events, fmt.Sprintf("%T", e))
		}
	})
	object := newDropTarget(h)
	// Not on the stack, which a callback can move.
	out := &nativeOut
	effect := &out.effect
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const queryInterface, addRef, release, enter, over, leave, drop = 0, 1, 2, 3, 4, 5, 6

	got := &out.object
	other := comGUID{data1: 0x10E}
	for i, iid := range []*comGUID{&iidIUnknown, &iidIDropTarget} {
		if hr := dropTargetCall(object, queryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(got))); hr != comOK || *got != object {
			t.Errorf("QueryInterface %d: %#x, %#x", i, hr, *got)
		}
	}
	if hr := dropTargetCall(object, queryInterface, uintptr(unsafe.Pointer(&other)), uintptr(unsafe.Pointer(got))); hr != comNoInterface || *got != 0 {
		t.Errorf("QueryInterface of another one: %#x, %#x", hr, *got)
	}
	if hr := dropTargetCall(object, queryInterface, uintptr(unsafe.Pointer(&iidIUnknown)), 0); hr != comPointer {
		t.Errorf("QueryInterface without a place for the result: %#x", hr)
	}
	if n := dropTargetCall(object, addRef); n != 4 {
		t.Errorf("%d references", n)
	}
	for want := uint32(3); want > 0; want-- {
		if n := dropTargetCall(object, release); n != want {
			t.Errorf("%d references, want %d", n, want)
		}
	}

	for _, keep := range []bool{false, true} {
		for _, result := range []uintptr{0, 1} { // S_OK and S_FALSE
			for _, slot := range []int{enter, drop} {
				name := fmt.Sprintf("slot %d, provider keeps the memory %v, result %d", slot, keep, result)
				p := newDropProvider(t, keep, `C:\one`, `C:\둘 🎈`)
				p.result = result
				events = nil
				*effect = 77
				if hr := dropTargetCall(object, slot, uintptr(unsafe.Pointer(&p.data)), 0, 0, uintptr(unsafe.Pointer(effect))); hr != comOK {
					t.Errorf("%s: %#x", name, hr)
				}
				verb, wantEffect := "hover ", uint32(DROPEFFECT_COPY)
				if slot == drop {
					verb, wantEffect = "drop ", 77
				}
				if want := []string{verb + `C:\one`, verb + `C:\둘 🎈`}; !slices.Equal(events, want) || *effect != wantEffect {
					t.Errorf("%s: %q, effect %d", name, events, *effect)
				}
				if keep && (p.released != 1 || !p.alive()) {
					t.Errorf("%s: released %d times, memory left %v", name, p.released, p.alive())
				}
				if !keep && p.alive() {
					t.Errorf("%s: the memory leaks", name)
				}
				if keep {
					_, _, _ = procGlobalFree.Call(p.memory)
				}
			}
		}
	}
	*effect = 77
	if dropTargetCall(object, over, 0, 0, uintptr(unsafe.Pointer(effect))); *effect != DROPEFFECT_COPY {
		t.Errorf("effect over the window %d", *effect)
	}
	events = nil
	if dropTargetCall(object, leave); !slices.Equal(events, []string{"tao.WindowEventHoveredFileCancelled"}) {
		t.Errorf("leave: %q", events)
	}

	p := newDropProvider(t, true, `C:\one`)
	p.result = uintptr(DV_E_FORMATETC)
	events = nil
	dropTargetCall(object, enter, uintptr(unsafe.Pointer(&p.data)), 0, 0, uintptr(unsafe.Pointer(effect)))
	dropTargetCall(object, leave)
	if len(events) != 0 || *effect != DROPEFFECT_NONE || p.released != 0 {
		t.Errorf("not a file: %q, effect %d, released %d times", events, *effect, p.released)
	}
	_, _, _ = procGlobalFree.Call(p.memory)

	h.native = object
	sys.ReleaseDropTarget(h)
	if h.native != 0 || dropTargetCount() != count {
		t.Error("the object is still there")
	}
}

//go:uintptrescapes
func dropTargetCall(object uintptr, slot int, args ...uintptr) uint32 {
	vtbl := structAt[[7]uintptr](*structAt[uintptr](object))
	r, _, _ := syscall.SyscallN(vtbl[slot], append([]uintptr{object}, args...)...)
	return uint32(r)
}

// TestNativeNCLButtonDownLParam proves the difference between sending packed cursor
// coordinates and sending the address of a local POINTS value (tao 0.37.3
// window.rs:503-517) in WM_NCLBUTTONDOWN(HTCAPTION, ...) with the button released.
// The window is never shown and no OS input is sent.
func TestNativeNCLButtonDownLParam(t *testing.T) {
	user32 := syscall.NewLazyDLL("user32.dll")
	procSetWinEventHook := user32.NewProc("SetWinEventHook")
	procUnhookWinEvent := user32.NewProc("UnhookWinEvent")
	procGetCurrentThreadID := testKernel32.NewProc("GetCurrentThreadId")
	const (
		evMoveSizeStart = 0x000A
		evMoveSizeEnd   = 0x000B
		wmCancelMode    = 0x001F
		wmKeyDown       = 0x0100
		vkEscape        = 0x1B
		wmDone          = 0x8001 // WM_APP + 1
	)
	var activeEvents []string
	var activeHWND HWND
	hookCB := syscall.NewCallback(func(_, event, hwnd, object, child, _, _ uintptr) uintptr {
		if hwnd == activeHWND && int32(object) == 0 && int32(child) == 0 {
			switch uint32(event) {
			case evMoveSizeStart:
				activeEvents = append(activeEvents, "movesize-start")
			case evMoveSizeEnd:
				activeEvents = append(activeEvents, "movesize-end")
			}
		}
		return 0
	})
	runCase := func(name string, useAddr bool) ([]string, bool) {
		var events []string
		var draggingLeft bool
		stop := make(chan struct{})
		stopperDone := make(chan struct{})
		startedStopper := false
		withNativeLoop(t, func(_ *nativeSys, l *EventLoop) {
			var w *Window
			var hook uintptr
			posted := false
			finished := false
			l.RunReturn(func(event tao.Event, _ *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
				if e, ok := event.(tao.EventNewEvents); ok {
					if _, init := e.Cause.(tao.StartCauseInit); !init || posted {
						return
					}
					posted = true
					attrs := tao.DefaultWindowAttributes()
					attrs.Title = "ncl-lparam-probe"
					attrs.Visible = false
					attrs.InnerSize = dpi.PhysicalSize{Width: 320, Height: 200}
					var err error
					w, err = createWindow(l.target, attrs, DefaultPlatformSpecificWindowBuilderAttributes(), Hooks{})
					if err != nil {
						t.Errorf("%s: CreateWindow: %v", name, err)
						*cf = tao.ControlFlowExit
						return
					}
					activeHWND = w.hwnd
					activeEvents = nil
					tid, _, _ := procGetCurrentThreadID.Call()
					hook, _, _ = procSetWinEventHook.Call(evMoveSizeStart, evMoveSizeEnd, 0, hookCB, 0, tid, 0)
					pos, _ := sys.GetCursorPos()
					points := struct{ X, Y int16 }{X: int16(pos.X), Y: int16(pos.Y)}
					lparam := makeLParam(int16(pos.X), int16(pos.Y))
					if useAddr {
						lparam = uintptr(unsafe.Pointer(&points))
					}
					w.state.mu.Lock()
					w.state.dragging = true
					w.state.mu.Unlock()
					sys.PostMessage(w.hwnd, WM_NCLBUTTONDOWN, uintptr(HTCAPTION), lparam)
					runtime.KeepAlive(&points)
					hwnd := w.hwnd
					l.msgHook = func(msg *MSG) bool {
						if msg.Message == wmDone && msg.Hwnd == hwnd {
							if finished {
								return true
							}
							finished = true
							events = slices.Clone(activeEvents)
							w.state.mu.Lock()
							draggingLeft = w.state.dragging
							w.state.mu.Unlock()
							if hook != 0 {
								procUnhookWinEvent.Call(hook)
								hook = 0
							}
							w.Close()
							return true
						}
						return false
					}
					// Exit any nested DefWindowProcW move/size modal loop (l.msgHook does not
					// run inside it, so WM_TIMER in msgHook cannot break out on a real desktop).
					startedStopper = true
					go func() {
						defer close(stopperDone)
						for i := 0; i < 10; i++ {
							wait := 200 * time.Millisecond
							if i > 0 {
								wait = 100 * time.Millisecond
							}
							select {
							case <-stop:
								return
							case <-time.After(wait):
							}
							sys.PostMessage(hwnd, wmCancelMode, 0, 0)
							sys.PostMessage(hwnd, WM_LBUTTONUP, 0, 0)
							sys.PostMessage(hwnd, wmKeyDown, vkEscape, 0)
							sys.PostMessage(hwnd, wmDone, 0, 0)
						}
					}()
				} else if we, ok := event.(tao.EventWindow); ok {
					if _, gone := we.Event.(tao.WindowEventDestroyed); gone {
						*cf = tao.ControlFlowExit
					}
				}
			})
			close(stop)
			if startedStopper {
				<-stopperDone
			}
			if hook != 0 {
				procUnhookWinEvent.Call(hook)
			}
		})
		t.Logf("%s: events=%v draggingLeft=%v", name, events, draggingLeft)
		return events, draggingLeft
	}
	coordsEvents, coordsDragging := runCase("makeLParam(pos)", false)
	addrEvents, addrDragging := runCase("&points", true)
	t.Logf("WM_NCLBUTTONDOWN(HTCAPTION) button released: makeLParam -> events=%v draggingLeft=%v; &points -> events=%v draggingLeft=%v",
		coordsEvents, coordsDragging, addrEvents, addrDragging)
	if len(coordsEvents) != 0 && len(addrEvents) == 0 {
		t.Errorf("unexpected reversal: coords=%v addr=%v", coordsEvents, addrEvents)
	}
}
