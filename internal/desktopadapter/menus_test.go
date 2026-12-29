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

func TestMirrorMenuEvent(t *testing.T) {
	legacy := Application{}
	if !legacy.mirrorMenuEvent("open") || legacy.mirrorMenuEvent(ownID+"7") {
		t.Fatal("lost the Go event or reused an internal menu ID")
	}
	current := Application{}
	current.features.source = true
	for _, a := range []Application{current, {TauriCrateVersion: "2.12.7"}, {TauriConfigSource: []byte("{}")}} {
		if a.mirrorMenuEvent("open") {
			t.Fatal("a native Tauri click also emitted tauri://menu-event")
		}
	}
}
