//go:build !ios

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from global-hotkey 0.8.0, src/platform_impl/macos/mod.rs and src/platform_impl/macos/ffi.rs.

package globalhotkey

import (
	"errors"
	"fmt"
	"slices"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/sys/objc"
)

// carbon has the functions of Carbon, CoreGraphics and CoreFoundation.
var carbon = sync.OnceValues(func() (c struct {
	target                func() uintptr
	install               func(target, handler uintptr, count uint64, types *[2]eventType, user uintptr, out *uintptr) int32
	remove                func(handler uintptr) int32
	register              func(key, mods uint32, id uint64, target uintptr, options uint32, out *uintptr) int32
	unregister            func(hotkey uintptr) int32
	kind                  func(event uintptr) uint32
	parameter             func(event uintptr, name, typ uint32, actual *uint32, size uint64, actualSize *uint64, out *hotKeyID) int32
	createTap             func(tap, place, options uint32, mask uint64, callback, user uintptr) uintptr
	enableTap             func(tap uintptr, enable bool)
	createSource          func(allocator, port uintptr, order int) uintptr
	invalidate, release   func(ref uintptr)
	mainLoop              func() uintptr
	addSource, dropSource func(loop, source, mode uintptr)
	commonModes           uintptr
}, err error,
) {
	for path, functions := range map[string]map[string]any{
		"/System/Library/Frameworks/Carbon.framework/Carbon": {
			"GetApplicationEventTarget": &c.target, "InstallEventHandler": &c.install, "RemoveEventHandler": &c.remove, "RegisterEventHotKey": &c.register,
			"UnregisterEventHotKey": &c.unregister, "GetEventKind": &c.kind, "GetEventParameter": &c.parameter,
		},
		"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics": {"CGEventTapCreate": &c.createTap, "CGEventTapEnable": &c.enableTap},
		"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation": {
			"CFMachPortCreateRunLoopSource": &c.createSource, "CFMachPortInvalidate": &c.invalidate, "CFRelease": &c.release, "CFRunLoopGetMain": &c.mainLoop,
			"CFRunLoopAddSource": &c.addSource, "CFRunLoopRemoveSource": &c.dropSource, "kCFRunLoopCommonModes": &c.commonModes,
		},
	} {
		lib, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return c, err
		}
		for name, f := range functions {
			symbol, err := purego.Dlsym(lib, name)
			if err != nil {
				return c, err
			}
			if v, ok := f.(*uintptr); ok {
				*v = **(**uintptr)(unsafe.Pointer(&symbol)) //nolint:govet // is the address of a variable of the system
			} else {
				purego.RegisterFunc(f, symbol)
			}
		}
	}
	return c, nil
})

type (
	eventType struct {
		_           structs.HostLayout
		class, kind uint32
	}
	hotKeyID struct {
		_             structs.HostLayout
		signature, id uint32
	}
)

const (
	classKeyboard, hotKeyPressed, hotKeyReleased = 0x6b657962, 5, 6 // keyb
	directObject, typeHotKeyID                   = 0x2d2d2d2d, 0x686b6964
	signature                                    = 0x68747273 // htrs
	notHandled                                   = -9874      // eventNotHandledErr
)

// callbacks are for all managers: purego never frees one.
var callbacks = sync.OnceValues(func() (hotKey, media uintptr) { return purego.NewCallback(onHotKey), purego.NewCallback(onMedia) })

// Manager is GlobalHotKeyManager. All of it belongs to the main thread.
type Manager struct {
	version     Version
	number      uintptr
	onEvent     func(Event)
	handler     uintptr
	hotkeys     map[uint32]uintptr
	media       []HotKey
	tap, source uintptr
}

// managers are those that callbacks find by their number.
var managers struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*Manager
}

func managerOf(number uintptr) *Manager {
	managers.Lock()
	defer managers.Unlock()
	return managers.all[number]
}

// NewManager is GlobalHotKeyManager::new. Events come on the main thread.
func NewManager(onEvent func(Event)) (*Manager, error) {
	return NewManagerForVersion(onEvent, V08)
}

// NewManagerForVersion selects the source release before registering any keys.
func NewManagerForVersion(onEvent func(Event), version Version) (*Manager, error) {
	c, err := carbon()
	if err != nil {
		return nil, err
	}
	hotKey, _ := callbacks()
	managers.Lock()
	defer managers.Unlock()
	managers.last++
	m := &Manager{version: version, number: managers.last, onEvent: onEvent, hotkeys: map[uint32]uintptr{}}
	types := [2]eventType{{class: classKeyboard, kind: hotKeyPressed}, {class: classKeyboard, kind: hotKeyReleased}}
	if status := c.install(c.target(), hotKey, uint64(len(types)), &types, m.number, &m.handler); status != 0 {
		return nil, errors.New("InstallEventHandler failed")
	}
	if managers.all == nil {
		managers.all = map[uintptr]*Manager{}
	}
	managers.all[m.number] = m
	return m, nil
}

func (m *Manager) Close() {
	c, _ := carbon()
	for _, ref := range m.hotkeys {
		c.unregister(ref)
	}
	m.hotkeys, m.media = nil, nil
	c.remove(m.handler)
	m.stopWatchingMediaKeys()
	managers.Lock()
	defer managers.Unlock()
	delete(managers.all, m.number)
}

