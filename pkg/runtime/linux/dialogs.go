//go:build linux && !android

package linux

import (
	"context"

	"github.com/choism4/gouri/internal/desktopdialog"
)

type (
	// FileFilter is a named group of file extensions.
	FileFilter = desktopdialog.FileFilter
	// OpenDialogOptions are the options of OpenFileDialog.
	OpenDialogOptions = desktopdialog.OpenDialogOptions
	// SaveDialogOptions are the options of SaveFileDialog.
	SaveDialogOptions = desktopdialog.SaveDialogOptions
	// AskDialogOptions are the options of AskDialog.
	AskDialogOptions = desktopdialog.AskDialogOptions
	// MessageDialogOptions are the options of MessageDialog.
	MessageDialogOptions = desktopdialog.MessageDialogOptions
)

// OpenFileDialog lets the user choose files or directories. ok is false if the user did not. The dialog belongs to the
// window that ctx names, see ipc.WithWindowLabel, or to the one with the focus; the second argument has no effect.
func OpenFileDialog(ctx context.Context, _ uintptr, opts OpenDialogOptions) (paths []string, ok bool, err error) {
	return desktopdialog.Open(ctx, opts)
}

// SaveFileDialog lets the user choose where to save a file. ok is false if the user did not. See OpenFileDialog for
// the window.
func SaveFileDialog(ctx context.Context, _ uintptr, opts SaveDialogOptions) (path string, ok bool, err error) {
	return desktopdialog.Save(ctx, opts)
}

// AskDialog asks a question with two answers.
func AskDialog(ctx context.Context, opts AskDialogOptions) (bool, error) {
	return desktopdialog.Ask(ctx, opts)
}

// MessageDialog shows a message.
func MessageDialog(ctx context.Context, opts MessageDialogOptions) error {
	return desktopdialog.Message(ctx, opts)
}
