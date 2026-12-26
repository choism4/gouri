package windows_test

import (
	"testing"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
)

func TestMain(m *testing.M) {
	scenes.Main(m, map[string]func() error{"tauri reference": tauriReference, "fullscreen": fullscreen, "front": front})
}

// The workflows look for the next two by name.

// Checks in a real webview which pages may call the application.
func TestE2EOwnPagesInAWebView(t *testing.T) { scenes.Run(t, scenes.Pages) }

func TestDesktopWireAndDefaults(t *testing.T) { scenes.Run(t, scenes.Contract) }

func TestScenes(t *testing.T) {
	for _, name := range append(scenes.Everywhere, scenes.LiveResize, scenes.Data, "fullscreen", "front") {
		t.Run(name, func(t *testing.T) { scenes.Run(t, name) })
	}
}
