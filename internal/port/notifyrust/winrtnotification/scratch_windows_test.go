package winrtnotification

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

func references(o object) uintptr {
	vtable := *(*unsafe.Pointer)(o.p)
	slot := func(n uintptr) uintptr { return *(*uintptr)(unsafe.Add(vtable, n*unsafe.Sizeof(uintptr(0)))) }
	_, _, _ = win32.ComSyscall(slot(1), uintptr(o.p))
	n, _, _ := win32.ComSyscall(slot(2), uintptr(o.p))
	return uintptr(uint32(n))
}

func TestScratchHandlers(t *testing.T) {
	guitest.Require(t)
	var dropped, hidden, other atomic.Int32
	reset := func() { dropped.Store(0); hidden.Store(0); other.Store(0) }
	say := func(when string) {
		fmt.Printf("GO %s: %d handlers dropped, %d hidden, %d other, %d live\n", when, dropped.Load(), hidden.Load(), other.Load(), liveHandlers())
	}
	attach := func(toast object) (a, d object) {
		a = (&handler{iid: iidActivatedHandler, activated: func(*string) { other.Add(1) }, dropped: func() { dropped.Add(1) }}).newObject()
		d = (&handler{iid: iidDismissedHandler, dismissed: func(r *ToastDismissalReason) {
			if r != nil && *r == ToastDismissalReasonApplicationHidden {
				hidden.Add(1)
			} else {
				other.Add(1)
			}
		}, dropped: func() { dropped.Add(1) }}).newObject()
		for _, x := range []struct {
			slot uintptr
			o    object
		}{{slotActivated, a}, {slotDismissed, d}} {
			if err := toast.call("add", x.slot, uintptr(x.o.p), uintptr(unsafe.Pointer(new(int64)))); err != nil {
				t.Fatal(err)
			}
		}
		return a, d
	}
	for i := range 10 {
		toast, err := New(PowershellAppID).Title("go").Sound(nil).Duration(DurationShort).createTemplate()
		if err != nil {
			t.Fatal(err)
		}
		before := references(toast)
		a, d := attach(toast)
		if i == 0 {
			fmt.Printf("GO a toast has %d references, with handlers %d; the handlers have %d and %d\n", before, references(toast), references(a), references(d))
		}
		a.release()
		d.release()
		toast.release()
	}
	say("10 toasts that were never shown")
	reset()
	for i := range 6 {
		toast := New(PowershellAppID).Title("go").Sound(nil).Duration(DurationShort).
			OnActivated(func(*string) { other.Add(1) }, func() { dropped.Add(1) }).
			OnDismissed(func(r *ToastDismissalReason) {
				if r != nil && *r == ToastDismissalReasonApplicationHidden {
					hidden.Add(1)
				} else {
					other.Add(1)
				}
			}, func() { dropped.Add(1) })
		shown, notifier, err := toast.show()
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 1 {
			time.Sleep(500 * time.Millisecond)
		}
		if err := notifier.call("Hide", slotHide, uintptr(shown.p)); err != nil {
			t.Error(err)
		}
		fmt.Printf("GO shown and hidden: %d references\n", references(shown))
		shown.release()
		notifier.release()
	}
	say("6 toasts just after Hide")
	time.Sleep(20 * time.Second)
	say("6 toasts 20 s after Hide")
}
