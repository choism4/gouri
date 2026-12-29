// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-window-state 2.5.0, src/cmd.rs.

package tauripluginwindowstate

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// getStateFlags mirrors cmd::get_state_flags.
func getStateFlags(ps *pluginState, flags *uint32) (StateFlags, error) {
	if flags != nil {
		f, ok := StateFlagsFromBits(*flags)
		if !ok {
			return 0, fmt.Errorf("Invalid state flags bits: %d", *flags)
		}
		return f, nil
	}
	return ps.stateFlags, nil
}

// Before 2.4 both commands require flags. Treat a missing key and a
// JSON null as separate deserialization errors, as with Rust's u32.
func (ps *pluginState) flagsArg(item ipc.CommandItem) (*uint32, *ipc.InvokeError) {
	item.Key = "flags"
	if ps.api.requiredFlags {
		var bits uint32
		if err := ipc.CommandArgFromJSON(item, &bits); err != nil {
			return nil, err
		}
		return &bits, nil
	}
	var flags *uint32
	if err := ipc.CommandArgFromJSON(item, &flags); err != nil {
		return nil, err
	}
	return flags, nil
}

// saveWindowStateCmd mirrors cmd::save_window_state.
func saveWindowStateCmd(app *tauri.AppHandle, ps *pluginState, cache *windowStateCache, flags *uint32) error {
	f, err := getStateFlags(ps, flags)
	if err != nil {
		return err
	}
	if err := saveWindowState(app, ps, cache, f); err != nil {
		return fmt.Errorf("%s", err.Error())
	}
	return nil
}

// restoreStateCmd mirrors cmd::restore_state.
func restoreStateCmd(app *tauri.AppHandle, ps *pluginState, cache *windowStateCache, restoring *restoringWindowState, label string, flags *uint32) error {
	f, err := getStateFlags(ps, flags)
	if err != nil {
		return err
	}
	ww := app.GetWebviewWindow(label)
	if ww == nil {
		return fmt.Errorf("Couldn't find window with label: %s", label)
	}
	if err := restoreState(ww.Window, ps, cache, restoring, f); err != nil {
		return fmt.Errorf("%s", err.Error())
	}
	return nil
}

// filenameCmd mirrors cmd::filename.
func filenameCmd(ps *pluginState) string {
	return ps.filename
}

func (ps *pluginState) extendAPI(cache *windowStateCache, restoring *restoringWindowState) tauri.InvokeHandler {
	return func(i ipc.Invoke) bool {
		cmd := i.Message.Command()
		switch cmd {
		case "save_window_state", "restore_state", "filename":
		default:
			return false
		}
		// Upstream declares save_window_state and restore_state as async fn.
		i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
			w, ok := i.Message.Webview().(*tauri.Webview)
			if !ok || w == nil {
				failed := ipc.InvokeErrorFromString("webview unavailable")
				return ipc.InvokeResponseBody{}, &failed
			}
			app := w.AppHandle()
			item := ipc.CommandItem{Name: cmd, Message: &i.Message}
			switch cmd {
			case "filename":
				body, err := ipc.MarshalIpcResponse(filenameCmd(ps))
				if err != nil {
					failed := ipc.InvokeErrorFromError(err)
					return ipc.InvokeResponseBody{}, &failed
				}
				return body, nil
			case "save_window_state":
				flags, invalid := ps.flagsArg(item)
				if invalid != nil {
					return ipc.InvokeResponseBody{}, invalid
				}
				if err := saveWindowStateCmd(app, ps, cache, flags); err != nil {
					failed := ipc.InvokeErrorFromString(err.Error())
					return ipc.InvokeResponseBody{}, &failed
				}
				body, err := ipc.MarshalIpcResponse(nil)
				if err != nil {
					failed := ipc.InvokeErrorFromError(err)
					return ipc.InvokeResponseBody{}, &failed
				}
				return body, nil
			case "restore_state":
				item.Key = "label"
				var label string
				if err := ipc.CommandArgFromJSON(item, &label); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
				flags, invalid := ps.flagsArg(item)
				if invalid != nil {
					return ipc.InvokeResponseBody{}, invalid
				}
				if err := restoreStateCmd(app, ps, cache, restoring, label, flags); err != nil {
					failed := ipc.InvokeErrorFromString(err.Error())
					return ipc.InvokeResponseBody{}, &failed
				}
				body, err := ipc.MarshalIpcResponse(nil)
				if err != nil {
					failed := ipc.InvokeErrorFromError(err)
					return ipc.InvokeResponseBody{}, &failed
				}
				return body, nil
			}
			return ipc.InvokeResponseBody{}, nil
		})
		return true
	}
}
