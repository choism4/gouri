package ios

import (
	p "github.com/choism4/gouri/internal/port/tao/platform"
	"reflect"
	"testing"
	"unsafe"
)

func panics(t *testing.T, run func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	run()
}

type host struct {
	main   bool
	shared ID
	calls  []string
}

func (h *host) IsMainThread() bool    { return h.main }
func (h *host) Prepare()              { h.calls = append(h.calls, "prepare") }
func (h *host) SharedApplication() ID { h.calls = append(h.calls, "shared"); return h.shared }
func (h *host) WillLaunch()           { h.calls = append(h.calls, "launch") }

func TestStart(t *testing.T) {
	var b Bootstrap
	h := &host{}
	s := NSStringRust{Alloc: func() ID { return 13 }, InitWithUTF8String: func(r ID, n string) ID {
		if r != 13 || n != "AppDelegate" {
			t.Fatal(r, n)
		}
		return 14
	}}
	f := Frameworks{UIApplicationMain: func(argc int32, argv, principal, delegate uintptr) int32 {
		if argc != 0 || argv != 0 || principal != 0 || delegate != 14 {
			t.Fatal("invalid UIKit arguments")
		}
		h.calls = append(h.calls, "UIKit")
		return 0
	}}
	run := func() { b.Run(h, s, f) }
	panics(t, run) // Off-thread must not consume the singleton.
	if len(h.calls) != 0 || b.started.Load() {
		t.Fatalf("off-thread entry reached bootstrap: calls=%v started=%v", h.calls, b.started.Load())
	}
	h.main = true
	panics(t, run) // UIKit must never return.
	panics(t, run) // Even a returned loop cannot be started again.
	if !reflect.DeepEqual(h.calls, []string{"prepare", "shared", "launch", "UIKit"}) {
		t.Fatal(h.calls)
	}
	other := &host{main: true, shared: 1}
	panics(t, func() { new(Bootstrap).Run(other, s, f) })
	if !reflect.DeepEqual(other.calls, []string{"prepare", "shared"}) {
		t.Fatal(other.calls)
	}
	panics(t, func() { s.InitStr(13, "AppDelegate\x00") })
}

func TestMasks(t *testing.T) {
	for i := p.Unspecified; i <= p.CarPlay; i++ {
		if FromIdiom(i).Idiom() != i || int(FromIdiom(i)) != int(i)-1 {
			t.Fatal(i)
		}
		want := [3]UIInterfaceOrientationMask{30, 24, 6}
		if i == p.Phone {
			want = [3]UIInterfaceOrientationMask{26, 24, 2}
		}
		for n, m := range want {
			if got := FromValidOrientationsIdiom(p.ValidOrientations(n), i); got != m {
				t.Fatal(i, n, got)
			}
		}
	}
	if LandscapeLeft != 16 || LandscapeRight != 8 || RunLoopEntry != 0 {
		t.Fatal("tao constants")
	}
	for e := p.EdgeNone; e <= p.EdgeAll; e++ {
		if FromScreenEdge(e).ScreenEdge() != e {
			t.Fatal(e)
		}
	}
	panics(t, func() { UIUserInterfaceIdiom(4).Idiom() })
	panics(t, func() { FromScreenEdge(16) })
	panics(t, func() { UIRectEdge(16).ScreenEdge() })
	panics(t, func() { UIRectEdge(256).ScreenEdge() })
}

func TestABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit Apple ABI")
	}
	r := NewCGRect(CGPoint{1, 2}, NewCGSize(3, 4))
	if unsafe.Sizeof(r) != 32 || unsafe.Offsetof(r.Size) != 16 || r.Size.Height != 4 ||
		unsafe.Sizeof(UIEdgeInsets{}) != 32 || unsafe.Sizeof(NSOperatingSystemVersion{}) != 24 ||
		unsafe.Sizeof(CFRunLoopSourceContext{}) != 80 || unsafe.Offsetof(CFRunLoopSourceContext{}.Perform) != 72 {
		t.Fatal("layout")
	}
	if DummyDeviceID().UIScreen != 0 {
		t.Fatal("dummy screen")
	}
}
