//go:build !darwin && !windows && (!gouri_port || !linux || android)

package menu

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/plugin"
)

// The Linux backend has no native menu bar or popup; installing or popping up
// a menu must fail instead of reporting success for a menu that never shows.
func TestLinuxMenuDisplayIsUnsupported(t *testing.T) {
	b := &linuxBackend{handles: make(map[*Menu]uintptr)}
	m := &Menu{}
	for name, err := range map[string]error{
		"SetAsAppMenu":    b.SetAsAppMenu(m),
		"SetAsWindowMenu": b.SetAsWindowMenu(m, "main"),
		"Popup":           b.Popup(m, "main", nil),
	} {
		if err == nil || !strings.Contains(err.Error(), plugin.ErrCodeUnsupported) {
			t.Errorf("%s: err = %v, want %s", name, err, plugin.ErrCodeUnsupported)
		}
	}
}
