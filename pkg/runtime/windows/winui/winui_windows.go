//go:build windows

// Package winui runs a dedicated Win32 UI thread for Windows plugins.
//
// Win32 delivers window and thread messages only to the thread that created the
// window (or registered the hot key / notify icon) and only while that thread pumps
// messages. Plugin commands arrive on arbitrary goroutines whose OS threads have no
// message loop, so anything registered there (RegisterHotKey, Shell_NotifyIcon
// callbacks, TrackPopupMenu owners) silently never fires. Thread owns one locked OS
// thread with a message loop and a hidden top-level window that plugins register
// against. The window is top-level, not HWND_MESSAGE, because broadcast messages such
// as "TaskbarCreated" are not delivered to message-only windows.
package winui

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")

	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procGetCurrentThreadID     = kernel32.NewProc("GetCurrentThreadId")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procCoInitializeEx         = ole32.NewProc("CoInitializeEx")
)

const (
	coinitApartmentThreaded = 0x2

	wsExNoActivate  = 0x08000000
	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExTransparent = 0x00000020
	wsOverlapped    = 0x00000000
	cwUseDefault    = ^uintptr(0x7fffffff)

	// wmRunQueue asks the UI thread to drain queued closures.
	wmRunQueue = 0x8000 + 0x51 // WM_APP + 0x51

	className = "GouriPluginUIThread"
)

// Handler handles one window message on the UI thread. Returning handled=true stops
// further handlers and DefWindowProc and makes result the message result.
type Handler func(hwnd uintptr, msg uint32, wParam, lParam uintptr) (result uintptr, handled bool)

type handlerEntry struct {
	id uint64
	fn Handler
}

type queued struct {
	fn   func()
	done chan any // receives the recovered panic value, or nil
}

// Thread is a locked OS thread running a Win32 message loop with a hidden window.
type Thread struct {
	hwnd uintptr
	tid  uint32

	mu       sync.Mutex
	queue    []queued
	handlers map[uint32][]handlerEntry
	nextID   uint64
}

var (
	sharedOnce   sync.Once
	sharedThread *Thread
	sharedErr    error

	// The window procedure is a single process-wide callback; it routes to the
	// shared thread (there is exactly one).
	wndProcOnce         sync.Once
	wndProcPtr          uintptr
	sharedThreadForProc atomic.Pointer[Thread]
)

// Shared returns the process-wide plugin UI thread, starting it on first use.
func Shared() (*Thread, error) {
	sharedOnce.Do(func() {
		sharedThread, sharedErr = start()
	})
	return sharedThread, sharedErr
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type msgW struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
	private uint32
}

func start() (*Thread, error) {
	t := &Thread{handlers: make(map[uint32][]handlerEntry)}
	ready := make(chan error, 1)
	go t.loop(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return t, nil
}

func (t *Thread) loop(ready chan<- error) {
	// The thread owns the window and every hot key / notify icon registered on it,
	// so it is never unlocked or returned to the scheduler.
	runtime.LockOSThread()

	// Shell APIs used from this thread (icons, popup menus) expect an STA.
	_, _, _ = procCoInitializeEx.Call(0, coinitApartmentThreaded)

	tid, _, _ := procGetCurrentThreadID.Call()
	t.tid = uint32(tid)

	wndProcOnce.Do(func() { wndProcPtr = syscall.NewCallback(sharedWndProc) })
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cls, _ := syscall.UTF16PtrFromString(className)
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   wndProcPtr,
		hInstance:     hInst,
		lpszClassName: cls,
	}
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		ready <- fmt.Errorf("winui: RegisterClassExW: %v", err)
		return
	}
	hwnd, _, err := procCreateWindowExW.Call(
		wsExNoActivate|wsExTransparent|wsExLayered|wsExToolWindow,
		uintptr(unsafe.Pointer(cls)),
		0,
		wsOverlapped,
		cwUseDefault, 0, cwUseDefault, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		ready <- fmt.Errorf("winui: CreateWindowExW: %v", err)
		return
	}
	t.hwnd = hwnd
	sharedThreadForProc.Store(t)
	ready <- nil

	var m msgW
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// HWND returns the hidden window owned by the UI thread.
func (t *Thread) HWND() uintptr { return t.hwnd }

// ThreadID returns the OS thread ID of the UI thread.
func (t *Thread) ThreadID() uint32 { return t.tid }

