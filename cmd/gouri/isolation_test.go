package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestEmbedIsolation(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n//go:embed gouri*.conf.json\nvar config embed.FS\n")
	write(core.ConfigFileName, `{"identifier":"org.example.notes","productName":"Notes","version":"1.2.3","app":{"security":{"pattern":{"use":"isolation","options":{"dir":"secure"}}}}}`)
	patch := []byte(`{"version":"2.0.0","app":{"security":{"devCsp":null}}}`)
	cfg, _, err := loadProjectConfig(dir, dir, "linux", nil)
	if err != nil {
		t.Fatal(err)
	}
	build := func() ([]byte, error) {
		return embedIsolation(dir, cfg.App.Security, patch)
	}
	if _, err := build(); err == nil {
		t.Fatal("accepted missing isolation directory")
	}
	if err := os.Mkdir(filepath.Join(dir, "secure"), 0700); err != nil {
		t.Fatal(err)
	}
	const index = `<html><body><script src="entry.js"></script></body></html>`
	write("secure/index.html", index)
	write("secure/entry.js", "function unused() {}")
	if _, err := build(); err == nil || !strings.Contains(err.Error(), "__TAURI_ISOLATION_HOOK__") {
		t.Fatalf("missing hook: %v", err)
	}
	for _, value := range []string{"one", "two"} {
		hook := `window.__TAURI_ISOLATION_HOOK__ = function(d) { d.payload.value = "` + value + `"; return d }`
		write("secure/entry.js", hook)
		compiled, err := build()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(compiled, []byte(`"devCsp":null`)) {
			t.Fatal("lost another CLI deletion")
		}
		err = withCLIOverrideFile(dir, compiled, func() error {
			parsed, err := core.ParseConfigFS(os.DirFS(dir), "linux")
			if err != nil {
				return err
			}
			page := parsed.App.Security.Isolation
			if page == nil || parsed.Version != "2.0.0" || len(page.Scripts) < 2 || len(page.Styles) == 0 {
				t.Fatal("incomplete compiled config")
			}
			if !bytes.Contains(page.HTML, []byte(hook)) || bytes.Contains(page.HTML, []byte("entry.js")) || !bytes.Contains(page.HTML, []byte("__TEMPLATE_origin__")) {
				t.Fatal("expected inlined hook and a runtime template")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, core.CLIOverrideConfigFileName)); !os.IsNotExist(err) {
			t.Fatal("temporary config left behind")
		}
		data, err := os.ReadFile(filepath.Join(dir, "secure/index.html"))
		if err != nil || string(data) != index {
			t.Fatal("source page changed")
		}
	}
	cfg.App.Security.Pattern = json.RawMessage(`{"use":"brownfield"}`)
	if got, err := build(); err != nil || !bytes.Equal(got, patch) {
		t.Fatal("unexpected change to brownfield mode", err)
	}
}
