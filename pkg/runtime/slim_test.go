//go:build (darwin && !ios) || windows || (linux && !android)

package runtime_test

import (
	"github.com/choism4/gouri/pkg/core"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

// Compile-time check that pkg/runtime app helpers accept both SlimApp and core.App.
func _() {
	var slim gourirt.SlimApp
	var full core.App
	var _ gourirt.SlimApp = full

	var menu gourirt.AppMenu
	var tray gourirt.TrayIconOptions
	var menuFn gourirt.MenuEventHandler
	var trayFn gourirt.TrayIconEventHandler

	_ = func() {
		_, _ = gourirt.WindowByLabel(slim, "main")
		_, _ = gourirt.WindowByLabel(full, "main")
		_ = gourirt.WindowEval(slim)
		_ = gourirt.WindowEval(full)
		_ = gourirt.OnMenuEvent(slim, menuFn)
		_ = gourirt.OnMenuEvent(full, menuFn)
		_ = gourirt.SetAppMenu(slim, menu)
		_ = gourirt.SetAppMenu(full, menu)
		_, _ = gourirt.RunReturn(slim)
		_, _ = gourirt.RunReturn(full)
		_ = gourirt.AddTrayIcon(slim, tray)
		_ = gourirt.AddTrayIcon(full, tray)
		_ = gourirt.OnTrayIconEvent(slim, trayFn)
		_ = gourirt.OnTrayIconEvent(full, trayFn)
	}
}
