package android

import (
	"errors"
	"reflect"
	"testing"
)

type fake struct {
	live   map[Ref]bool
	fail   Ref
	calls  []string
	launch func()
}

func (f *fake) Global(r Ref) (Ref, error) {
	if r == f.fail {
		return 0, errors.New("Java exception")
	}
	if f.live[r] {
		panic("duplicate global")
	}
	f.live[r] = true
	return r, nil
}
func (f *fake) Local(r Ref) (Ref, error) {
	if !f.live[r] {
		return 0, errors.New("released")
	}
	return r, nil
}
func (f *fake) DeleteGlobal(r Ref) {
	if !f.live[r] {
		panic("double release")
	}
	delete(f.live, r)
}
func (f *fake) AppClass(r Ref, s string) (Ref, error) {
	if s != "org.example.Next" {
		return 0, errors.New("wrong class")
	}
	return 1, nil
}
func (f *fake) StartActivity(Ref, Ref) (ActivityID, error) { f.launch(); return 2, nil }
func (f *fake) First()                                     { f.calls = append(f.calls, "first") }
func (f *fake) Setup(ActivityID, Ref)                      {}
func (f *fake) Intent(Ref)                                 { f.calls = append(f.calls, "intent") }
func (f *fake) Lifecycle(_ ActivityID, s string)           { f.calls = append(f.calls, s) }

func TestResumeAndRecreation(t *testing.T) {
	f := &fake{live: map[Ref]bool{}}
	g := New("org.example", f)
	g.OnFirstActivityCreate()
	g.OnFirstActivityCreate()
	for n := 0; n < 100; n++ {
		if err := g.OnCreate(f, 1, "main", Ref(100+n), Ref(200+n), Ref(300+n), 0); err != nil {
			t.Fatal(err)
		}
		if len(f.live) != 3 {
			t.Fatalf("live refs %v", f.live)
		}
		g.OnResume(1)
		if n == 0 && !reflect.DeepEqual(f.calls, []string{"first"}) {
			t.Fatal(f.calls)
		}
		if n > 0 && f.calls[len(f.calls)-1] != "resume" {
			t.Fatal(f.calls)
		}
		g.OnPause(1)
		g.OnDestroy(f, 1, n != 99)
		if n != 99 {
			if got, err := g.MainWindowManager(f); err != nil || got != Ref(300+n) || len(f.live) != 3 {
				t.Fatal("lost rotating activity", got, err, f.live)
			}
		} else if _, err := g.MainWindowManager(f); err == nil || len(f.live) != 1 {
			t.Fatal("retained dead activity")
		}
	}
	if len(f.calls) != 201 || f.calls[200] != "destroy" {
		t.Fatal(f.calls)
	}
	f.calls = nil
	if err := g.OnCreate(f, 1, "new", 4, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	g.OnResume(1)
	if len(f.calls) != 0 {
		t.Fatal("ID reuse did not reset resume")
	}
}

func TestRollbackAndReentrantCreate(t *testing.T) {
	f := &fake{live: map[Ref]bool{}, fail: 3}
	g := New("org.example", f)
	if err := g.OnCreate(f, 1, "main", 1, 2, 3, 0); err == nil || len(f.live) > 0 {
		t.Fatal("partial globals leaked")
	}
	f.fail = 0
	if err := g.OnCreate(f, 1, "main", 1, 2, 3, 9); err != nil {
		t.Fatal(err)
	}
	f.launch = func() {
		if err := g.OnCreate(f, 2, "Next", 4, 5, 6, 0); err != nil {
			t.Fatal(err)
		}
	}
	if id, err := g.CreateActivity(f, 1, "Next"); err != nil || id != 2 {
		t.Fatal(id, err)
	}
	if id, _, ok := g.NextAvailableActivity(); !ok || id != 1 {
		t.Fatal(id)
	}
	if id, _, ok := g.MainAndroidContext(); !ok || id != 1 {
		t.Fatal(id)
	}
	g.OnStart(2)
	g.OnWindowFocusChanged(2, true)
	g.OnWindowFocusChanged(2, false)
	g.OnLowMemory()
	g.OnStop(2)
	if !reflect.DeepEqual(f.calls, []string{"intent", "start", "focused", "unfocused", "low-memory", "stop"}) {
		t.Fatal(f.calls)
	}
}
