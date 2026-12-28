// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from global-hotkey 0.8.0, src/platform_impl/windows/mod.rs.

package globalhotkey

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/rustio"
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	procRegisterClassW   = user32.NewProc("RegisterClassW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procRegisterHotKey   = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32.NewProc("UnregisterHotKey")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	procGetModuleHandleW = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

type wndClass struct { // WNDCLASSW
	style                        uint32
	wndProc                      uintptr
	classExtra, windowExtra      int32
	instance, icon, cursor, back uintptr
	menu, class                  *uint16
}

// Manager is GlobalHotKeyManager. The thread that makes it needs a message loop, and is the one that has to use it.
type Manager struct {
	version Version
	hwnd    uintptr
	onEvent func(Event)
}

var managers sync.Map // by hwnd

var windowClass = sync.OnceValue(func() *uint16 {
	name, _ := syscall.UTF16PtrFromString("global_hotkey_app")
	instance, _, _ := procGetModuleHandleW.Call(0)
	_, _, _ = procRegisterClassW.Call(uintptr(unsafe.Pointer(&wndClass{wndProc: syscall.NewCallback(windowProc), class: name, instance: instance})))
	return name
})

// NewManager is GlobalHotKeyManager::new. A press comes on the thread of the manager, a release on another one.
func NewManager(onEvent func(Event)) (*Manager, error) {
	return NewManagerForVersion(onEvent, V08)
}

// NewManagerForVersion selects the source release before registering any keys.
func NewManagerForVersion(onEvent func(Event), version Version) (*Manager, error) {
	const (
		noActivate, transparent, layered, toolWindow = 0x08000000, 0x20, 0x00080000, 0x80
		useDefault                                   = 0x80000000
	)
	instance, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, err := procCreateWindowExW.Call(noActivate|transparent|layered|toolWindow, uintptr(unsafe.Pointer(windowClass())), 0, 0, useDefault, 0, useDefault, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return nil, rustio.Error(err)
	}
	m := &Manager{version: version, hwnd: hwnd, onEvent: onEvent}
	managers.Store(hwnd, m)
	return m, nil
}

func (m *Manager) Close() {
	managers.Delete(m.hwnd)
	_, _, _ = procDestroyWindow.Call(m.hwnd)
}

func windowProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	const wmHotKey = 0x0312
	if msg == wmHotKey {
		if v, ok := managers.Load(hwnd); ok {
			m, id := v.(*Manager), uint32(wparam) //nolint:gosec // is an id
			m.onEvent(Event{id, true})
			go func() {
				for {
					if state, _, _ := procGetAsyncKeyState.Call(lparam >> 16 & 0xffff); uint16(state) == 0 { //nolint:gosec // is a SHORT
						m.onEvent(Event{id, false})
						return
					}
					time.Sleep(50 * time.Millisecond)
				}
			}()
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func (m *Manager) Register(h HotKey) error {
	const alt, control, shift, win, noRepeat = 1, 2, 4, 8, 0x4000
	mods := uintptr(noRepeat)
	if h.Mods.Contains(kt.ModifiersShift) {
		mods |= shift
	}
	if h.Mods.Intersects(kt.ModifiersSuper | kt.ModifiersMeta) {
		mods |= win
	}
	if h.Mods.Contains(kt.ModifiersAlt) {
		mods |= alt
	}
	if h.Mods.Contains(kt.ModifiersControl) {
		mods |= control
	}
	key, ok := virtualKeys[h.Key]
	if !ok {
		if m.version == V06 {
			return fmt.Errorf("Unable to register hotkey (unknown VKCode for this key: %v).", h.Key) //nolint:staticcheck // upstream text
		}
		return failedToRegister("Unknown VKCode for %v", h.Key)
	}
	const errAlreadyRegistered = syscall.Errno(1409) // ERROR_HOTKEY_ALREADY_REGISTERED
	if ok, _, err := procRegisterHotKey.Call(m.hwnd, uintptr(h.ID), mods, uintptr(key)); ok == 0 {
		if errors.Is(err, errAlreadyRegistered) {
			return m.version.alreadyRegistered(h)
		}
		return rustio.Error(err)
	}
	return nil
}

func (m *Manager) Unregister(h HotKey) error {
	if ok, _, _ := procUnregisterHotKey.Call(m.hwnd, uintptr(h.ID)); ok == 0 {
		return failedToUnregister(h)
	}
	return nil
}

// UnregisterAll ends with the first error.
func (m *Manager) UnregisterAll(hotkeys []HotKey) error {
	for _, h := range hotkeys {
		if err := m.Unregister(h); err != nil {
			return err
		}
	}
	return nil
}
