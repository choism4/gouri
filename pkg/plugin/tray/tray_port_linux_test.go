//go:build gouri_port && linux && !android

package tray

import (
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

type countingHook struct{ created, updated, removed int }

func (h *countingHook) OnCreate(string, string, string, []byte, bool) error { h.created++; return nil }
func (h *countingHook) OnUpdate(string, string, string, []byte, bool, *menu.Menu) error {
	h.updated++
	return nil
}
func (h *countingHook) OnRemove(string) error { h.removed++; return nil }

// An icon stays with the backend that made it, also when the hook changes.
func TestPortTrayHook(t *testing.T) {
	hook, p := &countingHook{}, &portTrays{}
	desktopowner.SetTrays(p)
	SetLinuxHook(hook)
	defer func() { SetLinuxHook(nil); desktopowner.SetTrays(nil) }()
	hooked, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	SetLinuxHook(nil)
	ported, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	SetLinuxHook(hook)
	if err := hooked.SetTitle("x"); err != nil {
		t.Error(err)
	}
	if err := ported.Remove(); err != nil {
		t.Error(err)
	}
	if err := hooked.Remove(); err != nil {
		t.Error(err)
	}
	if *hook != (countingHook{1, 1, 1}) || len(p.calls) != 2 {
		t.Error(*hook, p.calls)
	}
}
