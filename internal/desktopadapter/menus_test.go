// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"log/slog"
	"testing"

	"github.com/choism4/gouri/pkg/plugin/menu"
)

func TestMacUnsupportedMenuKeyIsOmitted(t *testing.T) {
	m := &Menus{app: &App{opts: Options{Settings: Settings{GOOS: "darwin"}, Logger: slog.Default()}}}
	i := menu.NewMenuItem(menu.MenuItemOptions{Text: "Play", Accelerator: "MediaPlayPause"})
	key, err := m.key(i)
	if err != nil || key != nil {
		t.Fatalf("unsupported native shortcut should be omitted, got %v, %v", key, err)
	}
}
