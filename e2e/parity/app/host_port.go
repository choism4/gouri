//go:build (darwin && !ios) || windows || (linux && !android)

package main

import (
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/tauriplugin"
)

// attachHostObserver takes the raw tauri.RunEvent, so that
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

// tauriPlugins returns the plugins of src-tauri/src/main.rs, in its order, as an application adds them.
func tauriPlugins() []tauriplugin.Plugin {
	if publicPlugins {
		return nil
	}
	var all []tauriplugin.Plugin
	if os.Getenv("PARITY_SINGLE_INSTANCE") == "1" {
		all = append(all, tauriplugin.SingleInstance(func(args []string, cwd string) {
			host("single-instance", map[string]any{"args": args, "cwd": cwd})
		}, tauriplugin.ForwardDeepLinks()), tauriplugin.DeepLink())
	}
	if os.Getenv("PARITY_WINDOW_STATE") == "1" {
		all = append(all, tauriplugin.WindowState())
	}
	if os.Getenv("PARITY_PLUGINS") == "1" {
		all = append(all, tauriplugin.Autostart(tauriplugin.AutostartArgs("--quiet", "two words")), tauriplugin.CLI(), tauriplugin.DeepLink(), tauriplugin.FS(), tauriplugin.PersistedScope(), tauriplugin.HTTP(), tauriplugin.OS(), tauriplugin.Positioner(), tauriplugin.Store(),
			tauriplugin.SQL(tauriplugin.SQLMigrations("sqlite:parity.db",
				tauriplugin.SQLMigration{Version: 1, Description: "people", SQL: "CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT UNIQUE, size REAL, data)"},
				tauriplugin.SQLMigration{Version: 2, Description: "the first two", SQL: "INSERT INTO people (name) VALUES ('한국어');\nINSERT INTO people (name, size) VALUES ('b', 2)"},
				tauriplugin.SQLMigration{Version: 3, Description: "back", SQL: "DROP TABLE people", Down: true})),
			tauriplugin.Upload(), tauriplugin.WebSocket(), tauriplugin.GlobalShortcut(),
			tauriplugin.Log(tauriplugin.LogFilter(func(_ slog.Level, target string) bool { return strings.HasPrefix(target, "webview") }),
				tauriplugin.LogTargets(tauriplugin.LogDir(""), tauriplugin.LogWebview())))
	}
	if port, err := strconv.ParseUint(os.Getenv("PARITY_LOCALHOST"), 10, 16); err == nil {
		all = append(all, tauriplugin.Localhost(uint16(port), tauriplugin.LocalhostOnRequest(func(url string, header map[string]string) {
			header["X-Parity"] = url
			if strings.Contains(url, "keep") {
				header["Cache-Control"] = "max-age=1"
			}
		})))
	}
	return append(all, tauriplugin.Dialog(), tauriplugin.Shell(), tauriplugin.Opener(), tauriplugin.Process(),
		tauriplugin.Notification(), tauriplugin.ClipboardManager(), tauriplugin.Updater())
}
