//go:build !android

package linux_test

import (
	"testing"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
)

func TestMain(m *testing.M) { scenes.Main(m, map[string]func() error{"media": media}) }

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
	t.Run("media", func(t *testing.T) { t.Log(scenes.Run(t, "media")) })
}
