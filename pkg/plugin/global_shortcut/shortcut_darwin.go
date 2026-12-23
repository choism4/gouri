//go:build darwin && !ios

package global_shortcut

import (
	"fmt"
	"structs"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
)

const (
	carbonCmdKey     uint32 = 0x0100
	carbonShiftKey   uint32 = 0x0200
	carbonOptionKey  uint32 = 0x0800
	carbonControlKey uint32 = 0x1000

	kEventClassKeyboard     uint32 = 0x6B657962 // 'keyb'
	kEventHotKeyPressed     uint32 = 5
	kEventHotKeyReleased    uint32 = 6
	kEventParamDirectObject uint32 = 0x2D2D2D2D // '----'
	typeEventHotKeyID       uint32 = 0x686B6964 // 'hkid'

	gouriHotKeySignature uint32 = 0x474F5552 // 'GOUR'

	// kEventHotKeyExclusive makes RegisterEventHotKey fail with eventHotKeyExistsErr
	// while another process holds the combination. Without it the call succeeds and
	// the hotkey silently never fires (global-hotkey passes it for the same reason).
	kEventHotKeyExclusive uint32 = 1 << 0

	carbonNoErr                int32 = 0
	carbonEventNotHandledErr   int32 = -9874
	carbonEventHotKeyExistsErr int32 = -9878
)

type carbonEventTypeSpec struct {
	_          structs.HostLayout
	EventClass uint32
	EventKind  uint32
}

type carbonHotKeyID struct {
	_         structs.HostLayout
	Signature uint32
	ID        uint32
}

var (
	carbonOnce sync.Once
	carbonErr  error

	carbonGetAppEventTarget func() uintptr
	carbonInstallHandler    func(target uintptr, handler uintptr, numTypes uint32, list *carbonEventTypeSpec, userData uintptr, outRef *uintptr) int32
	carbonRegisterHotKey    func(keyCode uint32, modifiers uint32, hotKeyID uint64, target uintptr, options uint32, outRef *uintptr) int32
	carbonUnregisterHotKey  func(hotKeyRef uintptr) int32
	carbonGetEventParameter func(event uintptr, name uint32, desiredType uint32, outActualType *uint32, bufSize uint32, outActualSize *uint32, outData unsafe.Pointer) int32
	carbonGetEventKind      func(event uintptr) uint32

	carbonHandlerInstalled sync.Once
	carbonHandlerErr       error
	carbonHandlerRef       uintptr
	carbonCallbackPtr      uintptr
)

func loadCarbon() error {
	carbonOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			carbonErr = fmt.Errorf("dlopen Carbon.framework: %w", err)
			return
		}
		bind := func(fn any, sym string) bool {
			addr, symErr := purego.Dlsym(lib, sym)
			if symErr != nil {
				carbonErr = fmt.Errorf("dlsym %s: %w", sym, symErr)
				return false
			}
			purego.RegisterFunc(fn, addr)
			return true
		}
		if !bind(&carbonGetAppEventTarget, "GetApplicationEventTarget") {
			return
		}
		if !bind(&carbonInstallHandler, "InstallEventHandler") {
			return
		}
		if !bind(&carbonRegisterHotKey, "RegisterEventHotKey") {
			return
		}
		if !bind(&carbonUnregisterHotKey, "UnregisterEventHotKey") {
			return
		}
		if !bind(&carbonGetEventParameter, "GetEventParameter") {
			return
		}
		if !bind(&carbonGetEventKind, "GetEventKind") {
			return
		}
	})
	return carbonErr
}

type darwinHotKeyEntry struct {
	ref       uintptr
	onTrigger func(ShortcutState)
	// pressed is only touched by the Carbon handler on the main thread.
	pressed bool
}

type darwinHotKeyEvent struct {
	onTrigger func(ShortcutState)
	state     ShortcutState
}

type darwinBackend struct {
	mu      sync.RWMutex
	entries map[uint32]*darwinHotKeyEntry

	// events delivers hotkey callbacks off the main thread in the order Carbon
	// reported them. One goroutine per event (the previous approach) could run a
	// Released handler before the matching Pressed one.
	events     chan darwinHotKeyEvent
	eventsOnce sync.Once

	// media holds media-key shortcuts, matched by the event tap (see
	// shortcut_media_darwin.go). mediaTap/mediaTapSource are main-thread only.
	media          map[uint32]*darwinMediaEntry
	mediaTap       uintptr
	mediaTapSource uintptr
}

var (
	sharedDarwinBackendOnce sync.Once
	sharedDarwinBackend     *darwinBackend
)

func defaultBackend() Backend {
	sharedDarwinBackendOnce.Do(func() {
		sharedDarwinBackend = newDarwinBackend()
	})
	return sharedDarwinBackend
}

func newDarwinBackend() *darwinBackend {
	return &darwinBackend{
		entries: make(map[uint32]*darwinHotKeyEntry),
		events:  make(chan darwinHotKeyEvent, 256),
	}
}

func (b *darwinBackend) startEventLoop() {
	b.eventsOnce.Do(func() {
		go func() {
			for ev := range b.events {
				ev.onTrigger(ev.state)
			}
		}()
	})
}

