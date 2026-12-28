// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-dialog 2.8.4, src/desktop.rs, with the builders of src/lib.rs that lead to it.

package tauriplugindialog

import (
	"runtime"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/tauri"
)

// Dialog is desktop::Dialog. The functions of rfd are fields for the tests.
type Dialog struct {
	app *tauri.AppHandle
	api dialogAPI

	onMain  func(func()) error
	message func(rfd.AsyncMessageDialog) rfd.DialogFutureType[rfd.MessageDialogResult]
	open    func(d rfd.AsyncFileDialog, directory, multiple bool) rfd.DialogFutureType[[]string]
	save    func(rfd.AsyncFileDialog) rfd.DialogFutureType[*string]
}

func newDialog(app *tauri.AppHandle) *Dialog {
	return &Dialog{app: app, api: apiForVersion(app.PluginVersion("dialog")), onMain: app.RunOnMainThread, message: rfd.AsyncMessageDialog.Show, open: pick, save: rfd.AsyncFileDialog.SaveFile}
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

// blocking is run_on_main_thread of the five functions that show a dialog, and blocking_fn around them: show
// makes the dialog on the main thread, and the answer is waited for on another one, which is this. Upstream
// panics in the command if the event loop is gone; here that is an error.
func blocking[T any](d *Dialog, show func() rfd.DialogFutureType[T]) (T, error) {
	future := make(chan rfd.DialogFutureType[T], 1)
	if err := d.onMain(func() { future <- show() }); err != nil {
		var none T
		return none, err
	}
	return (<-future)(), nil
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

// showMessageDialog is show_message_dialog.
func (d *Dialog) showMessageDialog(dialog rfd.AsyncMessageDialog, buttons rfd.MessageButtons) (rfd.MessageDialogResult, error) {
	result, err := blocking(d, func() rfd.DialogFutureType[rfd.MessageDialogResult] { return d.message(dialog.SetButtons(buttons)) })
	if err != nil {
		return result, err
	}
	// on Linux rfd does not return rfd::MessageDialogResult::Custom, so we must map manually
	custom := func(i int) (rfd.MessageDialogResult, error) {
		return rfd.MessageDialogResult{Kind: rfd.ResultCustom, Label: buttons.Labels[i]}, nil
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
	return result, nil
}
