// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/desktop.rs, with the builders of src/lib.rs that lead to it.

package tauriplugindialog

import (
	"errors"
	"runtime"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/tauri"
)

// Dialog is desktop::Dialog. The functions of rfd are fields for the tests.
type Dialog struct {
	app *tauri.AppHandle
	api dialogAPI

	onMain  func(work, lost func()) error
	message func(rfd.AsyncMessageDialog) rfd.DialogFutureType[rfd.MessageDialogResult]
	open    func(d rfd.AsyncFileDialog, directory, multiple bool) rfd.DialogFutureType[[]string]
	save    func(rfd.AsyncFileDialog) rfd.DialogFutureType[*string]
}

func newDialog(app *tauri.AppHandle) *Dialog {
	return &Dialog{app: app, api: apiForVersion(app.PluginVersion("dialog")), onMain: app.OnMainThread, message: rfd.AsyncMessageDialog.Show, open: pick, save: rfd.AsyncFileDialog.SaveFile}
}

// windowHandle is what HasWindowHandle gives the builders for a window. rfd reads none of it with GTK, but a
// message there is one with a parent too.
func windowHandle(w *tauri.Window) *rfd.RawWindowHandle {
	if w == nil {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		if view, err := w.NSView(); err == nil {
			return &rfd.RawWindowHandle{NSView: view}
		}
	case "windows":
		if hwnd, err := w.HWND(); err == nil {
			return &rfd.RawWindowHandle{HWND: hwnd}
		}
	default:
		return &rfd.RawWindowHandle{}
	}
	return nil
}

// The main thread opens the dialog and starts a worker to poll it. As in
// desktop.rs and blocking_fn!, the worker hands its answer to the command
// on an unbuffered channel. Focus notifications still come from the event
// loop independently of this handoff.
func blocking[T any](d *Dialog, show func() rfd.DialogFutureType[T]) (T, error) {
	type reply struct {
		value  T
		failed any
	}
	result := make(chan reply)
	stopped := make(chan struct{})
	defer close(stopped)
	err := d.onMain(func() {
		dialog := show()
		go func() {
			var r reply
			defer func() {
				// Pass a polling panic back to the IPC resolver's recovery point.
				r.failed = recover()
				select {
				case result <- r:
				case <-stopped:
				}
			}()
			r.value = dialog()
		}()
	}, func() { close(result) })
	if err != nil {
		var none T
		return none, err
	}
	r, ok := <-result
	if !ok {
		var none T
		return none, errors.New("the event loop ended before the dialog opened")
	}
	if r.failed != nil {
		panic(r.failed)
	}
	return r.value, nil
}

// pick is pick_file, pick_files, pick_folder and pick_folders.
func pick(d rfd.AsyncFileDialog, directory, multiple bool) rfd.DialogFutureType[[]string] {
	switch {
	case directory && multiple:
		return d.PickFolders()
	case multiple:
		return d.PickFiles()
	}
	one := rfd.AsyncFileDialog.PickFile
	if directory {
		one = rfd.AsyncFileDialog.PickFolder
	}
	answer := one(d)
	return func() []string {
		if path := answer(); path != nil {
			return []string{*path}
		}
		return nil
	}
}

// messageFuture corresponds to show_message_dialog. Translate the native
// result in the worker, before handing it to either kind of caller.
func (b MessageDialogBuilder) messageFuture() rfd.DialogFutureType[MessageDialogResult] {
	poll := b.dialog.message(b.spec.SetButtons(b.buttons))
	return func() MessageDialogResult { return MessageDialogResult(messageResult(poll(), b.buttons)) }
}

func messageResult(result rfd.MessageDialogResult, buttons rfd.MessageButtons) rfd.MessageDialogResult {
	// on Linux rfd does not return rfd::MessageDialogResult::Custom, so we must map manually
	custom := func(i int) rfd.MessageDialogResult {
		return rfd.MessageDialogResult{Kind: rfd.ResultCustom, Label: buttons.Labels[i]}
	}
	switch buttons.Kind {
	case rfd.OkCustom:
		if result.Kind == rfd.ResultOk {
			return custom(0)
		}
	case rfd.OkCancelCustom:
		switch result.Kind {
		case rfd.ResultOk:
			return custom(0)
		case rfd.ResultCancel:
			return custom(1)
		}
	case rfd.YesNoCancelCustom:
		switch result.Kind {
		case rfd.ResultYes:
			return custom(0)
		case rfd.ResultNo:
			return custom(1)
		case rfd.ResultCancel:
			return custom(2)
		}
	}
	return result
}
