//go:build !darwin && !windows

package tray

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/plugin"
)

// Without a LinuxHook nothing shows the icon; creating one must fail instead
// of returning a handle for an icon that never appears.
func TestLinuxTrayWithoutHookIsUnsupported(t *testing.T) {
	SetLinuxHook(nil)
	b := &linuxBackend{entries: make(map[uintptr]*linuxTrayEntry)}
	_, err := b.Create(&TrayIcon{id: "t"})
	if err == nil || !strings.Contains(err.Error(), plugin.ErrCodeUnsupported) {
		t.Fatalf("Create without hook: err = %v, want %s", err, plugin.ErrCodeUnsupported)
	}
	if len(b.entries) != 0 {
		t.Fatalf("failed Create left %d entries", len(b.entries))
	}
}
