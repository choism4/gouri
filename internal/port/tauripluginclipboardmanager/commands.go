// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-clipboard-manager 2.5.0, src/commands.rs.

package tauripluginclipboardmanager

import (
	"errors"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

// jsImage is JsImage with the message of serde.
type jsImage struct{ image.JsImage }

func (i *jsImage) UnmarshalJSON(data []byte) error {
	if i.JsImage.UnmarshalJSON(data) != nil {
		return errors.New("data did not match any variant of untagged enum JsImage")
	}
	return nil
}

// invoke runs the commands away from the main thread, as async functions.
func (c *Clipboard) invoke(i ipc.Invoke) bool {
	name := i.Message.Command()
	var run func(arg func(key string, to any), table *resources.ResourceTable) func() (any, error)
	none := func(err error) (any, error) { return nil, err }
	switch name {
	case "write_text", "write_secret":
		run = func(arg func(string, any), _ *resources.ResourceTable) func() (any, error) {
			var text plugincommand.BorrowedStr
			arg("text", &text)
			if name == "write_secret" {
				return func() (any, error) { return none(c.WriteSecret(string(text))) }
			}
			var label *string // only for Android
			arg("label", &label)
			return func() (any, error) { return none(c.WriteText(string(text))) }
		}
	case "read_text":
		run = func(func(string, any), *resources.ResourceTable) func() (any, error) {
			return func() (any, error) { return c.ReadText() }
		}
	case "write_image":
		run = func(arg func(string, any), table *resources.ResourceTable) func() (any, error) {
			var js jsImage
			arg("image", &js)
			return func() (any, error) {
				img, err := js.IntoImg(table)
				if err != nil {
					return nil, err
				}
				return none(c.WriteImage(img))
			}
		}
	case "read_image":
		run = func(_ func(string, any), table *resources.ResourceTable) func() (any, error) {
			return func() (any, error) {
				img, err := c.ReadImage()
				if err != nil {
					return nil, err
				}
				return table.Add(img), nil
			}
		}
	case "write_html":
		run = func(arg func(string, any), _ *resources.ResourceTable) func() (any, error) {
			var html plugincommand.BorrowedStr
			arg("html", &html)
			var alt *plugincommand.BorrowedStr
			arg("altText", &alt)
			return func() (any, error) { return none(c.WriteHTML(string(html), (*string)(alt))) }
		}
	case "clear":
		run = func(func(string, any), *resources.ResourceTable) func() (any, error) {
			return func() (any, error) { return none(c.Clear()) }
		}
	default:
		return false
	}
	i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
		var table *resources.ResourceTable
		if w, ok := i.Message.Webview().(*tauri.Webview); ok && w != nil {
			table = w.ResourcesTable()
		}
		var wrong *ipc.InvokeError
		f := run(func(key string, to any) {
			if wrong == nil {
				wrong = ipc.CommandArgFromJSON(ipc.CommandItem{Name: name, Key: key, Message: &i.Message}, to)
			}
		}, table)
		if wrong != nil {
			return ipc.InvokeResponseBody{}, wrong
		}
		v, err := f()
		if err == nil {
			var body ipc.InvokeResponseBody
			if body, err = ipc.MarshalIpcResponse(v); err == nil {
				return body, nil
			}
		}
		e := ipc.InvokeErrorFromString(err.Error())
		return ipc.InvokeResponseBody{}, &e
	})
	return true
}
