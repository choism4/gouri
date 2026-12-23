//go:build darwin && !ios

package global_shortcut

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// Media keys (play/pause, next, previous, fast forward, rewind) are not key codes
// Carbon can register. Like global-hotkey, they are matched from system-defined events
// seen by a session event tap, and matching events are swallowed.

const (
	kCGSessionEventTap         = 1
	kCGHeadInsertEventTap      = 0
	kCGEventTapOptionDefault   = 0
	kCGEventSystemDefined      = 14
	kCGEventTapDisabledByTO    = 0xFFFFFFFE
	kCGEventTapDisabledByInput = 0xFFFFFFFF

	nsEventTypeSystemDefined   = 14
	nsEventSubtypeAuxControlKB = 8 // NX_SUBTYPE_AUX_CONTROL_BUTTONS
)

var (
	quartzOnce sync.Once
	quartzErr  error

	cgEventTapCreate              func(tap, place, options uint32, mask uint64, callback, userInfo uintptr) uintptr
	cgEventTapEnable              func(tap uintptr, enable bool)
	cfMachPortCreateRunLoopSource func(alloc, port uintptr, order int) uintptr
	cfMachPortInvalidate          func(port uintptr)
	cfRunLoopGetMain              func() uintptr
	cfRunLoopAddSource            func(rl, source, mode uintptr)
	cfRunLoopRemoveSource         func(rl, source, mode uintptr)
	cfRelease                     func(ref uintptr)
	cfRunLoopCommonModes          uintptr
	mediaTapCallbackOnce          sync.Once
	mediaTapCallbackPtr           uintptr
	mediaTapCallbackBackend       *darwinBackend // main thread only
)

func loadQuartz() error {
	quartzOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			quartzErr = fmt.Errorf("dlopen CoreGraphics.framework: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			quartzErr = fmt.Errorf("dlopen CoreFoundation.framework: %w", err)
			return
		}
		bind := func(lib uintptr, fn any, sym string) bool {
			addr, symErr := purego.Dlsym(lib, sym)
			if symErr != nil {
				quartzErr = fmt.Errorf("dlsym %s: %w", sym, symErr)
				return false
			}
			purego.RegisterFunc(fn, addr)
			return true
		}
		if !bind(cg, &cgEventTapCreate, "CGEventTapCreate") ||
			!bind(cg, &cgEventTapEnable, "CGEventTapEnable") ||
			!bind(cf, &cfMachPortCreateRunLoopSource, "CFMachPortCreateRunLoopSource") ||
			!bind(cf, &cfMachPortInvalidate, "CFMachPortInvalidate") ||
			!bind(cf, &cfRunLoopGetMain, "CFRunLoopGetMain") ||
			!bind(cf, &cfRunLoopAddSource, "CFRunLoopAddSource") ||
			!bind(cf, &cfRunLoopRemoveSource, "CFRunLoopRemoveSource") ||
			!bind(cf, &cfRelease, "CFRelease") {
			return
		}
		var cfStringCreateWithCString func(alloc uintptr, cstr *byte, encoding uint32) uintptr
		if !bind(cf, &cfStringCreateWithCString, "CFStringCreateWithCString") {
			return
		}
		// Run loop modes are compared by string value, so an equal string (kept for
		// the life of the process) stands in for the kCFRunLoopCommonModes constant.
		const kCFStringEncodingUTF8 = 0x08000100
		name := []byte("kCFRunLoopCommonModes\x00")
		cfRunLoopCommonModes = cfStringCreateWithCString(0, &name[0], kCFStringEncodingUTF8)
		if cfRunLoopCommonModes == 0 {
			quartzErr = fmt.Errorf("CFStringCreateWithCString(kCFRunLoopCommonModes) failed")
		}
	})
	return quartzErr
}

type darwinMediaEntry struct {
	mods      Modifiers
	nxKeyType uint32
	entry     *darwinHotKeyEntry
}

// registerMediaKey adds a media-key shortcut and starts the event tap if needed.
func (b *darwinBackend) registerMediaKey(id uint32, accel Accelerator, onTrigger func(ShortcutState)) error {
	if err := loadQuartz(); err != nil {
		return err
	}
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	media := &darwinMediaEntry{
		mods:      accel.Modifiers,
		nxKeyType: accel.MacMediaKey,
		entry:     &darwinHotKeyEntry{onTrigger: onTrigger},
	}
	var startErr error
	objc.DispatchMainSync(func() {
		b.mu.Lock()
		if b.media == nil {
			b.media = make(map[uint32]*darwinMediaEntry)
		}
		b.media[id] = media
		b.mu.Unlock()
		if err := b.startMediaTapOnMain(); err != nil {
			b.mu.Lock()
			delete(b.media, id)
			b.mu.Unlock()
			startErr = err
		}
	})
	return startErr
}

