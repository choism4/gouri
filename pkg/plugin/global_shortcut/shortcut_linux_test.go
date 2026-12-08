//go:build !darwin && !windows

package global_shortcut

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/plugin"
)

// Without a LinuxHook no key grab exists; registering must fail instead of
// reporting a shortcut that never fires.
func TestLinuxShortcutWithoutHookIsUnsupported(t *testing.T) {
	b := &linuxBackend{entries: make(map[uint32]Accelerator)}
	err := b.Register(1, Accelerator{}, func(ShortcutState) {})
	if err == nil || !strings.Contains(err.Error(), plugin.ErrCodeUnsupported) {
		t.Fatalf("Register without hook: err = %v, want %s", err, plugin.ErrCodeUnsupported)
	}
	if len(b.entries) != 0 {
		t.Fatalf("failed Register left %d entries", len(b.entries))
	}
}
