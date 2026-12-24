//go:build darwin && !ios

package darwin

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

func TestLegacyOriginRejected(t *testing.T) {
	guitest.Require(t)
	a := &App{}
	cfgTauri := core.Config{
		ProductName: "App",
		Identifier:  "com.example.app",
		App:         core.AppConfig{UseTauriOrigin: true},
	}
	if err := a.Configure(cfgTauri); err == nil || !strings.Contains(err.Error(), "useTauriOrigin") {
		t.Fatalf("Configure must reject useTauriOrigin, got %v", err)
	}
	if a.hasCfg {
		t.Fatal("Configure must not store rejected config")
	}

	cfgHTTPS := core.Config{
		ProductName: "App",
		Identifier:  "com.example.app",
		App:         core.AppConfig{Windows: []core.WindowOptions{{Label: "main", UseHTTPSScheme: true}}},
	}
	if err := a.Configure(cfgHTTPS); err == nil || !strings.Contains(err.Error(), "useHttpsScheme") {
		t.Fatalf("Configure must reject useHttpsScheme, got %v", err)
	}

	if _, err := a.CreateWindow(core.WindowOptions{Label: "sec", UseHTTPSScheme: true}); err == nil || !strings.Contains(err.Error(), "useHttpsScheme") {
		t.Fatalf("CreateWindow must reject useHttpsScheme, got %v", err)
	}

	a.cfg = cfgTauri
	a.hasCfg = true
	if _, err := a.CreateWindow(core.WindowOptions{Label: "main"}); err == nil || !strings.Contains(err.Error(), "useTauriOrigin") {
		t.Fatalf("CreateWindow must reject stored useTauriOrigin config, got %v", err)
	}
	if err := a.Run(); err == nil || !strings.Contains(err.Error(), "useTauriOrigin") {
		t.Fatalf("Run must reject stored useTauriOrigin config, got %v", err)
	}
}
