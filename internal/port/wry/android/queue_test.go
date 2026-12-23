package android

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

// A one-byte pipe. A second unconsumed write would block the UI thread.
type oneByte struct {
	*fake
	full, fail bool
}

func (h *oneByte) Wake() error {
	if h.fail || h.full {
		return errors.New("wake failed")
	}
	h.full = true
	return nil
}
func TestWakeDuringDrain(t *testing.T) {
	f, p := newFake(t)
	h := &oneByte{fake: f}
	p.host = h
	var again func(Context)
	n := 0
	again = func(Context) {
		n++
		if n < 500 {
			must(t, p.Dispatch(again))
		}
	}
	must(t, p.Dispatch(again))
	if !h.full {
		t.Fatal("missed first wake")
	}
	h.full = false
	must(t, p.Recv())
	if h.full || n != 500 {
		t.Fatal(n, h.full)
	}
	must(t, p.Dispatch(again))
	if !h.full {
		t.Fatal("missed next wake")
	}
	h.full = false
	must(t, p.Recv())
	if n != 501 {
		t.Fatal(n)
	}
}

func TestFullLifecycle(t *testing.T) {
	for _, action := range []string{"rotate", "destroy", "close"} {
		t.Run(action, func(t *testing.T) {
			f, p := newFake(t)
			defer p.Shutdown(f)
			a := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
			b := f.create(t, p, 102, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
			must(t, p.Dispatch(func(Context) {
				for range 8 {
					must(t, b.Reload())
				}
				switch action {
				case "destroy":
					must(t, p.Destroy(1, a.id, false))
				case "close":
					must(t, a.Close())
				case "rotate":
					must(t, p.Destroy(1, a.id, true))
					must(t, p.AndroidSetup(f, 201))
				}
			}))
			must(t, p.Recv())
			if len(f.globals) != map[string]int{"destroy": 3, "close": 5, "rotate": 6}[action] {
				t.Fatal(f.globals)
			}
			if action == "rotate" {
				must(t, a.Reload())
				must(t, p.Recv())
				if f.trace[len(f.trace)-1] != "reload" {
					t.Fatal(f.trace)
				}
			} else if !errors.Is(a.Reload(), ErrGone) {
				t.Fatal("retired view accepted work")
			}
		})
	}
}
func TestPendingReplacementDestroy(t *testing.T) {
	f, p := newFake(t)
	a := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	_, err := p.New(WindowHandle(func(Env) (Ref, error) { return 601, nil }), &wry.WebViewAttributes{}, &wry.PlatformSpecificWebViewAttributes{})
	must(t, err)
	at := len(f.constructors)
	must(t, p.DestroyMatched(1, a.ID(), false, func(g Ref) bool { return f.globals[g] == 101 }))
	must(t, p.Recv())
	if len(f.constructors) != at || len(f.globals) != 0 {
		t.Fatal(f.constructors, f.globals)
	}
}
func TestWakeRollback(t *testing.T) {
	f, p := newFake(t)
	a := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	old := p.proxies[1]
	p.host = &oneByte{fake: f, fail: true}
	if p.AndroidSetup(f, 201) == nil || p.Destroy(1, a.id, false) == nil || a.Close() == nil || p.proxies[1] != old || old.instance == nil || old.retiring || len(f.globals) != 3 || len(p.queue) != 0 {
		t.Fatal("partial exchange")
	}
	p.host = f
	f.empty(t, p, 1)
}
func TestTokenReuse(t *testing.T) {
	f, p := newFake(t)
	id := "reused"
	a := wry.WebViewAttributes{ID: &id}
	f.create(t, p, 101, a, wry.PlatformSpecificWebViewAttributes{})
	key := p.proxies[1].instance.key
	if _, ok := p.Bindings(key); !ok {
		t.Fatal("missing binding")
	}
	must(t, p.Destroy(1, key, true))
	if _, ok := p.Bindings(key); ok {
		t.Fatal("old binding during rotation")
	}
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	rotated := p.proxies[1].instance.key
	f.empty(t, p, 1)
	f.create(t, p, 301, a, wry.PlatformSpecificWebViewAttributes{})
	for _, stale := range []string{key, rotated, id} {
		if _, ok := p.Bindings(stale); ok {
			t.Fatal(stale)
		}
	}
	f.empty(t, p, 1)
}

// Model the admitted FIFO independently. Final teardown cancels commands
// still queued for that lifetime. Rotation only parks them until setup.
func TestQueueModel(t *testing.T) {
	for seed := uint64(1); seed <= 32; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			f, p := newFake(t)
			defer p.Shutdown(f)
			h := &oneByte{fake: f}
			p.host = h
			random := rand.New(rand.NewPCG(seed, 1))
			var v *InnerWebView
			var pending, got, want []int
			var activity Ref
			rotating := false
			admitted, canceled := 0, 0
			drain := func() {
				if !h.full {
					return
				}
				h.full = false
				must(t, p.Recv())
				if !rotating {
					want = append(want, pending...)
					pending = nil
				}
				if !slices.Equal(want, got) {
					t.Fatalf("delivery %v want %v", got, want)
				}
			}
			setup := func() {
				activity += 100
				must(t, p.AndroidSetup(f, activity+1))
				rotating = false
				if v == nil {
					obj, err := p.New(WindowHandle(func(Env) (Ref, error) { return activity + 501, nil }), &wry.WebViewAttributes{}, &wry.PlatformSpecificWebViewAttributes{})
					must(t, err)
					v = obj.(*InnerWebView)
				}
			}
			for i := range 500 {
				if v == nil {
					setup()
					continue
				}
				switch random.IntN(8) {
				case 0:
					setup()
				case 1:
					if !rotating {
						must(t, p.Destroy(1, "", true))
						rotating = true
					}
				case 2:
					must(t, p.Destroy(1, "", false))
					canceled += len(pending)
					pending = nil
					v = nil
					rotating = false
				case 3, 4:
					drain()
				default:
					err := v.Handle().(JniHandle).Exec(func(c Context) {
						if c.Activity != activity+1 || c.WebView == 0 || c.WebView != f.globals[p.proxies[1].webview] {
							t.Fatal("wrong receiver", c)
						}
						got = append(got, i)
					})
					if err == nil {
						pending = append(pending, i)
						admitted++
					} else if !errors.Is(err, ErrQueueFull) {
						t.Fatal(err)
					}
				}
			}
			if rotating {
				setup()
			}
			drain()
			if admitted != len(got)+canceled {
				t.Fatal(admitted, len(got), canceled)
			}
			if v != nil {
				must(t, p.Destroy(1, "", false))
			}
			drain()
			if len(f.globals) != 0 || len(p.queue) != 0 {
				t.Fatal(f.globals, len(p.queue))
			}
		})
	}
}

