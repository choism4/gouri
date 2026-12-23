package guitest

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockDesktop(t *testing.T) {
	t.Setenv("TMP", t.TempDir()) // away from the lock of the GUI tests
	free := func() bool {
		f, err := os.OpenFile(filepath.Join(os.TempDir(), "gouri-gui-tests.lock"), os.O_CREATE|os.O_RDWR, 0o600)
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
		t.Run("asks again", func(t *testing.T) { LockDesktop(t) })
		if free() {
			t.Error("released although the outer test still runs")
		}
	})
	if !free() {
		t.Error("still locked after the test that held it")
	}
	t.Setenv(Env, "1")
	t.Run("Require", func(t *testing.T) {
		Require(t)
		if free() {
			t.Error("Require does not wait for the desktop")
		}
	})

	// Another process has it.
	other, err := acquireDesktop(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireDesktop(time.Now().Add(50 * time.Millisecond)); err == nil {
		t.Error("locked twice")
	}
	time.AfterFunc(100*time.Millisecond, other)
	again, err := acquireDesktop(time.Now().Add(30 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	again()
}
