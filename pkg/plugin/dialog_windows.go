//go:build windows

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/port/rfd"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

type windowsDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &desktopDialogBackend{native: &windowsDialogBackend{}}
}

func rfdParent(window uintptr) *rfd.RawWindowHandle {
	if window == 0 {
		window = winrt.DialogOwnerWindow()
	}
	return &rfd.RawWindowHandle{HWND: window}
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

// The default runtime shows messages with rfd too: a message box has no button with a label of its own.

func (b *windowsDialogBackend) Ask(_ context.Context, opts AskDialogOptions) (bool, error) {
	dialog, labels := rfdAskDialog(opts)
	answer := withParent(dialog, rfdParent(0)).Show()()
	return dialogLabel(answer, dialogButtons(labels)) == labels[0], nil
}

func (b *windowsDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	_, err := b.MessageWithButtons(ctx, opts)
	return err
}

func (b *windowsDialogBackend) MessageWithButtons(_ context.Context, opts MessageDialogOptions) (string, error) {
	buttons := dialogButtons(opts.ResolveButtons())
	answer := withParent(rfdMessageDialog(opts.Title, opts.Message, opts.Kind, buttons), rfdParent(0)).Show()()
	return dialogLabel(answer, buttons), nil
}
