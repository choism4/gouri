package scopedfile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReadFileComplete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.bin")
	want := bytes.Repeat([]byte{0, 1, 2, 0xff, 0x80}, 2049)
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("content mismatch, read %d bytes, want %d", len(got), len(want))
	}
}
