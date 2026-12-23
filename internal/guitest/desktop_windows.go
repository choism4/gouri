package guitest

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")

	// defaultAcquireWait limits how long acquireDesktop waits when the test binary
	// runs without -test.timeout (so deadline is zero).
	defaultAcquireWait = 3 * time.Minute
)

const (
	lockfileFailImmediately = 0x1
	lockfileExclusiveLock   = 0x2
	errorLockViolation      = syscall.Errno(33)
	errorIOPending          = syscall.Errno(997)
	desktopLockFile         = "gouri-gui-tests.lock"
	desktopHolderFile       = "gouri-gui-tests.holder"
)

// acquireDesktop locks a file that all test binaries share and records owner in a
// companion file so waiters that time out can name who holds it. It waits until
// deadline, or defaultAcquireWait if deadline is zero.
func acquireDesktop(deadline time.Time, owner string) (release func(), err error) {
	dir := os.TempDir()
	f, err := os.OpenFile(filepath.Join(dir, desktopLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	holderPath := filepath.Join(dir, desktopHolderFile)
	hasDeadline := !deadline.IsZero()
	limit := deadline
	if !hasDeadline {
		limit = time.Now().Add(defaultAcquireWait)
	}
	for {
		ok, err := tryLock(f)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if ok {
			writeHolder(holderPath, owner)
			return func() {
				// Remove the holder note while we still hold the exclusive lock.
				_ = os.Remove(holderPath)
				var o syscall.Overlapped
				_, _, _ = procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&o)))
				_ = f.Close()
			}, nil
		}
		if time.Now().After(limit) {
			_ = f.Close()
			who := describeHolder(holderPath)
			if hasDeadline {
				return nil, fmt.Errorf("another process held the desktop until this test's -timeout; held by %s", who)
			}
			return nil, fmt.Errorf("waited %s for the desktop lock (no -test.timeout set); held by %s", defaultAcquireWait, who)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func writeHolder(holderPath, owner string) {
	owner = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(owner)
	line := fmt.Sprintf("%d\t%s\t%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339), owner)
	_ = os.WriteFile(holderPath, []byte(line), 0o600)
}

func describeHolder(holderPath string) string {
	data, err := os.ReadFile(holderPath)
	if err != nil {
		return fmt.Sprintf("unknown process (%s unreadable: %v)", filepath.Base(holderPath), err)
	}
	parts := strings.SplitN(strings.TrimSpace(string(data)), "\t", 3)
	if len(parts) < 2 {
		return fmt.Sprintf("unknown process (%q)", strings.TrimSpace(string(data)))
	}
	pid, err := strconv.Atoi(parts[0])
	if err != nil || pid <= 0 {
		return fmt.Sprintf("unknown process (%q)", strings.TrimSpace(string(data)))
	}
	who := program(uint32(pid))
	if len(parts) == 3 && parts[2] != "" {
		who += " test " + parts[2]
	}
	who += " since " + parts[1]
	switch pid {
	case os.Getpid():
		who += " (this process)"
	case os.Getppid():
		who += " (parent of this process)"
	}
	return who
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
