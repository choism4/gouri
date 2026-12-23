package android

import (
	"sync"
	"testing"
	"time"
)

type blk struct {
	*fake
	in, out chan struct{}
	block   bool
}

func (b *blk) Setup(id ActivityID, r Ref) {
	if b.block && id == 2 {
		close(b.in)
		<-b.out
	}
}

// upstream: ACTIVITY_CREATED_SENDERS fires only after setup
func TestCreateWaitsForSetup(t *testing.T) {
	b := &blk{fake: &fake{live: map[Ref]bool{}}, in: make(chan struct{}), out: make(chan struct{}), block: true}
	g := New("org.example", b)
	if err := g.OnCreate(b, 1, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	b.launch = func() { go g.OnCreate(b, 2, "Next", 4, 5, 6, 0); <-b.in }
	done := make(chan error, 1)
	go func() { _, err := g.CreateActivity(b, 1, "Next"); done <- err }()
	select {
	case <-done:
		close(b.out)
		t.Fatal("CreateActivity returned before Setup finished")
	case <-time.After(300 * time.Millisecond):
	}
	close(b.out)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// upstream: values().next() keeps returning the primary while it is recreated
func TestMainStaysPrimaryDuringConfigChange(t *testing.T) {
	f := &fake{live: map[Ref]bool{}}
	g := New("org.example", f)
	g.OnCreate(f, 1, "main", 1, 2, 3, 0)
	g.OnCreate(f, 2, "second", 4, 5, 6, 0)
	g.OnDestroy(f, 1, true)
	id, c, ok := g.MainAndroidContext()
	r, err := g.MainWindowManager(f)
	if id != 1 || !ok || r != 3 || err != nil {
		t.Errorf("main context during recreation = %d %q ok=%v wm=%d err=%v; upstream 1 main wm=3", id, c.Name, ok, r, err)
	}
	if _, err := g.ActivityWindowManager(f, 1); err != nil {
		t.Errorf("window manager of the live window: %v", err)
	}
}

// upstream: window_created=false on every insert and never set true
func TestWindowCreatedReset(t *testing.T) {
	f := &rc{live: map[Ref]bool{}}
	g := New("org.example", nopHooks{})
	g.OnCreate(f, 1, "main", 1, 2, 3, 0)

	g.OnDestroy(f, 1, true)
	g.OnCreate(f, 1, "main", 1, 2, 3, 0)
	if id, ctx, ok := g.NextAvailableActivity(); !ok || id != 1 || ctx.WindowCreated {
		t.Error("no available activity after recreation; upstream returns 1")
	}
}

type rc struct {
	mu   sync.Mutex
	next Ref
	live map[Ref]bool
	bad  int
}

func (f *rc) Global(Ref) (Ref, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.live[f.next] = true
	return f.next, nil
}
func (f *rc) Local(r Ref) (Ref, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.live[r] {
		f.bad++
	}
	return r, nil
}
func (f *rc) DeleteGlobal(r Ref) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.live[r] {
		f.bad++
	}
	delete(f.live, r)
}
func (f *rc) AppClass(Ref, string) (Ref, error)          { return 1, nil }
func (f *rc) StartActivity(Ref, Ref) (ActivityID, error) { return 1, nil }

func TestStress(t *testing.T) {
	f := &rc{live: map[Ref]bool{}}
	g := New("p", nopHooks{})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					g.MainWindowManager(f)
					g.localActivity(f, 1)
					g.NextAvailableActivity()

				}
			}
		}()
	}
	for i := 0; i < 20000; i++ {
		g.OnCreate(f, 1, "m", 1, 2, 3, 0)
		g.OnResume(1)
		g.OnDestroy(f, 1, i%3 != 0)
	}
	g.OnDestroy(f, 1, false)
	close(stop)
	wg.Wait()
	if f.bad != 0 || len(f.live) != 1 {
		t.Fatal(f.bad, len(f.live))
	}
}

type nopHooks struct{}

func (nopHooks) First()                       {}
func (nopHooks) Setup(ActivityID, Ref)        {}
func (nopHooks) Lifecycle(ActivityID, string) {}
func (nopHooks) Intent(Ref)                   {}

type destroyHooks struct {
	*fake
	observe func()
}

func (h destroyHooks) Lifecycle(_ ActivityID, kind string) {
	if kind == "destroy" {
		h.observe()
	}
}

func TestDestroyBeforeRemoval(t *testing.T) {
	f := &fake{live: map[Ref]bool{}}
	var g *Glue
	called := false
	g = New("p", destroyHooks{f, func() {
		called = true
		if r, err := g.ActivityWindowManager(f, 1); r != 3 || err != nil {
			t.Fatal(r, err)
		}
	}})
	if err := g.OnCreate(f, 1, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	g.OnDestroy(f, 1, false)
	if !called || len(f.live) != 1 {
		t.Fatal(called, f.live)
	}
}
