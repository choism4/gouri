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

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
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
	DefaultPath          *pathBuf
	Recursive            bool
	CanCreateDirectories *bool
	PickerMode           *pickerMode
	FileAccessMode       *fileAccessMode
}

func (o *OpenDialogOptions) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "OpenDialogOptions",
		plugincommand.Option("title", &o.Title),
		plugincommand.Default("filters", &o.Filters),
		plugincommand.Default("multiple", &o.Multiple),
		plugincommand.Default("directory", &o.Directory),
		plugincommand.Option("defaultPath", &o.DefaultPath),
		plugincommand.Default("recursive", &o.Recursive),
		plugincommand.Option("canCreateDirectories", &o.CanCreateDirectories),
		plugincommand.Default("pickerMode", &o.PickerMode),
		plugincommand.Default("fileAccessMode", &o.FileAccessMode),
	)
}

// SaveDialogOptions is commands::SaveDialogOptions.
type SaveDialogOptions struct {
	Title                *string
	Filters              []DialogFilter
	DefaultPath          *pathBuf
	CanCreateDirectories *bool
}

func (o *SaveDialogOptions) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "SaveDialogOptions",
		plugincommand.Option("title", &o.Title),
		plugincommand.Default("filters", &o.Filters),
		plugincommand.Option("defaultPath", &o.DefaultPath),
		plugincommand.Option("canCreateDirectories", &o.CanCreateDirectories),
	)
}

// pathBuf is PathBuf.
type pathBuf string

func (p *pathBuf) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "path string")
	}
	*p = pathBuf(s)
	return nil
}

// pickerMode is PickerMode and fileAccessMode is FileAccessMode, both of src/lib.rs.
type (
	pickerMode     string
	fileAccessMode string
)

func (m *pickerMode) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeUnit(data, (*string)(m), "document", "media", "image", "video")
}

func (m *fileAccessMode) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeUnit(data, (*string)(m), "copy", "scoped")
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
func fileDialog(parent *rfd.RawWindowHandle, title *string, defaultPath *pathBuf, can *bool, filters []DialogFilter) rfd.AsyncFileDialog {
	d := rfd.NewAsyncFileDialog(false).SetCanCreateDirectories(can == nil || *can)
	if parent != nil {
		d = d.SetParent(*parent)
	}
	if title != nil {
		d = d.SetTitle(*title)
	}
	if defaultPath != nil {
		d = setDefaultPath(d, string(*defaultPath))
	}
	for _, f := range filters {
		d = d.AddFilter(f.Name, f.Extensions)
	}
	return d
}

// openCommand is open.
func (d *Dialog) openCommand(window *tauri.Window, options OpenDialogOptions) (any, error) {
	dialog := fileDialog(windowHandle(window), options.Title, options.DefaultPath, options.CanCreateDirectories, options.Filters)
	picked, err := blocking(d, func() rfd.DialogFutureType[[]string] { return d.open(dialog, options.Directory, options.Multiple) })
	if err != nil || picked == nil {
		return nil, err
	}
	for i, path := range picked {
		if err := d.allow(path, options.Directory, options.Recursive); err != nil {
			return nil, err
		}
		picked[i] = paths.Simplified(path)
	}
	if options.Multiple {
		return picked, nil
	}
	return picked[0], nil
}

// allow adds what the person chose to the scope of tauri-plugin-fs, if the application has it, and to that of tauri, which
// is that of the asset protocol. A folder is always added to the latter with all that is below.
func (d *Dialog) allow(path string, directory, recursive bool) (err error) {
	if s := tauripluginfs.Scope(d.app); s != nil {
		if directory {
			err = s.AllowDirectory(path, recursive)
		} else {
			err = s.AllowFile(path)
		}
	}
	if scopes, ok := tauri.TryState[tauri.Scopes](d.app); err == nil && ok && scopes.Get().AllowDrop != nil {
		scopes.Get().AllowDrop(path, directory, directory)
	}
	return err
}

// saveCommand is save.
func (d *Dialog) saveCommand(window *tauri.Window, options SaveDialogOptions) (any, error) {
	dialog := fileDialog(windowHandle(window), options.Title, options.DefaultPath, options.CanCreateDirectories, options.Filters)
	path, err := blocking(d, func() rfd.DialogFutureType[*string] { return d.save(dialog) })
	if err != nil || path == nil {
		return nil, err
	}
	return paths.Simplified(*path), d.allow(*path, false, false)
}

// MessageDialogBuilder::show returns whether the positive button was
// pressed. A custom response carries the actual label, including "".
func accepted(result rfd.MessageDialogResult, buttons rfd.MessageButtons) bool {
	switch result.Kind {
	case rfd.ResultYes, rfd.ResultOk:
		return true
	case rfd.ResultCustom:
		switch buttons.Kind {
		case rfd.OkCustom, rfd.OkCancelCustom, rfd.YesNoCancelCustom:
			return result.Label == buttons.Labels[0]
		}
		return result.Label == "Ok"
	}
	return false
}

// messageButtons decodes the keys in the order used by the Rust command.
// A false result leaves the argument rejection in the invoke resolver.
func (api dialogAPI) messageButtons(cmd string, arg func(string, any) bool) (rfd.MessageButtons, bool) {
	var positive, negative *string
	if cmd == "message" {
		if api.questions && !arg("okButtonLabel", &positive) {
			return rfd.MessageButtons{}, false
		}
		var buttons *MessageDialogButtons
		if !api.booleanMessage && !arg("buttons", &buttons) {
			return rfd.MessageButtons{}, false
		}
		if buttons != nil {
			return rfd.MessageButtons(*buttons), true
		}
		if positive != nil {
			return rfd.ButtonOkCustom(*positive), true
		}
		return rfd.MessageButtons{Kind: rfd.Ok}, true
	}
	first, second := "okButtonLabel", "cancelButtonLabel"
	yes, no, kind := "Ok", "Cancel", rfd.OkCancel
	if cmd == "ask" && !api.askUsesOK {
		first, second = "yesButtonLabel", "noButtonLabel"
		yes, no, kind = "Yes", "No", rfd.YesNo
	}
	if !arg(first, &positive) || !arg(second, &negative) {
		return rfd.MessageButtons{}, false
	}
	if positive == nil && negative == nil {
		return rfd.MessageButtons{Kind: kind}, true
	}
	if positive != nil {
		yes = *positive
	}
	if negative != nil {
		no = *negative
	}
	return rfd.ButtonOkCancelCustom(yes, no), true
}

func (d *Dialog) messageCommand(window *tauri.Window, title *string, message string, kind *MessageDialogKind, buttons rfd.MessageButtons, boolean bool) (any, error) {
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
	result, err := d.showMessageDialog(dialog, buttons)
	if boolean {
		return accepted(result, buttons), err
	}
	return messageDialogResult(result), err
}

// extendAPI mirrors the command list of each dialog release.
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
	case "message", "ask", "confirm":
		if cmd != "message" && !d.api.questions {
			return false
		}
		run = func(window *tauri.Window, arg func(string, any) bool) (any, error) {
			var title *string
			var message string
			var kind *MessageDialogKind
			if !arg("title", &title) || !arg("message", &message) || !arg("kind", &kind) {
				return nil, nil
			}
			buttons, valid := d.api.messageButtons(cmd, arg)
			if !valid {
				return nil, nil
			}
			return d.messageCommand(window, title, message, kind, buttons, cmd != "message" || d.api.booleanMessage)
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