// The reference is a plain FIFO of Rust sends. The configuration gap
// holds only A's commands, releasing them when its setup reaches the head.
// No proxy, queue, wake or readiness state from MainPipe enters the oracle.
func TestRustFIFO(t *testing.T) {
	for seed := uint64(1); seed <= 64; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			f, p := newFake(t)
			defer p.Shutdown(f)
			a := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
			b := f.create(t, p, 102, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
			var got, want, held []int
			a.platform.OnWebViewCreated = func(any) error { got = append(got, 0); return nil }
			rng := rand.New(rand.NewPCG(seed, 7))
			rotate := rng.IntN(4)
			rebuild := rotate + 1 + rng.IntN(7-rotate)
			for i := 0; i < 8; i++ {
				if i == rotate {
					must(t, p.Destroy(1, "", true))
				}
				if i == rebuild {
					must(t, p.AndroidSetup(f, 201))
					want = append(want, 0)
					want = append(want, held...)
				}
				v := b
				if rng.IntN(2) == 0 {
					v = a
				}
				if v == a && i < rebuild {
					held = append(held, i+1)
				} else {
					want = append(want, i+1)
				}
				must(t, v.Handle().(JniHandle).Exec(func(Context) { got = append(got, i+1) }))
				if i >= rotate && rng.IntN(4) == 0 {
					must(t, p.Recv())
				}
			}
			must(t, p.Recv())
			if !slices.Equal(got, want) {
				t.Fatal(got, want)
			}
		})
	}
}

func TestCloseIsTerminal(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	n := len(f.constructors)
	for range 10000 {
		must(t, v.Close())
		must(t, p.Destroy(1, v.id, true))
	}
	if len(p.queue) != 2 {
		t.Fatal("duplicate lifecycle messages", len(p.queue))
	}
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	if len(f.constructors) != n || len(f.globals) != 2 || !errors.Is(v.Reload(), ErrGone) {
		t.Fatal(f.constructors, f.globals)
	}
	f.empty(t, p, 1)
}

func TestParkedCapacityAndAdmissionDeadline(t *testing.T) {
	f, p := newFake(t)
	defer p.Shutdown(f)
	a := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	b := f.create(t, p, 102, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	for range 4 {
		must(t, a.Reload())
	}
	must(t, p.Destroy(1, a.id, true))
	for range 4 {
		must(t, a.Reload())
	}
	must(t, p.Recv())
	f.ui = false
	full := make(chan error, 1)
	go func() { full <- a.Reload() }()
	select {
	case err := <-full:
		if !errors.Is(err, ErrQueueFull) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked on parked capacity")
	}
	f.ui = true
	for range 8 {
		must(t, b.Reload())
	}
	p.timeout = 5 * time.Millisecond
	f.ui = false
	go func() { _, err := b.URL(); full <- err }()
	select {
	case err := <-full:
		if !errors.As(err, new(wry.ReceiverTimeoutError)) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("admission exceeded deadline")
	}
	f.ui = true
	f.trace = nil
	must(t, p.Recv())
	if len(f.trace) != 8 {
		t.Fatal("healthy view blocked", f.trace)
	}
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	if !slices.Equal(f.trace[len(f.trace)-8:], []string{"reload", "reload", "reload", "reload", "reload", "reload", "reload", "reload"}) {
		t.Fatal(f.trace)
	}
}
