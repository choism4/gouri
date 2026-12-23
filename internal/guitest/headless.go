package guitest

import (
	"strings"
	"sync"
	"testing"
)

// headless has the names of the running tests that called Headless.
var headless struct {
	sync.Mutex
	tests map[string]bool
}

// Headless says that t opens no window and sends no input, although it calls something
// with a name that TestGUITestsAreGuarded takes for that: a fake runtime with a
// CreateWindow method, or a copy of the test binary started as a plain helper process.
// It is the first statement of the test function, and reason is a string literal.
//
// It is a promise that is checked. Until t is done, Require, LockDesktop and Foreground
// fail for t and its subtests. The guard goes on reporting what no fake needs: native
// window functions, input, built programs and --smoke-test. And it refuses the mark in
// packages that have the real windows, or whose tests import them.
func Headless(t testing.TB, reason string) {
	t.Helper()
	if strings.TrimSpace(reason) == "" {
		t.Fatal("guitest.Headless needs a reason")
	}
	name := rootTest(t)
	headless.Lock()
	defer headless.Unlock()
	if headless.tests == nil {
		headless.tests = map[string]bool{}
	}
	headless.tests[name] = true
	t.Cleanup(func() {
		headless.Lock()
		defer headless.Unlock()
		delete(headless.tests, name)
	})
}

// refuseHeadless fails t if it has promised to leave the desktop alone.
func refuseHeadless(t testing.TB, what string) {
	t.Helper()
	headless.Lock()
	marked := headless.tests[rootTest(t)]
	headless.Unlock()
	if marked {
		t.Fatalf("%s in a test that called guitest.Headless", what)
	}
}

// rootTest is the name of the test function that t belongs to.
func rootTest(t testing.TB) string {
	name, _, _ := strings.Cut(t.Name(), "/")
	return name
}
