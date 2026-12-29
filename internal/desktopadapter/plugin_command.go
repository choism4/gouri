// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"errors"
	"net/http"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// PluginCommand runs at the end of Tauri's normal plugin dispatch. The
// authority has checked the qualified name. A command macro, however,
// sees the local name and the original body, even for binary requests.
type PluginCommand struct {
	Handler core.InvokeHandler
	Async   bool
}

func (c PluginCommand) Invoke(call port.Invoke) {
	run := func() (body port.InvokeResponseBody, failure *port.InvokeError) {
		defer func() {
			if recover() != nil {
				body, failure = pluginError(errors.New("Command handler panicked"))
			}
		}()
		return c.run(call)
	}
	if c.Async {
		call.Resolver.RespondAsyncSerialized(run)
		return
	}
	body, failure := run()
	_ = call.Resolver.Respond(body, failure)
}

func pluginError(err error) (port.InvokeResponseBody, *port.InvokeError) {
	if rejection, ok := err.(portcommand.Rejection); ok {
		return port.InvokeResponseBody{}, &port.InvokeError{Value: rejection.RawMessage}
	}
	failure := port.InvokeErrorFromError(err)
	return port.InvokeResponseBody{}, &failure
}

func (c PluginCommand) run(call port.Invoke) (port.InvokeResponseBody, *port.InvokeError) {
	v, ok := call.Message.Webview().(*tauri.Webview)
	if !ok || v == nil || call.Context == nil {
		return pluginError(errGone)
	}
	name := call.Message.Command()
	request := port.InvokeRequest{Command: name, Context: call.Context}
	request.Sender.IsCurrent = call.DocumentCurrent
	doc := bindingDocument(v, request)
	if !doc.mayRun() {
		return pluginError(errGone)
	}
	headers := make(map[string]string)
	for key, values := range call.Message.Headers() {
		key = http.CanonicalHeaderKey(key)
		switch key {
		case "Tauri-Invoke-Key", port.DocumentHeader, ownContract, "X-Gouri-Args":
			continue
		}
		if _, exists := headers[key]; exists || len(values) != 1 {
			return pluginError(errors.New(ipc.ErrCodeInvalidArgs + ": ambiguous headers"))
		}
		headers[key] = values[0]
	}
	ctx := ipc.WithHeaders(doc.ctx, headers)
	input := call.Message.Payload()
	args := input.JSON
	if input.Kind == port.InvokeBodyRaw {
		args = nil
		ctx = portcommand.WithRawRequest(ctx, name, nil, input.Raw)
	} else {
		args = input.IntoJSON()
	}
	value, err := c.Handler(ctx, args)
	if err != nil {
		return pluginError(err)
	}
	entry, err := ipc.EncodeTauriResponseEntry(core.NewInvokeResponse("", value))
	if err != nil {
		return pluginError(err)
	}
	if entry.IsBinary {
		return port.InvokeResponseBody{Kind: port.InvokeResponseBodyRaw, Raw: entry.Data}, nil
	}
	return port.InvokeResponseBody{Kind: port.InvokeResponseBodyJSON, JSON: string(entry.Data)}, nil
}