func (m *Manager) Register(h HotKey) error {
	c, _ := carbon()
	var mods uint32
	if h.Mods.Contains(kt.ModifiersShift) {
		mods |= 512
	}
	if h.Mods.Intersects(kt.ModifiersSuper | kt.ModifiersMeta) {
		mods |= 256
	}
	if h.Mods.Contains(kt.ModifiersAlt) {
		mods |= 2048
	}
	if h.Mods.Contains(kt.ModifiersControl) {
		mods |= 4096
	}
	if code, ok := scancodes[h.Key]; ok {
		var ref uintptr
		// The id is a struct of two numbers, which fits into one register.
		if status := c.register(code, mods, signature|uint64(h.ID)<<32, c.target(), 0, &ref); status != 0 {
			if m.version == V06 {
				return failedToRegister("%v", h.Key)
			}
			return failedToRegister("RegisterEventHotKey failed for %v", h.Key)
		}
		m.hotkeys[h.ID] = ref
		return nil
	}
	if !isMediaKey(h.Key) {
		if m.version == V06 {
			return fmt.Errorf("Unable to register accelerator (unknown scancode for this key: %v).", h.Key) //nolint:staticcheck // upstream text
		}
		return failedToRegister("Unknown scancode for %v", h.Key)
	}
	if slices.Contains(m.media, h) {
		return m.version.alreadyRegistered(h)
	}
	m.media = append(m.media, h)
	return m.startWatchingMediaKeys()
}

func (m *Manager) Unregister(h HotKey) error {
	c, _ := carbon()
	if isMediaKey(h.Key) {
		m.media = slices.DeleteFunc(m.media, func(o HotKey) bool { return o == h })
		if len(m.media) == 0 {
			m.stopWatchingMediaKeys()
		}
	} else if ref, ok := m.hotkeys[h.ID]; ok {
		delete(m.hotkeys, h.ID)
		if c.unregister(ref) != 0 {
			return failedToUnregister(h)
		}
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

func onHotKey(_, event, user uintptr) int32 {
	c, _ := carbon()
	var id hotKeyID
	// Upstream also takes the hotkeys of others in the program. Those of pkg/plugin/global_shortcut would not work then.
	if c.parameter(event, directObject, typeHotKeyID, nil, uint64(unsafe.Sizeof(id)), nil, &id) != 0 || id.signature != signature {
		return notHandled
	}
	if m := managerOf(user); m != nil {
		switch c.kind(event) {
		case hotKeyPressed:
			m.onEvent(Event{id.id, true})
		case hotKeyReleased:
			m.onEvent(Event{id.id, false})
		}
	}
	return 0
}

var errMediaKeys = errors.New("Failed to watch media key event") //nolint:staticcheck // the text of global-hotkey

const systemDefined = 14 // CGEventType::SystemDefined and NSEventTypeSystemDefined

func (m *Manager) startWatchingMediaKeys() error {
	if m.tap != 0 {
		return nil
	}
	c, _ := carbon()
	_, media := callbacks()
	const session, headInsert, active = 1, 0, 0
	tap := c.createTap(session, headInsert, active, 1<<systemDefined, media, m.number)
	if tap == 0 {
		return errMediaKeys
	}
	source := c.createSource(0, tap, 0)
	if source == 0 {
		c.invalidate(tap)
		c.release(tap)
		return errMediaKeys
	}
	m.tap, m.source = tap, source
	c.addSource(c.mainLoop(), source, c.commonModes)
	c.enableTap(tap, true)
	return nil
}

func (m *Manager) stopWatchingMediaKeys() {
	if m.tap == 0 {
		return
	}
	c, _ := carbon()
	c.dropSource(c.mainLoop(), m.source, c.commonModes)
	c.release(m.source)
	c.invalidate(m.tap)
	c.release(m.tap)
	m.tap, m.source = 0, 0
}

// mediaKeys are the keys by NX_KEYTYPE.
var mediaKeys = map[int]kt.Code{16: kt.CodeMediaPlayPause, 17: kt.CodeMediaTrackNext, 18: kt.CodeMediaTrackPrevious, 19: kt.CodeMediaFastForward, 20: kt.CodeMediaRewind}

func isMediaKey(key kt.Code) bool {
	for _, k := range mediaKeys {
		if k == key {
			return true
		}
	}
	return false
}

// onMedia returns zero for an event that nobody else may get.
func onMedia(_, typ, event, user uintptr) uintptr {
	m := managerOf(user)
	if uint32(typ) != systemDefined || m == nil { //nolint:gosec // has 32 bits
		return event
	}
	h, pressed := HotKey{}, false
	objc.AutoreleasePool(func() {
		e := pureobjc.ID(objc.Class("NSEvent")).Send(objc.Sel("eventWithCGEvent:"), event)
		const auxControlButtons = 8
		if e == 0 || objc.SendUintptr(e, objc.Sel("type")) != systemDefined || int16(objc.SendUintptr(e, objc.Sel("subtype"))) != auxControlButtons { //nolint:gosec // is a short
			return
		}
		h, pressed = mediaKey(int(objc.SendUintptr(e, objc.Sel("data1"))), objc.SendUintptr(e, objc.Sel("modifierFlags"))) //nolint:gosec // is a number with a sign
	})
	if !slices.Contains(m.media, h) {
		return event
	}
	m.onEvent(Event{h.ID, pressed})
	return 0
}

// mediaKey reads an event of the keys that are not letters.
func mediaKey(data int, flags uintptr) (h HotKey, pressed bool) {
	code, ok := mediaKeys[data&0xffff0000>>16]
	if !ok {
		return HotKey{}, false
	}
	var mods kt.Modifiers
	for bit, m := range map[uintptr]kt.Modifiers{1 << 17: kt.ModifiersShift, 1 << 18: kt.ModifiersControl, 1 << 19: kt.ModifiersAlt, 1 << 20: kt.ModifiersMeta} {
		if flags&bit != 0 {
			mods |= m
		}
	}
	return NewHotKey(mods, code), data&0xff00>>8 == 0xa
}
