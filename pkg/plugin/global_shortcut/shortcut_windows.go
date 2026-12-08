//go:build windows

package global_shortcut

import (
	"fmt"
	"sync"
	"syscall"
)

var (
	user32DLL            = syscall.NewLazyDLL("user32.dll")
	procRegisterHotKey   = user32DLL.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32DLL.NewProc("UnregisterHotKey")
)

const (
	modAlt      uintptr = 0x0001
	modControl  uintptr = 0x0002
	modShift    uintptr = 0x0004
	modWin      uintptr = 0x0008
	modNoRepeat uintptr = 0x4000
)

type windowsHotKeyEntry struct {
	id        uint32
	onTrigger func(ShortcutState)
}

type windowsBackend struct {
	mu      sync.RWMutex
	entries map[uint32]*windowsHotKeyEntry
}

var (
	sharedWinBackendOnce sync.Once
	sharedWinBackend     *windowsBackend
)

func defaultBackend() Backend {
	sharedWinBackendOnce.Do(func() {
		sharedWinBackend = &windowsBackend{
			entries: make(map[uint32]*windowsHotKeyEntry),
		}
	})
	return sharedWinBackend
}

func (b *windowsBackend) Register(id uint32, accel Accelerator, onTrigger func(state ShortcutState)) error {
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

	r1, _, err := procRegisterHotKey.Call(0, uintptr(id), mods, uintptr(accel.WinVKCode))
	if r1 == 0 {
		return fmt.Errorf("RegisterHotKey(%s): %v", accel.Canonical, err)
	}
	b.mu.Lock()
	b.entries[id] = &windowsHotKeyEntry{id: id, onTrigger: onTrigger}
	b.mu.Unlock()
	return nil
}

func (b *windowsBackend) Unregister(id uint32) error {
	b.mu.Lock()
	delete(b.entries, id)
	b.mu.Unlock()
	r1, _, err := procUnregisterHotKey.Call(0, uintptr(id))
	if r1 == 0 {
		return fmt.Errorf("UnregisterHotKey(%d): %v", id, err)
	}
	return nil
}

// DispatchWMHotKey routes a WM_HOTKEY message ID into the registered shortcut callback.
func (b *windowsBackend) DispatchWMHotKey(id uint32) {
	b.mu.RLock()
	entry := b.entries[id]
	b.mu.RUnlock()
	if entry != nil && entry.onTrigger != nil {
		go entry.onTrigger(StatePressed)
	}
}
