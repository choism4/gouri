//go:build !ios

package globalhotkey

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/guitest"
	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/sys/objc"
)

func init() { runtime.LockOSThread() }

// TestMain gives the main thread to AppKit, but not on the computer of a developer: hotkeys belong to the whole session.
func TestMain(m *testing.M) {
	if !guitest.Enabled() {
		os.Exit(m.Run())
	}
	if err := objc.LoadFrameworks(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
	app.Send(objc.Sel("setActivationPolicy:"), uintptr(1)) // accessory
	go func() { os.Exit(m.Run()) }()
	app.Send(objc.Sel("run"))
}

var events = sync.OnceValues(func() (e struct {
	create  func(alloc uintptr, class, kind uint32, when float64, attributes uint32, out *uintptr) int32
	set     func(event uintptr, name, typ uint32, size uintptr, data unsafe.Pointer) int32
	send    func(event, target uintptr) int32
	release func(event uintptr)
}, err error) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		return e, err
	}
	purego.RegisterLibFunc(&e.create, lib, "CreateEvent")
	purego.RegisterLibFunc(&e.set, lib, "SetEventParameter")
	purego.RegisterLibFunc(&e.send, lib, "SendEventToEventTarget")
	purego.RegisterLibFunc(&e.release, lib, "ReleaseEvent")
	return e, nil
})

// sendHotKey sends the event of a hotkey to the application, on the way of a real one.
func sendHotKey(t *testing.T, sign, id, kind uint32) {
	t.Helper()
	e, err := events()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := carbon()
	var event uintptr
	if status := e.create(0, classKeyboard, kind, 0, 0, &event); status != 0 {
		t.Fatal(status)
	}
	defer e.release(event)
	hotkey := hotKeyID{signature: sign, id: id}
	if status := e.set(event, directObject, typeHotKeyID, unsafe.Sizeof(hotkey), unsafe.Pointer(&hotkey)); status != 0 {
		t.Fatal(status)
	}
	if status := e.send(event, c.target()); status != 0 && sign == signature {
		t.Fatal(status)
	}
}

func TestManager(t *testing.T) {
	guitest.Require(t)
	const all = kt.ModifiersControl | kt.ModifiersAlt | kt.ModifiersShift | kt.ModifiersSuper
	objc.DispatchMainSync(func() {
		var got []Event
		m, err := NewManager(func(e Event) { got = append(got, e) })
		if err != nil {
			t.Error(err)
			return
		}
		defer m.Close()
		h := NewHotKey(all, kt.CodeF12)
		if err := m.Register(h); err != nil {
			t.Error(err)
			return
		}
		if err := m.Register(h); err == nil || err.Error() != "Unable to register hotkey: RegisterEventHotKey failed for F12" {
			t.Errorf("a second time: %v", err)
		}
		if err := m.Register(NewHotKey(all, kt.CodeF21)); err == nil || err.Error() != "Unable to register hotkey: Unknown scancode for F21" {
			t.Errorf("a key that macOS does not have: %v", err)
		}
		sendHotKey(t, signature, h.ID, hotKeyPressed)
		sendHotKey(t, signature+1, h.ID, hotKeyPressed) // of somebody else in the program
		sendHotKey(t, signature, h.ID, hotKeyReleased)
		if want := []Event{{h.ID, true}, {h.ID, false}}; !reflect.DeepEqual(got, want) {
			t.Errorf("%v, want %v", got, want)
		}
		if err := m.UnregisterAll([]HotKey{h, h}); err != nil {
			t.Error(err)
		}
		if err := m.Register(h); err != nil {
			t.Errorf("after it was given back: %v", err)
		}
	})
}

// The event of a media key goes to the callback only, not to the system.
func TestOnMedia(t *testing.T) {
	guitest.Require(t)
	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			var got []Event
			m, err := NewManager(func(e Event) { got = append(got, e) })
			if err != nil {
				t.Error(err)
				return
			}
			defer m.Close()
			play := NewHotKey(kt.ModifiersShift, kt.CodeMediaPlayPause)
			m.media = []HotKey{play}
			const shift = 1 << 17
			send := func(key, state int, flags uintptr) (swallowed bool) {
				e := pureobjc.ID(objc.Class("NSEvent")).Send(objc.Sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
					uintptr(systemDefined), objc.NSPoint{}, flags, float64(0), uintptr(0), pureobjc.ID(0), uintptr(8), uintptr(key<<16|state<<8), ^uintptr(0)) //nolint:gosec // is positive
				event := uintptr(e.Send(objc.Sel("CGEvent")))
				if event == 0 {
					t.Error("no event")
				}
				return onMedia(0, systemDefined, event, m.number) == 0
			}
			if !send(16, 0xa, shift) || !send(16, 0xb, shift) {
				t.Error("somebody else gets the key")
			}
			if send(16, 0xa, 0) || send(17, 0xa, shift) {
				t.Error("nobody else gets another key")
			}
			if want := []Event{{play.ID, true}, {play.ID, false}}; !reflect.DeepEqual(got, want) {
				t.Errorf("%v, want %v", got, want)
			}
			if err := m.Register(play); err == nil || err.Error() != "HotKey already registered: "+play.debug() {
				t.Errorf("a second time: %v", err)
			}
		})
	})
}

func TestMediaKey(t *testing.T) {
	for _, c := range []struct {
		data    int
		flags   uintptr
		want    HotKey
		pressed bool
	}{
		{16<<16 | 0xa00, 0, NewHotKey(0, kt.CodeMediaPlayPause), true},
		{17<<16 | 0xb00, 1 << 18, NewHotKey(kt.ModifiersControl, kt.CodeMediaTrackNext), false},
		{18<<16 | 0xa01, 1 << 19, NewHotKey(kt.ModifiersAlt, kt.CodeMediaTrackPrevious), true}, // held down
		{19<<16 | 0xa00, 1 << 20, NewHotKey(kt.ModifiersSuper, kt.CodeMediaFastForward), true},
		{20<<16 | 0xa00, 1<<17 | 1<<16, NewHotKey(kt.ModifiersShift, kt.CodeMediaRewind), true},
		{0<<16 | 0xa00, 0, HotKey{}, false}, // louder
	} {
		if h, pressed := mediaKey(c.data, c.flags); h != c.want || pressed != c.pressed {
			t.Errorf("%#x: %v %v, want %v %v", c.data, h, pressed, c.want, c.pressed)
		}
	}
}

func TestFunctionsExist(t *testing.T) {
	if c, err := carbon(); err != nil || c.commonModes == 0 {
		t.Error(err, c.commonModes)
	}
}
