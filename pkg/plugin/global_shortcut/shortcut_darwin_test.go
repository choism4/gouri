//go:build darwin && !ios

package global_shortcut

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	shortcutChildEnv = "GOURI_GLOBAL_SHORTCUT_CHILD"
	// An unusual combination so the tests do not collide with real user shortcuts.
	testShortcut = "Control+Alt+Shift+Super+F12"
)

func init() {
	// Keep the main goroutine on the process main thread for the AppKit run loop.
	runtime.LockOSThread()
}

// TestMain runs NSApplication on the real macOS main thread so Carbon hotkey
// registration and event dispatch behave as in an app.
func TestMain(m *testing.M) {
	if !guitest.Enabled() {
		// No AppKit run loop without GUI tests; the tests that need it skip.
		os.Exit(m.Run())
	}
	if err := objc.LoadFrameworks(); err != nil {
		fmt.Fprintf(os.Stderr, "LoadFrameworks: %v\n", err)
		os.Exit(1)
	}
	nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	nsApp.Send(objc.Sel("setActivationPolicy:"), uintptr(1)) // accessory: no Dock icon

	go func() {
		if os.Getenv(shortcutChildEnv) == "1" {
			os.Exit(runShortcutConflictChild())
		}
		os.Exit(m.Run())
	}()
	nsApp.Send(objc.Sel("run"))
}

func runShortcutConflictChild() int {
	accel, err := ParseAccelerator(testShortcut)
	if err != nil {
		fmt.Println("CHILD_PARSE_ERR", err)
		return 2
	}
	b := defaultBackend().(*darwinBackend)
	err = b.Register(1, accel, func(ShortcutState) {})
	switch {
	case err == nil:
		_ = b.Unregister(1)
		fmt.Println("CHILD_REGISTER_OK")
	case errors.Is(err, ErrShortcutAlreadyRegistered):
		fmt.Println("CHILD_REGISTER_CONFLICT", err)
	default:
		fmt.Println("CHILD_REGISTER_ERR", err)
	}
	return 0
}

func TestCarbonFrameworkSymbolsLoad(t *testing.T) {
	if err := loadCarbon(); err != nil {
		t.Fatalf("loadCarbon() failed: %v", err)
	}
	if carbonGetAppEventTarget == nil || carbonInstallHandler == nil ||
		carbonRegisterHotKey == nil || carbonUnregisterHotKey == nil ||
		carbonGetEventParameter == nil || carbonGetEventKind == nil {
		t.Fatal("expected all Carbon hotkey symbols to be bound")
	}
}

// Without kEventHotKeyExclusive, RegisterEventHotKey succeeds even while another
// process owns the combination and the shortcut then never fires. global-hotkey
// passes the flag and reports AlreadyRegistered; Gouri must report the conflict too.
func TestDarwinShortcutHeldByAnotherProcessIsReported(t *testing.T) {
	guitest.Require(t)
	accel, err := ParseAccelerator(testShortcut)
	if err != nil {
		t.Fatal(err)
	}
	b := defaultBackend().(*darwinBackend)
	if err := b.Register(1, accel, func(ShortcutState) {}); err != nil {
		t.Fatalf("Register in test process: %v", err)
	}
	defer func() { _ = b.Unregister(1) }()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), shortcutChildEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child process failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "CHILD_REGISTER_CONFLICT") {
		t.Fatalf("second process registering %s did not get an already-registered error:\n%s", testShortcut, out)
	}
}

var (
	carbonTestOnce          sync.Once
	carbonTestErr           error
	carbonCreateEvent       func(alloc uintptr, class, kind uint32, when float64, attrs uint32, out *uintptr) int32
	carbonSetEventParameter func(event uintptr, name, typ uint32, size uintptr, data unsafe.Pointer) int32
	carbonSendEventToTarget func(event uintptr, target uintptr) int32
	carbonReleaseEvent      func(event uintptr)
)

