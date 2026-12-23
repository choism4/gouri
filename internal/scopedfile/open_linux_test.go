package scopedfile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenByComponent(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "note")
	fd, err := openByComponent(path, os.O_CREATE|os.O_WRONLY|syscall.O_CLOEXEC, 0600)
	if err != nil {
		t.Fatal(err)
	}
	syscall.Close(fd)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