// handleHotKeyEventOnMain is the body of the Carbon event handler.
func (b *darwinBackend) handleHotKeyEventOnMain(event uintptr) int32 {
	var hkID carbonHotKeyID
	status := carbonGetEventParameter(
		event,
		kEventParamDirectObject,
		typeEventHotKeyID,
		nil,
		uint32(unsafe.Sizeof(hkID)),
		nil,
		unsafe.Pointer(&hkID),
	)
	if status != 0 || hkID.Signature != gouriHotKeySignature {
		// Not ours: let other handlers in the process see it.
		return carbonEventNotHandledErr
	}
	var state ShortcutState
	switch carbonGetEventKind(event) {
	case kEventHotKeyPressed:
		state = StatePressed
	case kEventHotKeyReleased:
		state = StateReleased
	default:
		return carbonEventNotHandledErr
	}
	b.mu.RLock()
	entry := b.entries[hkID.ID]
	b.mu.RUnlock()
	if entry == nil {
		return carbonEventNotHandledErr
	}
	b.deliverOnMain(entry, state)
	return carbonNoErr
}

// deliverOnMain queues a press/release for entry, dropping a duplicate press (or
// release) that arrives without the opposite transition.
func (b *darwinBackend) deliverOnMain(entry *darwinHotKeyEntry, state ShortcutState) {
	pressed := state == StatePressed
	if entry.pressed == pressed {
		return
	}
	entry.pressed = pressed
	if entry.onTrigger != nil {
		b.startEventLoop()
		b.events <- darwinHotKeyEvent{onTrigger: entry.onTrigger, state: state}
	}
}

func (b *darwinBackend) ensureHandlerOnMain() error {
	carbonHandlerInstalled.Do(func() {
		if err := loadCarbon(); err != nil {
			carbonHandlerErr = err
			return
		}
		carbonCallbackPtr = purego.NewCallback(func(_nextHandler uintptr, event uintptr, _userData uintptr) int32 {
			return b.handleHotKeyEventOnMain(event)
		})

		specs := [2]carbonEventTypeSpec{
			{EventClass: kEventClassKeyboard, EventKind: kEventHotKeyPressed},
			{EventClass: kEventClassKeyboard, EventKind: kEventHotKeyReleased},
		}
		target := carbonGetAppEventTarget()
		status := carbonInstallHandler(target, carbonCallbackPtr, uint32(len(specs)), &specs[0], 0, &carbonHandlerRef)
		if status != 0 {
			carbonHandlerErr = fmt.Errorf("InstallEventHandler returned OSStatus %d", status)
		}
	})
	return carbonHandlerErr
}

func (b *darwinBackend) Register(id uint32, accel Accelerator, onTrigger func(state ShortcutState)) error {
	if accel.MacMediaKey != 0 {
		return b.registerMediaKey(id, accel, onTrigger)
	}
	if !accel.HasMacKeyCode {
		// global-hotkey has no macOS key code for these either and refuses them.
		return fmt.Errorf("%s cannot be registered as a global shortcut on macOS", accel.Canonical)
	}
	if err := loadCarbon(); err != nil {
		return err
	}
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}

	var mods uint32
	if accel.Modifiers&ModSuper != 0 {
		mods |= carbonCmdKey
	}
	if accel.Modifiers&ModShift != 0 {
		mods |= carbonShiftKey
	}
	if accel.Modifiers&ModAlt != 0 {
		mods |= carbonOptionKey
	}
	if accel.Modifiers&ModControl != 0 {
		mods |= carbonControlKey
	}

	// Little-endian struct { uint32 signature; uint32 id; } packed into a single 64-bit register.
	packedID := uint64(gouriHotKeySignature) | (uint64(id) << 32)

	// Publish the entry before the hotkey exists so the very first press is delivered.
	entry := &darwinHotKeyEntry{onTrigger: onTrigger}
	b.mu.Lock()
	b.entries[id] = entry
	b.mu.Unlock()

	var regErr error
	objc.DispatchMainSync(func() {
		if err := b.ensureHandlerOnMain(); err != nil {
			regErr = err
			return
		}
		target := carbonGetAppEventTarget()
		var hotKeyRef uintptr
		status := carbonRegisterHotKey(accel.MacKeyCode, mods, packedID, target, kEventHotKeyExclusive, &hotKeyRef)
		if status == carbonEventHotKeyExistsErr {
			regErr = fmt.Errorf("%w: %s is already registered by another application", ErrShortcutAlreadyRegistered, accel.Canonical)
			return
		}
		if status != 0 {
			regErr = fmt.Errorf("RegisterEventHotKey returned OSStatus %d", status)
			return
		}
		b.mu.Lock()
		entry.ref = hotKeyRef
		b.mu.Unlock()
	})
	if regErr != nil {
		b.mu.Lock()
		if b.entries[id] == entry {
			delete(b.entries, id)
		}
		b.mu.Unlock()
		return regErr
	}
	return nil
}

func (b *darwinBackend) Unregister(id uint32) error {
	if b.unregisterMediaKey(id) {
		return nil
	}
	b.mu.Lock()
	entry := b.entries[id]
	delete(b.entries, id)
	b.mu.Unlock()
	if entry == nil || entry.ref == 0 {
		return nil
	}
	if err := loadCarbon(); err != nil {
		return err
	}
	var unregErr error
	objc.DispatchMainSync(func() {
		status := carbonUnregisterHotKey(entry.ref)
		if status != 0 {
			unregErr = fmt.Errorf("UnregisterEventHotKey returned OSStatus %d", status)
		}
	})
	return unregErr
}