func loadCarbonTestSymbols(t *testing.T) {
	t.Helper()
	carbonTestOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			carbonTestErr = err
			return
		}
		for sym, fn := range map[string]any{
			"CreateEvent":            &carbonCreateEvent,
			"SetEventParameter":      &carbonSetEventParameter,
			"SendEventToEventTarget": &carbonSendEventToTarget,
			"ReleaseEvent":           &carbonReleaseEvent,
		} {
			addr, err := purego.Dlsym(lib, sym)
			if err != nil {
				carbonTestErr = err
				return
			}
			purego.RegisterFunc(fn, addr)
		}
	})
	if carbonTestErr != nil {
		t.Fatalf("load Carbon test symbols: %v", carbonTestErr)
	}
}

// sendHotKeyEvent posts a hotkey event through the Carbon application event target,
// the same dispatch path RegisterEventHotKey uses for real key presses.
func sendHotKeyEvent(t *testing.T, id uint32, kind uint32) {
	t.Helper()
	var status int32
	objc.DispatchMainSync(func() {
		var ev uintptr
		if status = carbonCreateEvent(0, kEventClassKeyboard, kind, 0, 0, &ev); status != 0 {
			return
		}
		defer carbonReleaseEvent(ev)
		hk := carbonHotKeyID{Signature: gouriHotKeySignature, ID: id}
		if status = carbonSetEventParameter(ev, kEventParamDirectObject, typeEventHotKeyID, unsafe.Sizeof(hk), unsafe.Pointer(&hk)); status != 0 {
			return
		}
		status = carbonSendEventToTarget(ev, carbonGetAppEventTarget())
	})
	if status != 0 {
		t.Fatalf("send hotkey event kind %d: OSStatus %d", kind, status)
	}
}

// Each Carbon event used to start its own goroutine, so a Released handler could run
// before the Pressed one; repeated Pressed events were also delivered unfiltered.
func TestDarwinShortcutEventsAreOrderedAndDeduplicated(t *testing.T) {
	guitest.Require(t)
	loadCarbonTestSymbols(t)
	accel, err := ParseAccelerator(testShortcut)
	if err != nil {
		t.Fatal(err)
	}
	const pairs = 200
	got := make(chan ShortcutState, 4*pairs)
	b := defaultBackend().(*darwinBackend)
	if err := b.Register(7, accel, func(s ShortcutState) {
		// A tiny, variable amount of work exposes reordering between handlers.
		for i := 0; i < len(got)%7*100; i++ {
			runtime.Gosched()
		}
		got <- s
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() { _ = b.Unregister(7) }()

	for i := 0; i < pairs; i++ {
		sendHotKeyEvent(t, 7, kEventHotKeyPressed)
		if i == 0 {
			sendHotKeyEvent(t, 7, kEventHotKeyPressed) // duplicate press
		}
		sendHotKeyEvent(t, 7, kEventHotKeyReleased)
	}

	deadline := time.After(5 * time.Second)
	for i := 0; i < 2*pairs; i++ {
		want := StatePressed
		if i%2 == 1 {
			want = StateReleased
		}
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("event %d = %s, want %s (press/release delivered out of order or duplicated)", i, s, want)
			}
		case <-deadline:
			t.Fatalf("timed out after %d of %d events", i, 2*pairs)
		}
	}
	select {
	case s := <-got:
		t.Fatalf("unexpected extra event %s", s)
	case <-time.After(100 * time.Millisecond):
	}
}

// F13-F20, the numpad and the volume keys have Carbon key codes and must register;
// F21 and up have none on macOS and must be refused, not reported as registered.
func TestDarwinExtendedKeysRegisterLikeGlobalHotkey(t *testing.T) {
	guitest.Require(t)
	loadCarbonTestSymbols(t)
	b := defaultBackend().(*darwinBackend)
	const prefix = "Control+Alt+Shift+Super+"
	for i, key := range []string{"F13", "F17", "F20", "Numpad7", "NumpadEnter", "Insert"} {
		accel, err := ParseAccelerator(prefix + key)
		if err != nil {
			t.Fatalf("ParseAccelerator(%s): %v", key, err)
		}
		id := uint32(40 + i)
		if err := b.Register(id, accel, func(ShortcutState) {}); err != nil {
			t.Errorf("Register(%s): %v", key, err)
			continue
		}
		if err := b.Unregister(id); err != nil {
			t.Errorf("Unregister(%s): %v", key, err)
		}
	}
	accel, err := ParseAccelerator(prefix + "F21")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Register(60, accel, func(ShortcutState) {}); err == nil || !strings.Contains(err.Error(), "macOS") {
		_ = b.Unregister(60)
		t.Fatalf("Register(F21) error = %v, want a macOS unsupported-key error", err)
	}
}

