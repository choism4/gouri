//go:build windows

package plugin

import (
	"context"

	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

type windowsDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return portDialogs(&windowsDialogBackend{})
}

func (b *windowsDialogBackend) Open(_ context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	filters := make([]winrt.DialogFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, winrt.DialogFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return winrt.OpenFileDialog(winrt.DialogOwnerWindow(), winrt.OpenDialogOptions{
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		Directory:   opts.Directory,
		Multiple:    opts.Multiple,
		Filters:     filters,
	})
}

func (b *windowsDialogBackend) Save(_ context.Context, opts SaveDialogOptions) (string, bool, error) {
	filters := make([]winrt.DialogFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, winrt.DialogFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return winrt.SaveFileDialog(winrt.DialogOwnerWindow(), winrt.SaveDialogOptions{
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		Filters:     filters,
	})
}

func (b *windowsDialogBackend) Ask(_ context.Context, opts AskDialogOptions) (bool, error) {
	return winrt.AskDialog(winrt.DialogOwnerWindow(), winrt.AskDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	})
}

func (b *windowsDialogBackend) Message(_ context.Context, opts MessageDialogOptions) error {
	return winrt.MessageDialog(winrt.DialogOwnerWindow(), winrt.MessageDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	})
}

// MessageWithButtons shows the buttons of a message box. Those have the words of the system, not labels of their
// own, but each answers with its label.
func (b *windowsDialogBackend) MessageWithButtons(_ context.Context, opts MessageDialogOptions) (string, error) {
	return winrt.MessageDialogWithButtons(winrt.DialogOwnerWindow(), winrt.MessageDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	}, opts.ResolveButtons())
}
