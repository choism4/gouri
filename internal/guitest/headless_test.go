package guitest

import (
	"runtime"
	"strings"
	"testing"
)

// record is a testing.TB that notes a failure or a skip instead of ending the test.
type record struct {
	testing.TB
	name     string
	fatal    string
	skipped  bool
	cleanups []func()
}

func (r *record) Name() string     { return r.name }
func (r *record) Helper()          {}
func (r *record) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }
func (r *record) Fatal(args ...any) {
	r.fatal, _ = args[0].(string)
	runtime.Goexit()
}
func (r *record) Fatalf(format string, args ...any) { r.fatal = format; runtime.Goexit() }
func (r *record) Skip(...any)                       { r.skipped = true; runtime.Goexit() }

// run calls f as a test function would, which Fatal and Skip can leave.
func (r *record) run(f func(testing.TB)) *record {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f(r)
	}()
	<-done
	return r
}

func TestHeadless(t *testing.T) {
	for _, reason := range []string{"", " \t"} {
		if r := (&record{TB: t, name: "TestA"}).run(func(t testing.TB) { Headless(t, reason) }); r.fatal == "" {
			t.Errorf("reason %q accepted", reason)
		}
	}

	for _, enabled := range []string{"", "1"} {
		t.Setenv(Env, enabled)
		marked := (&record{TB: t, name: "TestA"}).run(func(t testing.TB) { Headless(t, "a fake") })
		if marked.fatal != "" {
			t.Fatal(marked.fatal)
		}
		for what, use := range map[string]func(testing.TB){"Require": Require, "LockDesktop": LockDesktop} {
			for _, name := range []string{"TestA", "TestA/sub/sub"} {
				if r := (&record{TB: t, name: name}).run(use); !strings.Contains(r.fatal, "guitest.Headless") || r.skipped {
					t.Errorf("%s in %s, %s=%q: %+v", what, name, Env, enabled, r)
				}
			}
		}
		// Another test of the same process is not concerned, also not one with a longer name.
		other := (&record{TB: t, name: "TestAB"}).run(func(t testing.TB) { refuseHeadless(t, "x") })
		if other.fatal != "" {
			t.Error("another test was refused")
		}
		for _, f := range marked.cleanups {
			f()
		}
		if r := (&record{TB: t, name: "TestA"}).run(func(t testing.TB) { refuseHeadless(t, "x") }); r.fatal != "" {
			t.Error("still marked after the test")
		}
	}
}
