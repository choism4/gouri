package android

import (
	"errors"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/url"
)

type switcher struct {
	*recorder
	before, after func()
}

func (s *switcher) WithEnv(fn func(WindowEnv) error) error {
	if s.before != nil {
		s.before()
	}
	err := s.recorder.WithEnv(fn)
	if s.after != nil {
		s.after()
	}
	return err
}

func TestActivityIdentityAcrossLaunch(t *testing.T) {
	for _, stage := range []string{"parent", "child", "fast child"} {
		for _, rotation := range []bool{false, true} {
			name := stage + " replacement"
			if rotation {
				name = stage + " rotation"
			}
			t.Run(name, func(t *testing.T) {
				b, n := newFakeBackend()
				g := b.Glue
				create := func(id ActivityID, name string, r Ref) {
					if err := g.OnCreate(n, id, name, r, r+1, r+2, 0); err != nil {
						t.Fatal(err)
					}
				}
				create(1, "Parent", 1)
				swap := func(id ActivityID) { g.OnDestroy(n, id, rotation); create(id, "Other", 7) }
				host := &switcher{recorder: n}
				b.Native = host
				if stage == "parent" {
					host.before = func() { swap(1) }
				}
				if stage == "child" {
					host.after = func() { swap(2) }
				}
				launched := false
				n.launch = func() {
					launched = true
					create(2, "Next", 4)
					if stage == "fast child" {
						swap(2)
					}
				}
				w, err := b.NewWindow(nil, tao.WindowAttributes{}, PlatformSpecificWindowBuilderAttributes{}.WithActivityName("Next").WithCreatedByActivityName("Parent"))
				if rotation {
					if err != nil || w.Id() != WindowId(2) {
						t.Fatal(w, err)
					}
				} else if err == nil || w != nil || stage == "parent" && launched {
					t.Fatalf("accepted recycled activity, launched=%v window=%v err=%v", launched, w, err)
				}
			})
		}
	}
}
func TestCloseBeforeReadOrWait(t *testing.T) {
	b, n := newFakeBackend()
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	l.first = callback
	_, err = l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, f *tao.ControlFlow) {
		l.Close()
		*f = tao.ControlFlowWait{}
	})
	if err == nil {
		t.Error("closed run succeeded")
	}
	n.check(t, "attach", "close")
	_, err = l.RunReturn(func(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) { t.Fatal("ran after close") })
	if err == nil {
		t.Fatal("closed run succeeded")
	}
}
func TestCloseBeforePoll(t *testing.T) {
	b, n := newFakeBackend()
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = l.RunReturn(func(_ tao.Event, _ *tao.EventLoopWindowTarget, f *tao.ControlFlow) {
		l.Close()
		*f = tao.ControlFlowWait{}
	})
	n.check(t, "attach", "close")
}
func TestRecursiveRunRejected(t *testing.T) {
	b, n := newFakeBackend()
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	n.polls = []int{-1, -1}
	_, err = l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, f *tao.ControlFlow) {
		*f = tao.ControlFlowExit
		if _, ok := e.(tao.EventNewEvents); ok {
			_, nested := l.RunReturn(func(_ tao.Event, _ *tao.EventLoopWindowTarget, f *tao.ControlFlow) {
				t.Error("nested handler ran")
				*f = tao.ControlFlowExit
			})
			if nested == nil {
				t.Error("recursive run succeeded")
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	n.check(t, "attach", "poll 0s")
}
func TestCanonicalIntentURLs(t *testing.T) {
	b, n := newFakeBackend()
	for _, pair := range [][2]string{
		{"https://EXAMPLE.org:443", "https://example.org/"},
		{"http://example.org:80", "http://example.org/"},
		{"https://example.org/a/../b", "https://example.org/b"},
		{"https://example.org:444/./", "https://example.org:444/"},
	} {
		for i := 0; i < 2; i++ {
			err := b.Events.HandleIntent(n, intentFake{recorder: n, action: "android.intent.action.VIEW", clips: []string{pair[1]}, data: pair[0]})
			if err != nil {
				t.Fatal(err)
			}
		}
		urls := b.Events.TakeIntentURLs()
		if len(urls) != 2 || urls[0].String() != pair[1] || urls[1].String() != pair[1] {
			t.Errorf("got %v for %v", urls, pair)
		}
	}
}
func TestLateProducersAndFinalRelease(t *testing.T) {
	b, n := newFakeBackend()
	b.Glue = New("test", pipeHooks{n, b})
	if err := b.Glue.OnCreate(n, 1, "Parent", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	b.Glue.OnPause(1)
	b.Glue.OnDestroy(n, 1, false)
	if err = b.Events.HandleIntent(n, intentFake{recorder: n, action: "android.intent.action.VIEW", data: "https://example.org/"}); err != nil {
		t.Fatal(err)
	}
	if len(n.live) != 1 || len(n.records) != 0 || len(b.Events.TakeIntentURLs()) != 0 {
		t.Fatal(n.live, n.records)
	}
}

type localFrame struct {
	*recorder
	local    Ref
	borrowed Ref
	invalid  bool
	fail     bool
}

func (f *localFrame) Local(global Ref) (Ref, error) {
	if f.fail {
		return 0, errors.New("NewLocalRef failed")
	}
	if !f.live[global] {
		return 0, errors.New("dead global")
	}
	f.borrowed = global
	f.local = 901 // deliberately reused by the next frame
	return f.local, nil
}
func (f *localFrame) WithEnv(fn func(WindowEnv) error) error {
	defer func() { f.local = 0; f.borrowed = 0 }()
	return fn(f)
}
func (f *localFrame) CurrentWindowMetrics(m Ref) (Ref, error) {
	if m != 901 || m != f.local || m == f.borrowed {
		f.invalid = true
	}
	return m, nil
}
func (f *localFrame) Bounds(m Ref) (Ref, error) {
	f.duringBounds()
	if f.live[f.borrowed] || m != f.local || f.local == 0 {
		f.invalid = true
	}
	return 11, nil
}
func TestExpiringLocalAndAllocationFailure(t *testing.T) {
	b, n := newFakeBackend()
	f := &localFrame{recorder: n}
	b.Native = f
	m := MonitorHandle{b}
	for i := 0; i < 2; i++ {
		if err := b.Glue.OnCreate(f, 1, "Main", Ref(i+5), 2, 3, 0); err != nil {
			t.Fatal(err)
		}
		f.duringBounds = func() { b.Glue.OnDestroy(f, 1, false) }
		f.fail = true
		if m.Size().Width != 0 || slices.Contains(f.order, "sdk") {
			t.Fatal("used failed local")
		}
		f.fail = false
		if m.Size().Width != 420 || f.invalid || f.local != 0 || len(f.live) != 1 {
			t.Fatal(f)
		}
		f.order = nil
	}
}

func TestMatchActivityDistinguishesAllocationFailure(t *testing.T) {
	b, n := newFakeBackend()
	f := &localFrame{recorder: n, fail: true}
	same := func(r Ref) bool { return r == 2 }
	if ok, err := b.Glue.MatchActivity(f, 1, same); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := b.Glue.OnCreate(f, 1, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	if ok, err := b.Glue.MatchActivity(f, 1, same); !ok || err == nil {
		t.Fatal(ok, err)
	}
	b.Glue.OnDestroy(f, 1, false)
	if len(f.live) != 1 {
		t.Fatal(f.live)
	}
}

func TestLaunchRejectsUnrelatedCompletion(t *testing.T) {
	for _, previous := range []string{"Previous", "Next", ""} {
		b, n := newFakeBackend()
		g := b.Glue
		if err := g.OnCreate(n, 1, "Parent", 1, 2, 3, 0); err != nil {
			t.Fatal(err)
		}
		if previous != "" {
			if err := g.OnCreate(n, 2, previous, 4, 5, 6, 0); err != nil {
				t.Fatal(err)
			}
		}
		n.launch = func() {
			if previous != "" {
				g.OnDestroy(n, 2, true)
			} else {
				previous = "Wrong"
			}
			if err := g.OnCreate(n, 2, previous, 7, 8, 9, 0); err != nil {
				t.Fatal(err)
			}
		}
		w, err := b.NewWindow(nil, tao.WindowAttributes{}, PlatformSpecificWindowBuilderAttributes{}.WithActivityName("Next"))
		if err == nil || w != nil {
			t.Errorf("accepted unrelated completion for %q", previous)
		}
	}
}

func TestOpenedPreservesCanonicalSerialization(t *testing.T) {
	b, n := newFakeBackend()
	want := []string{"https://example.org/100%", "https://example.org/item?x=1#50%", "myapp://auth/x?code=1#", "myapp://callback", "myapp://callback#"}
	i := intentFake{recorder: n, action: "android.intent.action.VIEW", data: want[0], clips: want[1:], kind: "text/plain", text: want[0]}
	if err := b.Events.HandleIntent(n, i); err != nil {
		t.Fatal(err)
	}
	n.polls = []int{PipeIdent, -3}
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var got []string
	_, err = l.RunReturn(func(event tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if ev, ok := event.(tao.EventOpened); ok {
			clone, ok := ev.CloneStatic()
			if !ok || !ev.Equal(clone) {
				t.Fatal("clone lost event")
			}
			for _, u := range ev.URLs {
				got = append(got, u.String())
				if u.String() == "myapp://auth/x?code=1#" {
					query, hasQuery := u.Query()
					fragment, hasFragment := u.Fragment()
					if u.HostStr() != "auth" || u.Path() != "/x" || !hasQuery || query != "code=1" || !hasFragment || fragment != "" {
						t.Fatal("intent lost URL components")
					}
				}
			}
			for j, u := range ev.URLs {
				for k, v := range ev.URLs {
					if j != k && (tao.EventOpened{URLs: []*url.URL{u}}).Equal(tao.EventOpened{URLs: []*url.URL{v}}) {
						t.Fatal("different serializations compare equal")
					}
				}
			}
		}
		if len(n.records) == 0 {
			*flow = tao.ControlFlowExit
		}
	})
	slices.Sort(got)
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}

func TestDestroyLookupErrorsReleaseOnlyMatched(t *testing.T) {
	for _, step := range []string{"id", "changing", "stale", "rotation"} {
		b, n := newFakeBackend()
		g := b.Glue
		if err := g.OnCreate(n, 1, "Parent", 1, 2, 3, 0); err != nil {
			t.Fatal(err)
		}
		if err := g.OnCreate(n, 2, "Child", 4, 5, 6, 0); err != nil {
			t.Fatal(err)
		}
		fault := errors.New(step)
		var idErr error
		id := ActivityID(2)
		if step != "changing" {
			idErr = fault
			id = 0
		}
		matched, err := g.DestroyCallback(n, id, idErr, func(ref Ref) bool { return ref == 5 && step != "stale" }, func() (bool, error) {
			if step == "changing" {
				return false, fault
			}
			return step == "rotation", nil
		})
		if matched != (step != "stale") || !errors.Is(err, fault) {
			t.Fatal(step, matched, err)
		}
		want := 3
		if step == "stale" || step == "rotation" {
			want = 5
		}
		if len(n.live) != want || !n.live[2] || !n.live[3] {
			t.Fatal(step, n.live)
		}
	}
}

func TestDestroyRechecksAfterConfigurationCall(t *testing.T) {
	b, n := newFakeBackend()
	g := b.Glue
	if err := g.OnCreate(n, 1, "Parent", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	_, err := g.DestroyCallback(n, 1, nil, func(r Ref) bool { return r == 2 }, func() (bool, error) {
		g.OnDestroy(n, 1, false)
		return false, g.OnCreate(n, 1, "Replacement", 4, 5, 6, 0)
	})
	if err != nil || len(n.live) != 3 || !n.live[5] || !n.live[6] {
		t.Fatal(err, n.live)
	}
}

func TestQuirkCollidingActivityIDs(t *testing.T) {
	b, n := newFakeBackend()
	g := b.Glue
	if err := g.OnCreate(n, 1, "Parent", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	attrs := PlatformSpecificWindowBuilderAttributes{}.WithActivityName("Next")
	n.launch = func() {
		if err := g.OnCreate(n, 2, "Next", 4, 5, 6, 0); err != nil {
			t.Fatal(err)
		}
	}
	first, err := b.NewWindow(nil, tao.WindowAttributes{}, attrs)
	if err != nil {
		t.Fatal(err)
	}
	// Force Kotlin's random ID to collide while the first window still lives.
	n.launch = func() {
		if err := g.OnCreate(n, 2, "Next", 7, 8, 9, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = b.NewWindow(nil, tao.WindowAttributes{}, attrs); err == nil {
		t.Fatal("accepted a preexisting ID")
	}
	manager, err := first.(*Window).RawWindowHandleRWH06(n)
	if err != nil || manager != 9 {
		t.Fatal("expected the colliding manager", manager, err)
	}
}
