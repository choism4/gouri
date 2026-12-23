package guitest

import (
	"os"
	"path/filepath"
	"testing"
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
	})
	if !free() {
		t.Error("still locked after the test that held it")
	}
}
