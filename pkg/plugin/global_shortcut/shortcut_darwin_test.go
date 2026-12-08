//go:build darwin

package global_shortcut

import (
	"errors"
	"fmt"
	"github.com/choism4/gouri/internal/guitest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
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
