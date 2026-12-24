//go:build (darwin && !ios) || windows || (linux && !android)

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/desktopdialog"
)

// desktopDialogBackend shows the dialogs of the application, as children of the window that asked. The plugin also
// works in a program without an application: there it uses alone, which are plain dialogs of the system.
type desktopDialogBackend struct{ alone desktopDialogs }

// desktopDialogs is what every desktop has.
type desktopDialogs interface {
	DialogBackend
	AlertDialogBackend
	ButtonsDialogBackend
}

func (b *desktopDialogBackend) Open(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	if !desktopdialog.Available() {
		return b.alone.Open(ctx, opts)
	}
	return desktopdialog.Open(ctx, opts)
}

func (b *desktopDialogBackend) Save(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	if !desktopdialog.Available() {
		return b.alone.Save(ctx, opts)
	}
	return desktopdialog.Save(ctx, opts)
}

func (b *desktopDialogBackend) Ask(ctx context.Context, opts AskDialogOptions) (bool, error) {
	if !desktopdialog.Available() {
		return b.alone.Ask(ctx, opts)
	}
	return desktopdialog.Ask(ctx, opts)
}

func (b *desktopDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	if !desktopdialog.Available() {
		return b.alone.Message(ctx, opts)
	}
	return desktopdialog.Message(ctx, opts)
}

func (b *desktopDialogBackend) MessageWithButtons(ctx context.Context, opts MessageDialogOptions) (string, error) {
	if !desktopdialog.Available() {
		return b.alone.MessageWithButtons(ctx, opts)
	}
	return desktopdialog.MessageWithButtons(ctx, opts)
}
