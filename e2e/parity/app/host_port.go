//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package main

import (
	"errors"
	"os"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauripluginnotification"
	"github.com/choism4/gouri/internal/port/tauripluginopener"
	"github.com/choism4/gouri/internal/port/tauripluginprocess"
	"github.com/choism4/gouri/internal/port/tauripluginshell"
	"github.com/choism4/gouri/internal/port/tauripluginsingleinstance"
	"github.com/choism4/gouri/internal/port/tauripluginwindowstate"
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

func attachPortPlugins(app core.App) (bool, error) {
	reg, ok := app.(interface{ RegisterPortPlugin(*tauri.Plugin) error })
	if !ok {
		return false, nil
	}
	if os.Getenv("PARITY_SINGLE_INSTANCE") == "1" {
		if err := reg.RegisterPortPlugin(tauripluginsingleinstance.Init(func(_ *tauri.AppHandle, args []string, cwd string) {
			host("single-instance", map[string]any{"args": args, "cwd": cwd})
		})); err != nil {
			return false, err
		}
	}
	if err := reg.RegisterPortPlugin(tauripluginprocess.Init()); err != nil {
		return false, err
	}
	if err := reg.RegisterPortPlugin(tauripluginshell.Init()); err != nil {
		return false, err
	}
	if err := reg.RegisterPortPlugin(tauripluginopener.Init()); err != nil {
		return false, err
	}
	if err := reg.RegisterPortPlugin(tauripluginnotification.Init()); err != nil {
		return false, err
	}
	if os.Getenv("PARITY_WINDOW_STATE") == "1" {
		if err := reg.RegisterPortPlugin(tauripluginwindowstate.NewBuilder().Build()); err != nil {
			return false, err
		}
	}
	return true, attachPortInstallers(reg)
}

func exitCodeFromErr(err error) (int, bool) {
	var exitErr desktopadapter.ExitError
	if errors.As(err, &exitErr) {
		return int(exitErr.Code), true
	}
	return 0, false
}
