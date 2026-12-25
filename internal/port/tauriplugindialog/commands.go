// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/commands.rs.

package tauriplugindialog

import (
	"os"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// paths is the system whose paths the dialogs give.
var paths = map[bool]rustpath.System{false: rustpath.Unix, true: rustpath.Windows}[runtime.GOOS == "windows"]

// DialogFilter is commands::DialogFilter.
type DialogFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

// OpenDialogOptions is commands::OpenDialogOptions. The last two fields are for phones: they are read and
// checked, and nothing uses them here.
type OpenDialogOptions struct {
	Title                *string
	Filters              []DialogFilter
	Multiple             bool
	Directory            bool
	DefaultPath          *string
	Recursive            bool
	CanCreateDirectories *bool
	PickerMode           *pickerMode
	FileAccessMode       *fileAccessMode
}

// optionsField is a field of the options with the place it goes to.
type optionsField struct {
	name     string
	optional bool // Option, or else serde(default)
	dst      any
}

func decodeOptions(data []byte, name string, fields []optionsField) error {
	names := make([]serdejson.Field, len(fields))
	for i, f := range fields {
		names[i] = serdejson.Field{Name: f.name, Optional: f.optional, Default: !f.optional}
	}
	if v, err := serdejson.Parse(data); err != nil {
		return err
	} else if _, object := v.(*serdejson.Object); !object {
		if _, sequence := v.([]any); !sequence {
			return ipc.InvalidType(v, "struct "+name)
		}
	}
	values, err := serdejson.DecodeNamedStruct(data, name, names...)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if v, ok := values[f.name]; ok {
			if err := ipc.DecodeValue(v, f.dst); err != nil {
				return err
			}
		}
	}
	return nil
}

func (o *OpenDialogOptions) UnmarshalJSON(data []byte) error {
	return decodeOptions(data, "OpenDialogOptions", []optionsField{
		{"title", true, &o.Title},
		{"filters", false, &o.Filters},
		{"multiple", false, &o.Multiple},
		{"directory", false, &o.Directory},
		{"defaultPath", true, &o.DefaultPath},
		{"recursive", false, &o.Recursive},
		{"canCreateDirectories", true, &o.CanCreateDirectories},
		{"pickerMode", false, &o.PickerMode},
		{"fileAccessMode", false, &o.FileAccessMode},
	})
}

// SaveDialogOptions is commands::SaveDialogOptions.
type SaveDialogOptions struct {
	Title                *string
	Filters              []DialogFilter
	DefaultPath          *string
	CanCreateDirectories *bool
}

func (o *SaveDialogOptions) UnmarshalJSON(data []byte) error {
	return decodeOptions(data, "SaveDialogOptions", []optionsField{
		{"title", true, &o.Title},
		{"filters", false, &o.Filters},
		{"defaultPath", true, &o.DefaultPath},
		{"canCreateDirectories", true, &o.CanCreateDirectories},
	})
}

// pickerMode is PickerMode and fileAccessMode is FileAccessMode, both of src/lib.rs.
type (
	pickerMode     string
	fileAccessMode string
)

func (m *pickerMode) UnmarshalJSON(data []byte) error {
	return decodeUnit(data, (*string)(m), "document", "media", "image", "video")
}

func (m *fileAccessMode) UnmarshalJSON(data []byte) error {
	return decodeUnit(data, (*string)(m), "copy", "scoped")
}

// setDefaultPath is set_default_path.
func setDefaultPath(d rfd.AsyncFileDialog, defaultPath string) rfd.AsyncFileDialog {
	// we need to adjust the separator on Windows: https://github.com/tauri-apps/tauri/issues/8074
	defaultPath = componentsOf(defaultPath)
	if info, err := os.Stat(defaultPath); err == nil && !info.Mode().IsRegular() {
		return d.SetDirectory(defaultPath)
	}
	parent, hasParent := paths.Parent(defaultPath)
	fileName, hasName := paths.FileName(defaultPath)
	if !hasParent || !hasName {
		return d.SetDirectory(defaultPath)
	}
	if parent != "" { // parent.components().count() > 0
		d = d.SetDirectory(parent)
	}
	return d.SetFileName(strings.ToValidUTF8(fileName, "\uFFFD"))
}

// componentsOf is path.components().collect().
func componentsOf(path string) string {
	out := ""
	components := paths.Components(path)
	for {
		c, ok := components.Next()
		if !ok {
			return out
		}
		paths.Push(&out, c.Text)
	}
}

// fileDialog is what open and save make of the options they share, with From<FileDialogBuilder> for
// AsyncFileDialog.
func fileDialog(parent *rfd.RawWindowHandle, title, defaultPath *string, can *bool, filters []DialogFilter) rfd.AsyncFileDialog {
	d := rfd.NewAsyncFileDialog(false).SetCanCreateDirectories(can == nil || *can)
	if parent != nil {
		d = d.SetParent(*parent)
	}
	if title != nil {
		d = d.SetTitle(*title)
	}
	if defaultPath != nil {
		d = setDefaultPath(d, *defaultPath)
	}
	for _, f := range filters {
		d = d.AddFilter(f.Name, f.Extensions)
	}
	return d
}

