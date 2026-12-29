// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/image/plugin.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

type resourceTableOwner interface {
	ResourcesTable() *resources.ResourceTable
}

func commandItem(invoke ipc.Invoke, plugin, key string) ipc.CommandItem {
	return ipc.CommandItem{
		Plugin:  &plugin,
		Name:    invoke.Message.Command(),
		Key:     key,
		Message: &invoke.Message,
		ACL:     invoke.ACL,
		HasACL:  invoke.HasACL,
	}
}

func decodeCommandArg[T any](invoke ipc.Invoke, plugin, key string) (T, bool) {
	var val T
	if err := ipc.CommandArgFromJSON(commandItem(invoke, plugin, key), &val); err != nil {
		_ = invoke.Resolver.InvokeError(*err)
		return val, false
	}
	return val, true
}

func resolveCommandResult(invoke ipc.Invoke, val any, err error) {
	if err != nil {
		_ = invoke.Resolver.Reject(err)
		return
	}
	_ = invoke.Resolver.ResolveAny(val)
}

func webviewResourceTable(invoke ipc.Invoke) (*resources.ResourceTable, bool) {
	owner, ok := invoke.Message.Webview().(resourceTableOwner)
	if !ok || owner == nil || owner.ResourcesTable() == nil {
		_ = invoke.Resolver.Reject(MissingSliceError{"webview resources_table"})
		return nil, false
	}
	return owner.ResourcesTable(), true
}

type wirePathBuf string

func (p *wirePathBuf) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "path string"}
	}
	*p = wirePathBuf(s)
	return nil
}

type wireBorrowedStr string

func (s *wireBorrowedStr) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	str, ok := v.(string)
	if !ok {
		return &wireTypeError{got: describeWireValue(v), want: "a borrowed string"}
	}
	*s = wireBorrowedStr(str)
	return nil
}

// ImageDecoder returns the feature-selected decoder shared by native
// consumers and the JavaScript image commands.
func (r managerRef) ImageDecoder() image.Decoder {
	if ctx := r.manager().context; ctx != nil {
		return ctx.ImageDecoder
	}
	return image.AllFormats
}

// ResolveImage applies the app's Cargo image features and this view's resources.
func (w *Webview) ResolveImage(value image.JsImage) (*image.Image, error) {
	return w.ImageDecoder().IntoImg(value, w.ResourcesTable())
}

// imagePlugin mirrors tauri::image::plugin::init.
func imagePlugin() (*Plugin, error) { return imagePluginWithDecoder(image.AllFormats) }

func imagePluginWithDecoder(decoder image.Decoder) (*Plugin, error) {
	return &Plugin{
		Name: "image",
		ExtendAPI: func(invoke ipc.Invoke) bool {
			const plugin = "image"
			command := invoke.Message.Command()
			// Feature-disabled handlers take no arguments in Tauri.
			if decoder == image.NoFormats && (command == "from_bytes" || command == "from_path") {
				_ = invoke.Resolver.Reject(decoder.DisabledError(command))
				return true
			}
			switch command {
			case "new":
				rgba, ok := decodeCommandArg[[]byte](invoke, plugin, "rgba")
				if !ok {
					return true
				}
				width, ok := decodeCommandArg[uint32](invoke, plugin, "width")
				if !ok {
					return true
				}
				height, ok := decodeCommandArg[uint32](invoke, plugin, "height")
				if !ok {
					return true
				}
				table, ok := webviewResourceTable(invoke)
				if !ok {
					return true
				}
				rid, err := image.NewCmd(table, rgba, width, height)
				resolveCommandResult(invoke, rid, err)
				return true

			case "from_bytes":
				data, ok := decodeCommandArg[[]byte](invoke, plugin, "bytes")
				if !ok {
					return true
				}
				table, ok := webviewResourceTable(invoke)
				if !ok {
					return true
				}
				rid, err := decoder.FromBytesCmd(table, data)
				resolveCommandResult(invoke, rid, err)
				return true

			case "from_path":
				p, ok := decodeCommandArg[wirePathBuf](invoke, plugin, "path")
				if !ok {
					return true
				}
				table, ok := webviewResourceTable(invoke)
				if !ok {
					return true
				}
				rid, err := decoder.FromPathCmd(table, string(p))
				resolveCommandResult(invoke, rid, err)
				return true

			case "rgba":
				rid, ok := decodeCommandArg[resources.ResourceId](invoke, plugin, "rid")
				if !ok {
					return true
				}
				table, ok := webviewResourceTable(invoke)
				if !ok {
					return true
				}
				rgba, err := image.RGBACmd(table, rid)
				if err != nil {
					_ = invoke.Resolver.Reject(err)
					return true
				}
				// Tauri 2.12 switched from Vec<u8> to an IPC Response.
				// Direct invoke callers can distinguish Array from ArrayBuffer.
				if coreCommandBefore(invoke, 12) {
					_ = invoke.Resolver.ResolveAny(rgba)
				} else {
					_ = invoke.Resolver.Resolve(ipc.NewResponse(ipc.NewInvokeResponseBodyRaw(rgba)))
				}
				return true

			case "size":
				rid, ok := decodeCommandArg[resources.ResourceId](invoke, plugin, "rid")
				if !ok {
					return true
				}
				table, ok := webviewResourceTable(invoke)
				if !ok {
					return true
				}
				size, err := image.SizeCmd(table, rid)
				resolveCommandResult(invoke, size, err)
				return true

			default:
				return false
			}
		},
	}, nil
}
