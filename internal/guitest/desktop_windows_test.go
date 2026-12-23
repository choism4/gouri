package guitest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLockDesktop(t *testing.T) {
	t.Setenv("TMP", t.TempDir()) // away from the lock of the GUI tests
	holderPath := filepath.Join(os.TempDir(), desktopHolderFile)
	free := func() bool {
		f, err := os.OpenFile(filepath.Join(os.TempDir(), desktopLockFile), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		ok, err := tryLock(f)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !free() {
		t.Fatal("locked before the test")
	}
	t.Run("holder", func(t *testing.T) {
		LockDesktop(t)
		if free() {
			t.Error("a second lock succeeded")
		}
		if _, err := os.Stat(holderPath); err != nil {
			t.Errorf("holder file missing while locked: %v", err)
		}
		t.Run("asks again", func(t *testing.T) { LockDesktop(t) })
		if free() {
			t.Error("released although the outer test still runs")
		}
	})
	if !free() {
		t.Error("still locked after the test that held it")
	}
	if _, err := os.Stat(holderPath); !os.IsNotExist(err) {
		t.Errorf("holder file still present after release: %v", err)
	}
	t.Setenv(Env, "1")
	t.Run("Require", func(t *testing.T) {
		Require(t)
		if free() {
			t.Error("Require does not wait for the desktop")
		}
	})

	// Another holder has it: both explicit deadline and zero deadline must fail and name it.
	oldWait := defaultAcquireWait
	defaultAcquireWait = 50 * time.Millisecond
	t.Cleanup(func() { defaultAcquireWait = oldWait })

	other, err := acquireDesktop(time.Time{}, "TestOtherHolder")
	if err != nil {
		t.Fatal(err)
	}
	wantPID := fmt.Sprintf("process %d", os.Getpid())
	if _, err := acquireDesktop(time.Now().Add(50*time.Millisecond), "TestWaiter"); err == nil {
		t.Error("locked twice with deadline")
	} else {
		for _, want := range []string{"-timeout", wantPID, "TestOtherHolder", "(this process)"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("deadline error %q missing %q", err, want)
			}
		}
	}
	if _, err := acquireDesktop(time.Time{}, "TestWaiterNoDeadline"); err == nil {
		t.Error("locked twice without deadline")
	} else {
		for _, want := range []string{"no -test.timeout set", wantPID, "TestOtherHolder", "(this process)"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("zero-deadline error %q missing %q", err, want)
			}
		}
	}
	time.AfterFunc(100*time.Millisecond, other)
	again, err := acquireDesktop(time.Now().Add(30*time.Second), "TestWaiterRetry")
	if err != nil {
		t.Fatal(err)
	}
	again()
}
