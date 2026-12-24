package plugin

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestScopeFIFOName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Pipe")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := resolvePathWithSymlinks(path); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("name lookup blocked on FIFO")
	}
}
