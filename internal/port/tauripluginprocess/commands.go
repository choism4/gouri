// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-process 2.4.0, src/commands.rs.

package tauripluginprocess

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// exit mirrors commands::exit.
func exit(app *tauri.AppHandle, code int32) error {
	return app.Exit(code)
}

// restart mirrors commands::restart.
func restart(app *tauri.AppHandle) error {
	return app.RequestRestart()
}

func invoke(i ipc.Invoke) bool {
	app := appHandleFromInvoke(i)
	switch i.Message.Command() {
	case "exit":
		item := ipc.CommandItem{Name: "exit", Key: "code", Message: &i.Message}
		var code int32
		if err := ipc.CommandArgFromJSON(item, &code); err != nil {
			_ = i.Resolver.InvokeError(*err)
			return true
		}
		if app == nil {
			_ = i.Resolver.Reject("app handle unavailable")
			return true
		}
		if err := exit(app, code); err != nil {
			_ = i.Resolver.Reject(err.Error())
			return true
		}
		_ = i.Resolver.ResolveAny(nil)
		return true
	case "restart":
		if app == nil {
			_ = i.Resolver.Reject("app handle unavailable")
			return true
		}
		if err := restart(app); err != nil {
			_ = i.Resolver.Reject(err.Error())
			return true
		}
		_ = i.Resolver.ResolveAny(nil)
		return true
	default:
		return false
	}
}
