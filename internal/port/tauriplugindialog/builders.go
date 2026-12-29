// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/lib.rs and src/desktop.rs.

package tauriplugindialog

import (
	"encoding/json"
	"errors"
	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/tauri"
)

// DialogParent accepts a Window or WebviewWindow from this application.
type DialogParent interface{ Label() string }

func (d *Dialog) parent(p DialogParent) (*rfd.RawWindowHandle, error) {
	var window *tauri.Window
	switch v := p.(type) {
	case *tauri.Window:
		window = v
	case interface{ AsRef() *tauri.Webview }:
		if w := v.AsRef(); w != nil && d.app.GetWebview(w.Label()) == w {
			window = w.Window()
		}
	}
	if window == nil || window.AppHandle() != d.app || d.app.GetWindow(window.Label()) != window {
		return nil, errors.New("dialog: expected a live parent window of this application")
	}
	return windowHandle(window), nil
}

// Open the native panel on the event loop. Poll its future and call the
// user on a worker so the main thread is free to handle the answer.
func async[T any](d *Dialog, show func() rfd.DialogFutureType[T], f func(T)) error {
	if f == nil {
		return errors.New("dialog: missing callback")
	}
	return d.onMain(func() {
		poll := show()
		go func() { f(poll()) }()
	}, func() {})
}

// MessageDialogResult retains the result variant in Go. As in the Rust
// plugin, serde returns only the selected label for a custom button.
type MessageDialogResult rfd.MessageDialogResult

func (r MessageDialogResult) String() string               { return messageDialogResult(rfd.MessageDialogResult(r)) }
func (r MessageDialogResult) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

// MessageDialogBuilder describes a native desktop message.
type MessageDialogBuilder struct {
	dialog  *Dialog
	spec    rfd.AsyncMessageDialog
	buttons rfd.MessageButtons
	err     error
}

// Message defaults to the application name, information level and an OK button.
func (d *Dialog) Message(text string) MessageDialogBuilder {
	return MessageDialogBuilder{dialog: d, spec: rfd.NewAsyncMessageDialog().SetTitle(d.app.PackageInfo().Name).SetDescription(text)}
}

func (b MessageDialogBuilder) Title(title string) MessageDialogBuilder {
	b.spec = b.spec.SetTitle(title)
	return b
}
func (b MessageDialogBuilder) Kind(kind MessageDialogKind) MessageDialogBuilder {
	b.spec = b.spec.SetLevel(rfd.MessageLevel(kind))
	return b
}
func (b MessageDialogBuilder) Buttons(buttons MessageDialogButtons) MessageDialogBuilder {
	b.buttons = rfd.MessageButtons(buttons)
	return b
}
func (b MessageDialogBuilder) Parent(p DialogParent) MessageDialogBuilder {
	parent, err := b.dialog.parent(p)
	b.err = err
	if parent != nil {
		b.spec = b.spec.SetParent(*parent)
	}
	return b
}

func (b MessageDialogBuilder) boolFuture() rfd.DialogFutureType[bool] {
	poll := b.messageFuture()
	return func() bool { return accepted(rfd.MessageDialogResult(poll()), b.buttons) }
}

// Show calls f with the answer. OK, Yes and the corresponding custom labels count as true.
func (b MessageDialogBuilder) Show(f func(bool)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.boolFuture, f)
}

// ShowWithResult reports the actual button, including its custom label.
func (b MessageDialogBuilder) ShowWithResult(f func(MessageDialogResult)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.messageFuture, f)
}

// BlockingShow is for async commands and other workers, outside the main thread.
func (b MessageDialogBuilder) BlockingShow() (bool, error) {
	if b.err != nil {
		return false, b.err
	}
	return blocking(b.dialog, b.boolFuture)
}

// BlockingShowWithResult waits on a worker for the button the user pressed.
func (b MessageDialogBuilder) BlockingShowWithResult() (MessageDialogResult, error) {
	if b.err != nil {
		return MessageDialogResult{}, b.err
	}
	return blocking(b.dialog, b.messageFuture)
}

