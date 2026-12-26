//go:build !android

package tray

import (
	"errors"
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

type rejectingHook struct {
	countingHook
	menu *menu.Menu
	err  error
}

func (h *rejectingHook) OnUpdate(_, _, _ string, _ []byte, _ bool, m *menu.Menu) error {
	h.menu = m
	return h.err
}

func TestLinuxHookRejectedMenu(t *testing.T) {
	hook := &rejectingHook{err: errors.New("menu refused")}
	SetLinuxHook(hook)
	defer SetLinuxHook(nil)
	old, next := menu.New(menu.MenuOptions{}), menu.New(menu.MenuOptions{})
	icon, err := New(Options{Menu: old})
	if err != nil {
		t.Fatal(err)
	}
	defer icon.Remove()
	if err := icon.SetMenu(next); err != hook.err || hook.menu != next {
		t.Fatalf("hook did not reject the replacement: %v", err)
	}
	hook.err = nil
	if err := icon.SetTitle("new title"); err != nil {
		t.Fatal(err)
	}
	if hook.menu != old || icon.Menu() != old {
		t.Error("title update replayed the rejected menu")
	}
}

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
