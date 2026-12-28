// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package plugincommand does for the commands of a plugin what #[tauri::command] and generate_handler! generate.
package plugincommand

import (
	"errors"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

// A Call is one call of a command.
type Call struct {
	Webview *tauri.Webview           // nil in tests
	App     *tauri.AppHandle         // nil in tests
	Table   *resources.ResourceTable // of the webview
	Invoke  ipc.Invoke
}

// A rejection goes to the page without flattening it to an error string.
type rejection struct{ *ipc.InvokeError }

// Reject preserves a plugin's structured error payload.
func Reject(value any) error {
	e := ipc.InvokeErrorFromValue(value)
	return rejection{&e}
}

// Args reads arguments: a name, a pointer to its place, a name and so on. An *ipc.Channel is a place too. Return the
// error from the command.
func (c *Call) Args(namesAndPlaces ...any) error {
	for i := 0; i < len(namesAndPlaces); i += 2 {
		item := ipc.CommandItem{Name: c.Invoke.Message.Command(), Key: namesAndPlaces[i].(string), Message: &c.Invoke.Message}
		var err *ipc.InvokeError
		if channel, ok := namesAndPlaces[i+1].(*ipc.Channel); ok {
			*channel, err = ipc.ChannelFromCommand(item)
		} else {
			err = ipc.CommandArgFromJSON(item, namesAndPlaces[i+1])
		}
		if err != nil {
			return rejection{err}
		}
	}
	return nil
}

// A Command returns nil, a value for JSON, or an ipc.Response. Errors return their message unless built with Reject.
type Command func(*Call) (any, error)

// Handler runs the commands beside the event loop. Those in atOnce are functions without async in Rust: they are done when
// the handler returns, so a page that does not wait for them still gets them in its order.
func Handler(commands map[string]Command, atOnce ...string) tauri.InvokeHandler {
	return func(i ipc.Invoke) bool {
		run, ok := commands[i.Message.Command()]
		if !ok {
			return false
		}
		if slices.Contains(atOnce, i.Message.Command()) {
			i.Resolver = i.Resolver.AtOnce()
		}
		i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
			c := &Call{Invoke: i}
			if w, ok := i.Message.Webview().(*tauri.Webview); ok && w != nil {
				c.Webview, c.App, c.Table = w, w.AppHandle(), w.ResourcesTable()
			}
			return run.Respond(c)
		})
		return true
	}
}

// Respond runs the command and makes the answer for the page.
func (run Command) Respond(c *Call) (ipc.InvokeResponseBody, *ipc.InvokeError) {
	v, err := run(c)
	if err == nil {
		r, ok := v.(ipc.IpcResponse)
		var body ipc.InvokeResponseBody
		if ok {
			body, err = r.Body()
		} else {
			body, err = ipc.MarshalIpcResponse(v)
		}
		if err == nil {
			return body, nil
		}
	}
	var arg rejection
	if errors.As(err, &arg) {
		return ipc.InvokeResponseBody{}, arg.InvokeError
	}
	e := ipc.InvokeErrorFromString(err.Error())
	return ipc.InvokeResponseBody{}, &e
}
