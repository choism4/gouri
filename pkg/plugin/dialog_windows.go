//go:build windows

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/windialog"
)

type windowsDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &desktopDialogBackend{&windowsDialogBackend{}}
}

func (b *windowsDialogBackend) Open(_ context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	filters := make([]windialog.DialogFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, windialog.DialogFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return windialog.OpenFileDialog(windialog.DialogOwnerWindow(), windialog.OpenDialogOptions{
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		Directory:   opts.Directory,
		Multiple:    opts.Multiple,
		Filters:     filters,
	})
}

func (b *windowsDialogBackend) Save(_ context.Context, opts SaveDialogOptions) (string, bool, error) {
	filters := make([]windialog.DialogFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, windialog.DialogFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return windialog.SaveFileDialog(windialog.DialogOwnerWindow(), windialog.SaveDialogOptions{
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		Filters:     filters,
	})
}

func (b *windowsDialogBackend) Ask(_ context.Context, opts AskDialogOptions) (bool, error) {
	return windialog.AskDialog(windialog.DialogOwnerWindow(), windialog.AskDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	})
}

func (b *windowsDialogBackend) Message(_ context.Context, opts MessageDialogOptions) error {
	return windialog.MessageDialog(windialog.DialogOwnerWindow(), windialog.MessageDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	})
}

// MessageWithButtons shows the buttons of a message box. Those have the words of the system, not labels of their
// own, but each answers with its label.
func (b *windowsDialogBackend) MessageWithButtons(_ context.Context, opts MessageDialogOptions) (string, error) {
	return windialog.MessageDialogWithButtons(windialog.DialogOwnerWindow(), windialog.MessageDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	}, opts.ResolveButtons())
}
