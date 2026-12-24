//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package menu

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
)

// TestPortMenu makes a menu before there is an application and uses it after that.
func TestPortMenu(t *testing.T) {
	early := New(MenuOptions{Items: []Item{NewMenuItem(MenuItemOptions{ID: "a"})}})
	if err := early.SetAsAppMenu(); !errors.Is(err, errNoApplication) {
		t.Fatal(err)
	}
	b := newMockBackend()
	desktopowner.SetMenus(b)
	t.Cleanup(func() { desktopowner.SetMenus(nil) })
	if err := errors.Join(early.SetAsAppMenu(), early.SetAsWindowMenu("w"), early.PopupAt("w", nil), early.Get("a").SetText("b"), early.Destroy()); err != nil {
		t.Fatal(err)
	}
	if NewPlugin().backend != (portBackend{}) {
		t.Error("the plugin has another backend")
	}
}
