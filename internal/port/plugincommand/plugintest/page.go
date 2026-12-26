// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package plugintest calls the commands of a plugin as a page does.
package plugintest

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Channel is an argument for a channel of the page.
const Channel = "__CHANNEL__:3"

// Page is a webview without an engine.
type Page struct {
	Plugin *tauri.Plugin
	// Event gets the JSON of what the plugin sends to a channel.
	Event func(data string)
}

// Label is main.
func (*Page) Label() string { return "main" }

// IsRegistered is true.
func (*Page) IsRegistered() bool { return true }

// Eval does nothing.
func (*Page) Eval(string) error { return nil }

// ChannelQueue is not there.
func (*Page) ChannelQueue() *ipc.ChannelDataIpcQueue { return nil }

// StateManager is not there.
func (*Page) StateManager() any { return nil }

// ChannelInterceptor calls Event.
func (p *Page) ChannelInterceptor() ipc.ChannelInterceptorFn {
	return func(_ ipc.Webview, _ ipc.CallbackFn, _ int, body ipc.InvokeResponseBody) bool {
		if p.Event != nil {
			p.Event(body.JSON)
		}
		return true
	}
}

// Call waits for the JSON of the answer. For an error it is the word error with the text.
func (p *Page) Call(t *testing.T, command string, args map[string]any) string {
	t.Helper()
	data, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan ipc.InvokeResponse, 1)
	resolver := ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { got <- r }, command, 1, 2)
	if !p.Plugin.ExtendAPI(ipc.Invoke{Message: ipc.NewInvokeMessage(p, command, ipc.NewInvokeBodyJSON(data), nil), Resolver: resolver}) {
		t.Fatal(command, "is no command")
	}
	r := <-got
	if r.IsErr {
		var text string
		if err := json.Unmarshal(r.Err.Value, &text); err != nil {
			t.Fatalf("%s: %s", command, r.Err.Value)
		}
		return "error " + text
	}
	return r.Ok.JSON
}