// systemDefinedMediaKeyEvent builds the CGEvent macOS posts for a media key
// (NSEventTypeSystemDefined, subtype 8, data1 = NX_KEYTYPE<<16 | state<<8). It is
// only handed to the tap callback directly, never posted to the system.
func systemDefinedMediaKeyEvent(t *testing.T, nx uint32, down bool, modifierFlags uintptr) uintptr {
	t.Helper()
	loadTestCF(t)
	state := int64(0xB)
	if down {
		state = 0xA
	}
	data1 := int64(nx)<<16 | state<<8
	var cg uintptr
	objc.DispatchMainSync(func() {
		ev := pureobjc.ID(objc.Class("NSEvent")).Send(
			objc.Sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
			uintptr(nsEventTypeSystemDefined), objc.NSPoint{}, modifierFlags, float64(0), uintptr(0), pureobjc.ID(0),
			uintptr(nsEventSubtypeAuxControlKB), uintptr(data1), uintptr(0xFFFFFFFFFFFFFFFF),
		)
		if ev != 0 {
			// -[NSEvent CGEvent] returns its own autoreleased CGEventRef, freed when this
			// block's pool drains even while the NSEvent lives; take a reference to the
			// CGEvent itself so callers can use it after the block.
			if cg = uintptr(ev.Send(objc.Sel("CGEvent"))); cg != 0 {
				testCFRetain(cg)
			}
		}
	})
	if cg != 0 {
		t.Cleanup(func() { testCFRelease(cg) })
	}
	if cg == 0 {
		t.Fatal("could not build a system-defined media key event")
	}
	return cg
}

var (
	testCFOnce      sync.Once
	testCFRetain    func(ref uintptr) uintptr
	testCFRelease   func(ref uintptr)
	testCGEventType func(event uintptr) uint32
)

func loadTestCF(t *testing.T) {
	t.Helper()
	testCFOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&testCFRetain, cf, "CFRetain")
		purego.RegisterLibFunc(&testCFRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&testCGEventType, cg, "CGEventGetType")
	})
	if testCFRetain == nil || testCGEventType == nil {
		t.Fatal("could not load CFRetain/CFRelease/CGEventGetType")
	}
}

// The synthetic media-key CGEvent must stay valid after the autorelease pool it
// was created in drains; the tap callback test hands it to eventWithCGEvent: from
// a later block, and a dangling event there traps inside AppKit.
func TestSystemDefinedMediaKeyEventOutlivesItsPool(t *testing.T) {
	guitest.Require(t)
	loadTestCF(t)
	const shift = 1 << 17
	events := make([]uintptr, 0, 32)
	for i := 0; i < cap(events); i++ {
		events = append(events, systemDefinedMediaKeyEvent(t, nxKeyTypePlay, i%2 == 0, shift))
	}
	for i, cg := range events {
		var typ, subtype, nsType uintptr
		var data1 int64
		objc.DispatchMainSync(func() {
			// Churn the allocator so a freed event would be reused before it is read.
			for j := 0; j < 64; j++ {
				objc.NSString(fmt.Sprintf("churn-%d-%d", i, j))
			}
			typ = uintptr(testCGEventType(cg))
			ns := pureobjc.ID(objc.Class("NSEvent")).Send(objc.Sel("eventWithCGEvent:"), cg)
			if ns == 0 {
				return
			}
			nsType = objc.SendUintptr(ns, objc.Sel("type"))
			subtype = objc.SendUintptr(ns, objc.Sel("subtype"))
			data1 = int64(objc.SendUintptr(ns, objc.Sel("data1")))
		})
		if typ != kCGEventSystemDefined || nsType != nsEventTypeSystemDefined || int16(subtype) != nsEventSubtypeAuxControlKB {
			t.Fatalf("event %d after its pool drained: CGEvent type %d, NSEvent type %d subtype %d; want a system-defined media key event", i, typ, nsType, subtype)
		}
		if nx, pressed, _ := decodeMediaKeyEvent(data1); nx != nxKeyTypePlay || pressed != (i%2 == 0) {
			t.Fatalf("event %d decoded as key %d pressed=%v", i, nx, pressed)
		}
	}
}

