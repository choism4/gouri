//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
)

func TestConfigIpaPathSkipsFIFO(t *testing.T) {
	root := t.TempDir()
	stylized := "Demo App"
	a, err := app.FromRaw(root, app.Raw{
		Name:         "demo_app",
		StylizedName: &stylized,
		Identifier:   "com.example.demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	team := "TESTTEAM01"
	cfg, err := FromRaw(a, &Raw{DevelopmentTeam: &team})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.ExportDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	newIPA := filepath.Join(cfg.ExportDir(), "Demo App.ipa")
	if err := os.WriteFile(newIPA, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldIPA := filepath.Join(cfg.ExportDir(), "demo_app_iOS.ipa")
	if err := syscall.Mkfifo(oldIPA, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := cfg.IpaPath()
	if err != nil || got != newIPA {
		t.Fatalf("IpaPath should skip FIFO old path and choose new regular IPA, got (%q, %v), want %q", got, err, newIPA)
	}
	// FIFO alone must still return IpaMissingError.
	if err := os.Remove(newIPA); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.IpaPath(); err == nil {
		t.Fatal("expected missing IPA error when only FIFO exists")
	}
}
