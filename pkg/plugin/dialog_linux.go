//go:build !android

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/desktopdialog"
)

func newDefaultDialogBackend() DialogBackend { return &desktopDialogBackend{linuxDialogs{}} }

// linuxDialogs always asks the application: a dialog of GTK needs its event loop.
type linuxDialogs struct{}

func (linuxDialogs) Open(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	return desktopdialog.Open(ctx, opts)
}
func (linuxDialogs) Save(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	return desktopdialog.Save(ctx, opts)
}
func (linuxDialogs) Ask(ctx context.Context, opts AskDialogOptions) (bool, error) {
	return desktopdialog.Ask(ctx, opts)
}
func (linuxDialogs) Message(ctx context.Context, opts MessageDialogOptions) error {
	return desktopdialog.Message(ctx, opts)
}
func (linuxDialogs) MessageWithButtons(ctx context.Context, opts MessageDialogOptions) (string, error) {
	return desktopdialog.MessageWithButtons(ctx, opts)
}
