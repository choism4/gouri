//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package main

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
)

// attachHostObserver connects directly to raw tauri.RunEvent on gouri_port so
// host events match src-tauri/src/main.rs verbatim (including exit-requested
// with code:null on last close / Alt+F4 / Cmd+W, exit inside
// applicationWillTerminate: on macOS Cmd+Q, and no synthetic destroyed events
// from desktopadapter.forgetAll during RunEventExit).
func attachHostObserver(app core.App) bool {
	obs, ok := app.(interface{ SetRunEventObserver(func(tauri.RunEvent)) })
	if !ok {
		return false
	}
	obs.SetRunEventObserver(func(e tauri.RunEvent) {
		switch v := e.Runtime.(type) {
		case tauriruntime.RunEventWindowEvent:
			switch v.Event.(type) {
			case tauriruntime.WindowEventCloseRequested:
				host("close-requested", map[string]any{"label": v.Label})
			case tauriruntime.WindowEventDestroyed:
				host("destroyed", map[string]any{"label": v.Label})
			}
		case tauriruntime.RunEventExitRequested:
			var code any
			if v.Code != nil {
				code = *v.Code
			}
			host("exit-requested", map[string]any{"code": code})
		case tauriruntime.RunEventExit:
			host("exit", map[string]any{})
		}
	})
	return true
}
