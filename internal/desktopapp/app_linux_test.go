//go:build linux && !android

package desktopapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

// The pages of an application without an identifier keep what they stored with v0.5.0, and apart from other programs.
func TestDataDirectory(t *testing.T) {
	program := filepath.Base(os.Args[0])
	for _, c := range []struct{ identifier, data, want string }{
		{"dev.gouri.app", "/data", ""},
		{"", "/data", "/data/" + program},
		{"", "", "/home/somebody/.local/share/" + program},
	} {
		t.Setenv("HOME", "/home/somebody")
		t.Setenv("XDG_DATA_HOME", c.data)
		app, err := desktopadapter.ConvertConfig(core.Config{Identifier: c.identifier}, desktopadapter.Settings{GOOS: "linux"})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := new(App).dataDirectory(app); got != c.want || err != nil {
			t.Errorf("identifier %q, XDG_DATA_HOME %q: %q, %v, want %q", c.identifier, c.data, got, err, c.want)
		}
	}
}
