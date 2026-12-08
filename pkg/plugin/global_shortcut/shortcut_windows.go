//go:build windows

package global_shortcut

import (
	"fmt"
	"sync"
	"syscall"

	"github.com/choism4/gouri/pkg/runtime/windows/winui"
)

var (
	user32DLL            = syscall.NewLazyDLL("user32.dll")
	procRegisterHotKey   = user32DLL.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32DLL.NewProc("UnregisterHotKey")
	procSetTimer         = user32DLL.NewProc("SetTimer")
	procKillTimer        = user32DLL.NewProc("KillTimer")
	procGetAsyncKeyState = user32DLL.NewProc("GetAsyncKeyState")
)

const (
	modAlt      uintptr = 0x0001
	modControl  uintptr = 0x0002
	modShift    uintptr = 0x0004
	modWin      uintptr = 0x0008
	modNoRepeat uintptr = 0x4000

	wmHotKey = 0x0312
	wmTimer  = 0x0113

	// releasePollMS matches global-hotkey's RELEASE_POLL_INTERVAL_MS: Windows reports
	// only the press of a hot key, so the release is detected by polling the key.
	releasePollMS = 50
	// Timer IDs are offset so they cannot collide with other timers on the shared
	// UI window and are never zero.
	hotKeyTimerBase = 0x47530000
)

type windowsHotKeyEntry struct {
	id        uint32
	vk        uint32
	pressed   bool
	onTrigger func(ShortcutState)
}

// windowsBackend registers hot keys on the plugin UI thread's window, so WM_HOTKEY
// is delivered to a thread that pumps messages. Callbacks run in order on one
// dispatcher goroutine, never on the UI thread.
type windowsBackend struct {
	mu      sync.Mutex
	entries map[uint32]*windowsHotKeyEntry
	ui      *winui.Thread
	uiErr   error
	once    sync.Once

	// Callbacks are delivered in order (Pressed before Released, as upstream
	// global-hotkey does) by one goroutine draining this queue, so the UI thread
	// never blocks on a handler.
	qmu     sync.Mutex
	queue   []func()
	qsignal chan struct{}
}

// deliver queues fn for the ordered callback goroutine.
func (b *windowsBackend) deliver(fn func()) {
	b.qmu.Lock()
	b.queue = append(b.queue, fn)
	b.qmu.Unlock()
	select {
	case b.qsignal <- struct{}{}:
	default:
	}
}

func (b *windowsBackend) runCallbacks() {
	for range b.qsignal {
		for {
			b.qmu.Lock()
			if len(b.queue) == 0 {
				b.qmu.Unlock()
				break
			}
			fn := b.queue[0]
			b.queue[0] = nil
			b.queue = b.queue[1:]
			b.qmu.Unlock()
			fn()
		}
	}
}

var (
	sharedWinBackendOnce sync.Once
	sharedWinBackend     *windowsBackend
)

func defaultBackend() Backend {
	sharedWinBackendOnce.Do(func() {
		sharedWinBackend = &windowsBackend{
			entries: make(map[uint32]*windowsHotKeyEntry),
			qsignal: make(chan struct{}, 1),
		}
		go sharedWinBackend.runCallbacks()
	})
	return sharedWinBackend
}

func (b *windowsBackend) thread() (*winui.Thread, error) {
	b.once.Do(func() {
		b.ui, b.uiErr = winui.Shared()
		if b.uiErr != nil {
			return
		}
		b.ui.AddHandler(wmHotKey, func(_ uintptr, _ uint32, wParam, _ uintptr) (uintptr, bool) {
			b.onHotKey(uint32(wParam))
			return 0, true
		})
		b.ui.AddHandler(wmTimer, func(hwnd uintptr, _ uint32, wParam, _ uintptr) (uintptr, bool) {
			if wParam < hotKeyTimerBase {
				return 0, false
			}
			return 0, b.onReleasePoll(hwnd, uint32(wParam-hotKeyTimerBase))
		})
	})
	return b.ui, b.uiErr
}

func (b *windowsBackend) Register(id uint32, accel Accelerator, onTrigger func(state ShortcutState)) error {
	ui, err := b.thread()
	if err != nil {
		return err
	}
	var mods uintptr = modNoRepeat
	if accel.Modifiers&ModAlt != 0 {
		mods |= modAlt
	}
	if accel.Modifiers&ModControl != 0 {
		mods |= modControl
	}
	if accel.Modifiers&ModShift != 0 {
		mods |= modShift
	}
	if accel.Modifiers&ModSuper != 0 {
		mods |= modWin
	}
	if accel.WinVKCode == 0 {
		return fmt.Errorf("RegisterHotKey(%s): no Windows virtual-key code for this key", accel.Canonical)
	}

	// Record the entry before registering: WM_HOTKEY can arrive as soon as
	// RegisterHotKey returns.
	b.mu.Lock()
	b.entries[id] = &windowsHotKeyEntry{id: id, vk: accel.WinVKCode, onTrigger: onTrigger}
	b.mu.Unlock()

	err = ui.Call(func() error {
		r1, _, callErr := procRegisterHotKey.Call(ui.HWND(), uintptr(id), mods, uintptr(accel.WinVKCode))
		if r1 == 0 {
			return fmt.Errorf("RegisterHotKey(%s): %v", accel.Canonical, callErr)
		}
		return nil
	})
	if err != nil {
		b.mu.Lock()
		delete(b.entries, id)
		b.mu.Unlock()
	}
	return err
}

func (b *windowsBackend) Unregister(id uint32) error {
	ui, err := b.thread()
	if err != nil {
		return err
	}
	b.mu.Lock()
	delete(b.entries, id)
	b.mu.Unlock()
	return ui.Call(func() error {
		_, _, _ = procKillTimer.Call(ui.HWND(), hotKeyTimerBase+uintptr(id))
		r1, _, callErr := procUnregisterHotKey.Call(ui.HWND(), uintptr(id))
		if r1 == 0 {
			return fmt.Errorf("UnregisterHotKey(%d): %v", id, callErr)
		}
		return nil
	})
}

// onHotKey runs on the UI thread for WM_HOTKEY.
func (b *windowsBackend) onHotKey(id uint32) {
	b.mu.Lock()
	entry := b.entries[id]
	firstPress := entry != nil && !entry.pressed
	if firstPress {
		entry.pressed = true
	}
	b.mu.Unlock()
	if entry == nil {
		return
	}
	if firstPress {
		_, _, _ = procSetTimer.Call(b.ui.HWND(), hotKeyTimerBase+uintptr(id), releasePollMS, 0)
	}
	if entry.onTrigger != nil {
		cb := entry.onTrigger
		b.deliver(func() { cb(StatePressed) })
	}
}

// onReleasePoll runs on the UI thread for the per-hot-key release timer.
func (b *windowsBackend) onReleasePoll(hwnd uintptr, id uint32) bool {
	b.mu.Lock()
	entry := b.entries[id]
	b.mu.Unlock()
	if entry == nil {
		_, _, _ = procKillTimer.Call(hwnd, hotKeyTimerBase+uintptr(id))
		return true
	}
	state, _, _ := procGetAsyncKeyState.Call(uintptr(entry.vk))
	if int16(state) < 0 { // high bit: key still down
		return true
	}
	_, _, _ = procKillTimer.Call(hwnd, hotKeyTimerBase+uintptr(id))
	b.mu.Lock()
	entry.pressed = false
	b.mu.Unlock()
	if entry.onTrigger != nil {
		cb := entry.onTrigger
		b.deliver(func() { cb(StateReleased) })
	}
	return true
}
