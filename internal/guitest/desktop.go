package guitest

import (
	"sync"
	"testing"
	"time"
)

// desktop is the lock of this process on the desktop. A test that already holds it can
// ask again, itself or through a helper.
var desktop struct {
	mu      sync.Mutex
	holders int
	release func()
}

// LockDesktop keeps the tests of all other processes that use the desktop waiting until t
// and its cleanup functions are done. Require does this, too.
//
// go test runs the test binaries of several packages at once, and they share one desktop
// with one keyboard and one foreground window. A window that a test opens takes the focus
// from the window of another one, and a key that a test holds down counts for all of them.
//
// The lock ends with the process that holds it, so a test that crashes blocks nobody.
// There is no limit of its own for the wait: a test that hangs with the lock is ended by
// the -timeout of its go test, and a waiting one reports why before it reaches its own.
//
// Only Windows has the lock; elsewhere this does nothing.
func LockDesktop(t testing.TB) {
	t.Helper()
	refuseHeadless(t, "guitest.LockDesktop")
	desktop.mu.Lock()
	defer desktop.mu.Unlock()
	if desktop.holders == 0 {
		release, err := acquireDesktop(deadline(t))
		if err != nil {
			t.Fatalf("desktop lock: %v", err)
		}
		desktop.release = release
	}
	desktop.holders++
	t.Cleanup(func() {
		desktop.mu.Lock()
		defer desktop.mu.Unlock()
		if desktop.holders--; desktop.holders == 0 {
			desktop.release()
		}
	})
}

// deadline is when t has to give up, a little before go test ends the process. It is zero
// if there is no limit.
func deadline(t testing.TB) time.Time {
	if t, ok := t.(interface{ Deadline() (time.Time, bool) }); ok {
		if d, ok := t.Deadline(); ok {
			return d.Add(-5 * time.Second)
		}
	}
	return time.Time{}
}