// IsCurrent reports whether the caller is running on the UI thread.
func (t *Thread) IsCurrent() bool {
	tid, _, _ := procGetCurrentThreadID.Call()
	return uint32(tid) == t.tid
}

// Call runs fn on the UI thread and returns its error. A panic in fn is recovered
// and returned as an error. Calls made from the UI thread itself run inline.
func (t *Thread) Call(fn func() error) error {
	var err error
	if t.IsCurrent() {
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("winui: panic on UI thread: %v", r)
				}
			}()
			err = fn()
		}()
		return err
	}
	done := make(chan any, 1)
	t.mu.Lock()
	t.queue = append(t.queue, queued{fn: func() { err = fn() }, done: done})
	t.mu.Unlock()
	if r, _, perr := procPostMessageW.Call(t.hwnd, wmRunQueue, 0, 0); r == 0 {
		// Without the wake-up the closure would wait for an unrelated message.
		t.mu.Lock()
		for i, q := range t.queue {
			if q.done == done {
				t.queue = append(t.queue[:i], t.queue[i+1:]...)
				break
			}
		}
		t.mu.Unlock()
		return fmt.Errorf("winui: PostMessageW: %v", perr)
	}
	if p := <-done; p != nil {
		return fmt.Errorf("winui: panic on UI thread: %v", p)
	}
	return err
}

// Post runs fn on the UI thread without waiting. Panics are recovered and dropped
// after being reported to onPanic (when non-nil).
func (t *Thread) Post(fn func(), onPanic func(any)) error {
	done := make(chan any, 1)
	t.mu.Lock()
	t.queue = append(t.queue, queued{fn: fn, done: done})
	t.mu.Unlock()
	if r, _, err := procPostMessageW.Call(t.hwnd, wmRunQueue, 0, 0); r == 0 {
		return fmt.Errorf("winui: PostMessageW: %v", err)
	}
	if onPanic != nil {
		go func() {
			if p := <-done; p != nil {
				onPanic(p)
			}
		}()
	}
	return nil
}

// AddHandler registers fn for msg and returns a function that removes it.
func (t *Thread) AddHandler(msg uint32, fn Handler) (remove func()) {
	t.mu.Lock()
	t.nextID++
	id := t.nextID
	t.handlers[msg] = append(t.handlers[msg], handlerEntry{id: id, fn: fn})
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		list := t.handlers[msg]
		for i, h := range list {
			if h.id == id {
				t.handlers[msg] = append(list[:i:i], list[i+1:]...)
				break
			}
		}
		if len(t.handlers[msg]) == 0 {
			delete(t.handlers, msg)
		}
	}
}

// RegisterWindowMessage returns the system-wide message ID for name.
func RegisterWindowMessage(name string) (uint32, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, callErr := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(p)))
	if r == 0 {
		return 0, fmt.Errorf("winui: RegisterWindowMessageW(%q): %v", name, callErr)
	}
	return uint32(r), nil
}

func (t *Thread) drain() {
	for {
		t.mu.Lock()
		if len(t.queue) == 0 {
			t.mu.Unlock()
			return
		}
		q := t.queue[0]
		t.queue = t.queue[1:]
		t.mu.Unlock()
		func() {
			var p any
			defer func() {
				if r := recover(); r != nil {
					p = r
				}
				q.done <- p
			}()
			q.fn()
		}()
	}
}

func (t *Thread) dispatch(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
	if msg == wmRunQueue {
		t.drain()
		return 0, true
	}
	t.mu.Lock()
	list := append([]handlerEntry(nil), t.handlers[msg]...)
	t.mu.Unlock()
	for _, h := range list {
		if res, handled := callHandler(h.fn, hwnd, msg, wParam, lParam); handled {
			return res, true
		}
	}
	return 0, false
}

// callHandler shields the window procedure: a Go panic unwinding through a Win32
// callback frame aborts the process.
func callHandler(fn Handler, hwnd uintptr, msg uint32, wParam, lParam uintptr) (res uintptr, handled bool) {
	defer func() {
		if r := recover(); r != nil {
			res, handled = 0, false
		}
	}()
	return fn(hwnd, msg, wParam, lParam)
}

func sharedWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if t := sharedThreadForProc.Load(); t != nil && t.hwnd == hwnd {
		if res, handled := t.dispatch(hwnd, uint32(msg), wParam, lParam); handled {
			return res
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}
