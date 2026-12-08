package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tauri adds its default menu (muda's App/Edit/Window tree) only on macOS;
// Linux and Windows windows get a menu bar only when the app sets one. The
// scaffolded main.go must follow that.
func TestInitMainGoAddsDefaultMenuOnlyOnMacOS(t *testing.T) {
	projectDir := filepath.Join(t.TempDir(), "menu-app")
	var out, errOut bytes.Buffer
	if err := dispatch([]string{"init", "menu-app", "--dir", projectDir, "--gouri-replace", repoRootDir(t), "--json"}, &out, &errOut); err != nil {
		t.Fatalf("gouri init: %v\n%s", err, errOut.String())
	}
	raw, err := os.ReadFile(filepath.Join(projectDir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	assertDefaultMenuDarwinOnly(t, string(raw))
}

func assertDefaultMenuDarwinOnly(t *testing.T, src string) {
	t.Helper()
	const gate = `if runtime.GOOS == "darwin" {`
	const add = `opts = append(opts, gourirt.WithMenu(core.DefaultMenu(cfg.ProductName)))`
	i := strings.Index(src, gate)
	if i < 0 {
		t.Fatalf("main.go does not gate the default menu on macOS:\n%s", src)
	}
	block := src[i:]
	if end := strings.Index(block, "\n\t}"); end >= 0 {
		block = block[:end]
	}
	if !strings.Contains(block, add) {
		t.Fatalf("default menu is not added inside the macOS gate:\n%s", block)
	}
	if n := strings.Count(src, "core.DefaultMenu("); n != 1 {
		t.Fatalf("core.DefaultMenu appears %d times, want only the macOS one", n)
	}
	if strings.Contains(src, `runtime.GOOS != "windows"`) {
		t.Fatalf("main.go still adds the default menu on Linux")
	}
}
