package guitest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x1
	lockfileExclusiveLock   = 0x2
	errorLockViolation      = syscall.Errno(33)
	errorIOPending          = syscall.Errno(997)
)

// LockDesktop keeps other tests that call it away from the keyboard until t is done.
//
// go test runs the test binaries of several packages at once, and they share one
// desktop with one keyboard. A key that one of them holds down counts for the windows
// of all others: a file dialog that is confirmed while Ctrl is down reads its name
// field again, where Windows leaves out known extensions, and reports that the file
// does not exist. A test calls LockDesktop if it presses keys, or if keys pressed by
// another test would change its result.
func LockDesktop(t testing.TB) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "gouri-gui-tests.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("desktop lock: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() }) // releases the lock, as does the end of the process
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		ok, err := tryLock(f)
		if err != nil {
			t.Fatalf("desktop lock: %v", err)
		}
		if ok {
			t.Cleanup(func() {
				var o syscall.Overlapped
				_, _, _ = procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&o)))
			})
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("desktop lock: another test has held it for 3 minutes")
		}
	}
}

func tryLock(f *os.File) (bool, error) {
	var o syscall.Overlapped
	r, _, err := procLockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&o)))
	switch {
	case r != 0:
		return true, nil
	case err == errorLockViolation || err == errorIOPending:
		return false, nil
	}
	return false, err
}