// FileDialogBuilder opens native pickers. Cancellation produces nil. Only
// the corresponding frontend commands grant scope to selected paths.
type FileDialogBuilder struct {
	dialog *Dialog
	spec   rfd.AsyncFileDialog
	err    error
}

func (d *Dialog) File() FileDialogBuilder {
	return FileDialogBuilder{dialog: d, spec: rfd.NewAsyncFileDialog(false).SetCanCreateDirectories(true)}
}

func (b FileDialogBuilder) AddFilter(name string, extensions []string) FileDialogBuilder {
	b.spec = b.spec.AddFilter(name, extensions)
	return b
}
func (b FileDialogBuilder) SetDirectory(path string) FileDialogBuilder {
	b.spec = b.spec.SetDirectory(path)
	return b
}
func (b FileDialogBuilder) SetFileName(name string) FileDialogBuilder {
	b.spec = b.spec.SetFileName(name)
	return b
}
func (b FileDialogBuilder) SetTitle(title string) FileDialogBuilder {
	b.spec = b.spec.SetTitle(title)
	return b
}
func (b FileDialogBuilder) SetCanCreateDirectories(can bool) FileDialogBuilder {
	b.spec = b.spec.SetCanCreateDirectories(can)
	return b
}
func (b FileDialogBuilder) SetParent(p DialogParent) FileDialogBuilder {
	parent, err := b.dialog.parent(p)
	b.err = err
	if parent != nil {
		b.spec = b.spec.SetParent(*parent)
	}
	return b
}

func (b FileDialogBuilder) one(directory bool) rfd.DialogFutureType[*string] {
	poll := b.dialog.open(b.spec, directory, false)
	return func() *string {
		if paths := poll(); len(paths) > 0 {
			return &paths[0]
		}
		return nil
	}
}

func (b FileDialogBuilder) file() rfd.DialogFutureType[*string]   { return b.one(false) }
func (b FileDialogBuilder) folder() rfd.DialogFutureType[*string] { return b.one(true) }

// Multi-selection is Option<Vec<FilePath>>. A nil slice would turn into
// [] when used directly as a command result. The pointer preserves None.
func (b FileDialogBuilder) many(directory bool) rfd.DialogFutureType[*[]string] {
	poll := b.dialog.open(b.spec, directory, true)
	return func() *[]string {
		paths := poll()
		if paths == nil {
			return nil
		}
		return &paths
	}
}
func (b FileDialogBuilder) files() rfd.DialogFutureType[*[]string]   { return b.many(false) }
func (b FileDialogBuilder) folders() rfd.DialogFutureType[*[]string] { return b.many(true) }
func (b FileDialogBuilder) save() rfd.DialogFutureType[*string]      { return b.dialog.save(b.spec) }

func (b FileDialogBuilder) PickFile(f func(*string)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.file, f)
}
func (b FileDialogBuilder) BlockingPickFile() (*string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return blocking(b.dialog, b.file)
}

func (b FileDialogBuilder) PickFolder(f func(*string)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.folder, f)
}
func (b FileDialogBuilder) BlockingPickFolder() (*string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return blocking(b.dialog, b.folder)
}

func (b FileDialogBuilder) PickFiles(f func(*[]string)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.files, f)
}
func (b FileDialogBuilder) BlockingPickFiles() (*[]string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return blocking(b.dialog, b.files)
}

func (b FileDialogBuilder) PickFolders(f func(*[]string)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.folders, f)
}
func (b FileDialogBuilder) BlockingPickFolders() (*[]string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return blocking(b.dialog, b.folders)
}

func (b FileDialogBuilder) SaveFile(f func(*string)) error {
	if b.err != nil {
		return b.err
	}
	return async(b.dialog, b.save, f)
}
func (b FileDialogBuilder) BlockingSaveFile() (*string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return blocking(b.dialog, b.save)
}