// unregisterMediaKey removes a media-key shortcut; it reports false when id is not one.
func (b *darwinBackend) unregisterMediaKey(id uint32) bool {
	b.mu.Lock()
	_, ok := b.media[id]
	delete(b.media, id)
	empty := len(b.media) == 0
	b.mu.Unlock()
	if ok && empty {
		objc.DispatchMainSync(b.stopMediaTapOnMain)
	}
	return ok
}

func (b *darwinBackend) startMediaTapOnMain() error {
	if b.mediaTap != 0 {
		return nil
	}
	mediaTapCallbackOnce.Do(func() {
		// One process-wide callback; it routes to the backend that owns the tap.
		mediaTapCallbackPtr = purego.NewCallback(func(_proxy uintptr, evType uintptr, event uintptr, _userInfo uintptr) uintptr {
			if be := mediaTapCallbackBackend; be != nil {
				return be.handleMediaTapEventOnMain(uint32(evType), event)
			}
			return event
		})
	})
	mediaTapCallbackBackend = b
	tap := cgEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionDefault,
		uint64(1)<<kCGEventSystemDefined, mediaTapCallbackPtr, 0)
	if tap == 0 {
		return fmt.Errorf("media key shortcuts need an event tap, which macOS refused; grant the app Accessibility (Input Monitoring) permission")
	}
	source := cfMachPortCreateRunLoopSource(0, tap, 0)
	if source == 0 {
		cfMachPortInvalidate(tap)
		cfRelease(tap)
		return fmt.Errorf("CFMachPortCreateRunLoopSource failed for the media key event tap")
	}
	cfRunLoopAddSource(cfRunLoopGetMain(), source, cfRunLoopCommonModes)
	cgEventTapEnable(tap, true)
	b.mediaTap, b.mediaTapSource = tap, source
	return nil
}

func (b *darwinBackend) stopMediaTapOnMain() {
	b.mu.RLock()
	stillUsed := len(b.media) > 0
	b.mu.RUnlock()
	if stillUsed || b.mediaTap == 0 {
		return
	}
	cfRunLoopRemoveSource(cfRunLoopGetMain(), b.mediaTapSource, cfRunLoopCommonModes)
	cfRelease(b.mediaTapSource)
	cfMachPortInvalidate(b.mediaTap)
	cfRelease(b.mediaTap)
	b.mediaTap, b.mediaTapSource = 0, 0
}

// handleMediaTapEventOnMain is the event tap callback. It returns 0 to swallow an
// event that matched a registered media-key shortcut and the event otherwise.
func (b *darwinBackend) handleMediaTapEventOnMain(evType uint32, event uintptr) uintptr {
	if evType == kCGEventTapDisabledByTO || evType == kCGEventTapDisabledByInput {
		// macOS disables slow taps; turn it back on like a well-behaved tap must.
		if b.mediaTap != 0 {
			cgEventTapEnable(b.mediaTap, true)
		}
		return event
	}
	if evType != kCGEventSystemDefined || event == 0 {
		return event
	}
	var (
		matched *darwinHotKeyEntry
		pressed bool
		repeat  bool
	)
	objc.AutoreleasePool(func() {
		nsEvent := pureobjc.ID(objc.Class("NSEvent")).Send(objc.Sel("eventWithCGEvent:"), event)
		if nsEvent == 0 ||
			objc.SendUintptr(nsEvent, objc.Sel("type")) != nsEventTypeSystemDefined ||
			int16(objc.SendUintptr(nsEvent, objc.Sel("subtype"))) != nsEventSubtypeAuxControlKB {
			return
		}
		var nx uint32
		nx, pressed, repeat = decodeMediaKeyEvent(int64(objc.SendUintptr(nsEvent, objc.Sel("data1"))))
		mods := modifiersFromNSEventFlags(uint64(objc.SendUintptr(nsEvent, objc.Sel("modifierFlags"))))
		b.mu.RLock()
		for _, m := range b.media {
			if m.nxKeyType == nx && m.mods == mods {
				matched = m.entry
				break
			}
		}
		b.mu.RUnlock()
	})
	if matched == nil {
		return event
	}
	if !repeat {
		state := StateReleased
		if pressed {
			state = StatePressed
		}
		b.deliverOnMain(matched, state)
	}
	return 0
}
