package guitest

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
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

// acquireDesktop locks a file that all test binaries share. It waits until deadline, or
// without a limit if that is zero.
func acquireDesktop(deadline time.Time) (release func(), err error) {
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "gouri-gui-tests.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		ok, err := tryLock(f)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if ok {
			return func() {
				var o syscall.Overlapped
				_, _, _ = procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&o)))
				_ = f.Close()
			}, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			_ = f.Close()
			return nil, errors.New("the tests of another process have used the desktop until the end of this one's -timeout")
		}
		time.Sleep(20 * time.Millisecond)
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