// Media keys are matched from system-defined events with exact modifiers, matching
// events are swallowed, repeats are dropped, and other events pass through, as in
// global-hotkey's media_key_event_callback.
func TestDarwinMediaKeyEventsAreMatchedAndSwallowed(t *testing.T) {
	guitest.Require(t)
	if err := loadQuartz(); err != nil {
		t.Fatalf("loadQuartz: %v", err)
	}
	accel, err := ParseAccelerator("Shift+MediaPlayPause")
	if err != nil {
		t.Fatal(err)
	}
	b := newDarwinBackend()
	got := make(chan ShortcutState, 8)
	b.media = map[uint32]*darwinMediaEntry{
		1: {mods: accel.Modifiers, nxKeyType: accel.MacMediaKey, entry: &darwinHotKeyEntry{onTrigger: func(s ShortcutState) { got <- s }}},
	}
	const shift = 1 << 17
	handle := func(ev uintptr) (out uintptr) {
		objc.DispatchMainSync(func() { out = b.handleMediaTapEventOnMain(kCGEventSystemDefined, ev) })
		return out
	}

	if ev := systemDefinedMediaKeyEvent(t, nxKeyTypePlay, true, shift); handle(ev) != 0 {
		t.Error("matching play/pause press was not swallowed")
	}
	if ev := systemDefinedMediaKeyEvent(t, nxKeyTypePlay, false, shift); handle(ev) != 0 {
		t.Error("matching play/pause release was not swallowed")
	}
	if ev := systemDefinedMediaKeyEvent(t, nxKeyTypePlay, true, 0); handle(ev) != ev {
		t.Error("play/pause without Shift was swallowed; modifiers must match exactly")
	}
	if ev := systemDefinedMediaKeyEvent(t, nxKeyTypeNext, true, shift); handle(ev) != ev {
		t.Error("an unregistered media key was swallowed")
	}
	for i, want := range []ShortcutState{StatePressed, StateReleased} {
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("event %d = %s, want %s", i, s, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for media key event %d", i)
		}
	}
	select {
	case s := <-got:
		t.Fatalf("unexpected extra media key event %s", s)
	case <-time.After(100 * time.Millisecond):
	}
}

// Registering a media key either installs the event tap or fails with a clear error
// when macOS refuses it (no Accessibility permission); it must never report success
// without a tap.
func TestDarwinMediaKeyRegistrationNeedsATap(t *testing.T) {
	guitest.Require(t)
	accel, err := ParseAccelerator("Control+Alt+Shift+Super+MediaTrackNext")
	if err != nil {
		t.Fatal(err)
	}
	b := newDarwinBackend()
	err = b.Register(1, accel, func(ShortcutState) {})
	var tap uintptr
	objc.DispatchMainSync(func() { tap = b.mediaTap })
	if err != nil {
		if !strings.Contains(err.Error(), "Accessibility") || tap != 0 {
			t.Fatalf("Register(media key) = %v with tap %#x, want the permission error and no tap", err, tap)
		}
		t.Logf("event tap refused on this runner: %v", err)
		return
	}
	if tap == 0 {
		t.Fatal("Register(media key) succeeded without an event tap")
	}
	if err := b.Unregister(1); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	objc.DispatchMainSync(func() { tap = b.mediaTap })
	if tap != 0 {
		t.Fatal("event tap still installed after the last media key was unregistered")
	}
}
