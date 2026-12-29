//go:build !android

package linux_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
	"github.com/choism4/gouri/pkg/core"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

func TestMain(m *testing.M) {
	scenes.Main(m, map[string]func() error{"media": media, "identity": identity})
}

// The workflows look for the next two by name.

// Checks in a real webview which pages may call the application.
func TestLinuxOwnPagesInAWebView(t *testing.T) { scenes.Run(t, scenes.Pages) }

func TestDesktopWireAndDefaults(t *testing.T) { scenes.Run(t, scenes.Contract) }

func TestScenes(t *testing.T) {
	for _, name := range scenes.Everywhere {
		t.Run(name, func(t *testing.T) { scenes.Run(t, name) })
	}
	// A display with two pixels for one.
	t.Run("geometry at scale 2", func(t *testing.T) { scenes.Run(t, scenes.Geometry, "GDK_SCALE=2") })
	t.Run(scenes.Data, func(t *testing.T) { scenes.Run(t, scenes.Data) })
	t.Run("media", func(t *testing.T) { t.Log(scenes.Run(t, "media")) })
}

func TestConfiguredGTKIdentity(t *testing.T) { scenes.Run(t, "identity") }

func TestTauriGTKIdentity(t *testing.T) { scenes.Run(t, "identity", "GOURI_TEST_TAURI_DEFAULTS=1") }

func identity() error {
	a, err := linuxrt.NewApp()
	if err != nil {
		return err
	}
	cfg := core.Config{Identifier: "org.example.gouriidentity", ProductName: "Identity Probe"}
	want := cfg.Identifier
	if os.Getenv("GOURI_TEST_TAURI_DEFAULTS") == "1" {
		cfg.App.TauriWindowDefaults = true
		want = filepath.Base(os.Args[0])
	}
	if err := a.Configure(cfg); err != nil {
		return err
	}
	if _, err := a.CreateWindow(core.WindowOptions{Label: "main", Width: 320, Height: 200, URL: "about:blank"}); err != nil {
		return err
	}
	h, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return err
	}
	defer purego.Dlclose(h)
	var program, application func() string
	purego.RegisterLibFunc(&program, h, "g_get_prgname")
	purego.RegisterLibFunc(&application, h, "g_get_application_name")
	if program() != want || application() != cfg.ProductName {
		return fmt.Errorf("GLib identity %q / %q, want %q / %q", program(), application(), want, cfg.ProductName)
	}
	return nil
}