// openCommand is open. The scope of tauri-plugin-fs is not asked, as that plugin is not translated.
func (d *Dialog) openCommand(window *tauri.Window, options OpenDialogOptions) (any, error) {
	dialog := fileDialog(windowHandle(window), options.Title, options.DefaultPath, options.CanCreateDirectories, options.Filters)
	picked, err := blocking(d, func() rfd.DialogFutureType[[]string] { return d.open(dialog, options.Directory, options.Multiple) })
	if err != nil || picked == nil {
		return nil, err
	}
	for i, path := range picked {
		// tauri_scope.allow_directory(&path, options.directory) and allow_file
		d.allow(path, options.Directory, options.Directory)
		picked[i] = paths.Simplified(path)
	}
	if options.Multiple {
		return picked, nil
	}
	return picked[0], nil
}

// allow adds what the person chose to the scope of tauri, which is that of the asset protocol.
func (d *Dialog) allow(path string, directory, recursive bool) {
	if scopes, ok := tauri.TryState[tauri.Scopes](d.app); ok && scopes.Get().AllowDrop != nil {
		scopes.Get().AllowDrop(path, directory, recursive)
	}
}

// saveCommand is save.
func (d *Dialog) saveCommand(window *tauri.Window, options SaveDialogOptions) (any, error) {
	dialog := fileDialog(windowHandle(window), options.Title, options.DefaultPath, options.CanCreateDirectories, options.Filters)
	path, err := blocking(d, func() rfd.DialogFutureType[*string] { return d.save(dialog) })
	if err != nil || path == nil {
		return nil, err
	}
	d.allow(*path, false, false)
	return paths.Simplified(*path), nil
}

// messageCommand is message.
func (d *Dialog) messageCommand(window *tauri.Window, title *string, message string, kind *MessageDialogKind, buttons *MessageDialogButtons) (any, error) {
	dialog := rfd.NewAsyncMessageDialog().SetTitle(d.app.PackageInfo().Name).SetDescription(message)
	if title != nil {
		dialog = dialog.SetTitle(*title)
	}
	if parent := windowHandle(window); parent != nil {
		dialog = dialog.SetParent(*parent)
	}
	if kind != nil {
		dialog = dialog.SetLevel(rfd.MessageLevel(*kind))
	}
	var set rfd.MessageButtons
	if buttons != nil {
		set = rfd.MessageButtons(*buttons)
	}
	result, err := d.showMessageDialog(dialog, set)
	return messageDialogResult(result), err
}

// extendAPI is tauri::generate_handler![open, save, message].
func (d *Dialog) extendAPI(i ipc.Invoke) bool {
	cmd := i.Message.Command()
	var run func(window *tauri.Window, arg func(key string, dst any) bool) (any, error)
	switch cmd {
	case "open":
		run = func(window *tauri.Window, arg func(string, any) bool) (any, error) {
			var options OpenDialogOptions
			if !arg("options", &options) {
				return nil, nil
			}
			return d.openCommand(window, options)
		}
	case "save":
		run = func(window *tauri.Window, arg func(string, any) bool) (any, error) {
			var options SaveDialogOptions
			if !arg("options", &options) {
				return nil, nil
			}
			return d.saveCommand(window, options)
		}
	case "message":
		run = func(window *tauri.Window, arg func(string, any) bool) (any, error) {
			var title *string
			var message string
			var kind *MessageDialogKind
			var buttons *MessageDialogButtons
			if !arg("title", &title) || !arg("message", &message) || !arg("kind", &kind) || !arg("buttons", &buttons) {
				return nil, nil
			}
			return d.messageCommand(window, title, message, kind, buttons)
		}
	default:
		return false
	}
	i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
		var window *tauri.Window
		if w, ok := i.Message.Webview().(*tauri.Webview); ok && w != nil {
			window = w.Window()
		}
		var invalid *ipc.InvokeError
		result, err := run(window, func(key string, dst any) bool {
			invalid = ipc.CommandArgFromJSON(ipc.CommandItem{Name: cmd, Key: key, Message: &i.Message}, dst)
			return invalid == nil
		})
		if invalid != nil {
			return ipc.InvokeResponseBody{}, invalid
		}
		if err == nil {
			var body ipc.InvokeResponseBody
			if body, err = ipc.MarshalIpcResponse(result); err == nil {
				return body, nil
			}
		}
		e := ipc.InvokeErrorFromString(err.Error())
		return ipc.InvokeResponseBody{}, &e
	})
	return true
}
