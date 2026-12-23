package plugin

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWindowsScopeNames(t *testing.T) {
	for _, name := range []string{"report.", "report ", "report:stream", "CON", "nul.txt", "COM1", "LPT1.log"} {
		if validFSPath(filepath.Join(t.TempDir(), name)) {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestWindowsScopeShortName(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Long document name.txt")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wide, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf [32768]uint16
	n, err := syscall.GetShortPathName(wide, &buf[0], uint32(len(buf)))
	if err != nil || n >= uint32(len(buf)) {
		t.Fatalf("short path: %d %v", n, err)
	}
	short := syscall.UTF16ToString(buf[:n])
	if filepath.Base(short) == filepath.Base(path) {
		t.Skip("8.3 names disabled")
	}
	got, err := resolvePathWithSymlinks(short)
	if err != nil || filepath.Base(got) != filepath.Base(path) {
		t.Fatalf("long name: %q %v", got, err)
	}
}
