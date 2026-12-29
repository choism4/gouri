package autolaunch

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/port/windowsregistry"
)

// The registry of the machine, with a name that no program has. Without the rights of an administrator only the part of
// the person is written.
func TestRegistry(t *testing.T) {
	a := &AutoLaunch{Name: fmt.Sprintf("gouri autolaunch test %d", os.Getpid()), Path: `C:\no such folder\x.exe`, Args: []string{"한 국"}}
	t.Cleanup(func() {
		_ = a.Disable()
		for _, r := range []root{localMachine, currentUser} {
			_ = nativeRegistry(V061).remove(r, taskManagerKey, a.Name)
		}
	})
	if on, err := a.IsEnabled(); on || err != nil {
		t.Fatal(on, err)
	}
	if err := errors.Join(a.Disable(), a.Enable()); err != nil {
		t.Fatal(err)
	}
	if on, err := a.IsEnabled(); !on || err != nil {
		t.Error(on, err)
	}
	n := native{}
	var found int
	for _, r := range []root{localMachine, currentUser} {
		if err := n.hasString(r, runKey, a.Name); err == nil {
			found++
			want := "\"C:\\no such folder\\x.exe\" \"한 국\"\x00"
			if data, err := n.bytes(r, runKey, a.Name); err != nil || len(data) != 2*len([]rune(want)) {
				t.Errorf("%q %v", data, err)
			}
		}
	}
	if found != 1 {
		t.Errorf("%d values, want 1", found)
	}
	if err := n.setBytes(currentUser, taskManagerKey, a.Name, "\x03\x00\x00\x00\x01\x02\x03\x04\x05\x06\x07\x08"); err == nil {
		if on, err := a.IsEnabled(); on || err != nil {
			t.Error("switched off in the task manager:", on, err)
		}
	} else if !errors.Is(err, errNotFound) {
		t.Error(err)
	}
	if err := a.Disable(); err != nil {
		t.Fatal(err)
	}
	if on, err := a.IsEnabled(); on || err != nil {
		t.Error(on, err)
	}
	if err := n.hasString(currentUser, runKey, a.Name); !errors.Is(err, errNotFound) || !strings.HasSuffix(err.Error(), "(os error -2147024894)") {
		t.Error(err)
	}
}

func TestPerUserRegistryAccess(t *testing.T) {
	// This fixture is outside the login keys. winreg never created a Run
	// key when it was missing, and returned the system error rather than
	// a failure with the HRESULT prefix.
	key := fmt.Sprintf(`Software\GouriRegistryTest%d`, os.Getpid())
	reg := nativeRegistry(V05)
	if err := reg.hasString(currentUser, key, "Reader"); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("missing test key: %v", err)
	}
	t.Cleanup(func() { _ = windowsregistry.CurrentUser.RemoveTree(key) })
	if err := reg.setString(currentUser, key, "Reader", "test"); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("must not create: %v", err)
	}
	k, err := windowsregistry.CurrentUser.Create(key)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := reg.hasString(currentUser, key, "Reader"); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("empty test key: %v", err)
	}
	if err := reg.setString(currentUser, key, "Reader", "test"); err != nil {
		t.Fatal(err)
	}
	if err := reg.hasString(currentUser, key, "Reader"); err != nil {
		t.Fatal(err)
	}
	if err := reg.remove(currentUser, key, "Reader"); err != nil {
		t.Fatal(err)
	}
	if err := reg.remove(currentUser, key, "Reader"); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("already removed: %v", err)
	}
}
