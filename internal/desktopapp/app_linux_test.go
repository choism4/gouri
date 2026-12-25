//go:build linux && !android

package desktopapp

import (
	"os"
	"os/user"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

// The pages of an application keep what they stored with v0.5.0, and apart from other programs.
func TestDataDirectory(t *testing.T) {
	program := filepath.Base(os.Args[0])
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ identifier, data, home, want string }{
		{"dev.gouri.app", "/data", "/home/somebody", ""},
		{"dev.gouri.app", "", "/home/somebody", ""},
		{"dev.gouri.app", "data", "/home/somebody", "data/dev.gouri.app"},
		{"", "/data", "/home/somebody", "/data/" + program},
		{"", "data", "/home/somebody", "data/" + program},
		{"", "", "/home/somebody", "/home/somebody/.local/share/" + program},
		{"", "", "", filepath.Join(account.HomeDir, ".local/share", program)},
	} {
		t.Setenv("HOME", c.home)
		t.Setenv("XDG_DATA_HOME", c.data)
		app, err := desktopadapter.ConvertConfig(core.Config{Identifier: c.identifier}, desktopadapter.Settings{GOOS: "linux"})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := new(App).dataDirectory(app); got != c.want || err != nil {
			t.Errorf("identifier %q, XDG_DATA_HOME %q, HOME %q: %q, %v, want %q", c.identifier, c.data, c.home, got, err, c.want)
		}
	}
}
