package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The desktop builder selects the Tauri default on macOS, including the
// reserved Window and Help IDs. A second installation loses that identity.
func TestInitMainGoKeepsNativeMenu(t *testing.T) {
	projectDir := filepath.Join(t.TempDir(), "menu-app")
	var out, errOut bytes.Buffer
	if err := dispatch([]string{"init", "menu-app", "--dir", projectDir, "--gouri-replace", repoRootDir(t), "--json"}, &out, &errOut); err != nil {
		t.Fatalf("gouri init: %v\n%s", err, errOut.String())
	}
	raw, err := os.ReadFile(filepath.Join(projectDir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "WithMenu(") || strings.Contains(string(raw), "core.DefaultMenu(") {
		t.Errorf("scaffold replaces the native Tauri menu")
	}
}
