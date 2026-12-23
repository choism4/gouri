package protocol

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestAssetFileIdentity(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note")
	if err := os.WriteFile(path, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.CreateTemp(root, "other")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if got := new(AssetHandler).serveCheckedFile(other, expected, http.MethodGet, nil); got.StatusCode != http.StatusForbidden {
		t.Fatalf("different file status %d", got.StatusCode)
	}
}
