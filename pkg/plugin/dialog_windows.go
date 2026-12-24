//go:build windows

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/ipc"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

type windowsDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &windowsDialogBackend{}
}

func windowsDialogOwner(ctx context.Context) uintptr {
	if svc := desktopowner.DialogService(); svc != nil {
		if parent := svc.Parent(ipc.WindowLabelFromContext(ctx)); parent != 0 {
			return parent
		}
	}
	return winrt.DialogOwnerWindow()
}

func (b *windowsDialogBackend) Open(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	filters := make([]winrt.DialogFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, winrt.DialogFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return winrt.OpenFileDialog(windowsDialogOwner(ctx), winrt.OpenDialogOptions{
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		Directory:   opts.Directory,
		Multiple:    opts.Multiple,
		Filters:     filters,
	})
}

func (b *windowsDialogBackend) Save(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	filters := make([]winrt.DialogFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, winrt.DialogFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return winrt.SaveFileDialog(windowsDialogOwner(ctx), winrt.SaveDialogOptions{
		Title:       opts.Title,
		DefaultPath: opts.DefaultPath,
		Filters:     filters,
	})
}

func (b *windowsDialogBackend) Ask(ctx context.Context, opts AskDialogOptions) (bool, error) {
	return winrt.AskDialog(windowsDialogOwner(ctx), winrt.AskDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	})
}

func (b *windowsDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	return winrt.MessageDialog(windowsDialogOwner(ctx), winrt.MessageDialogOptions{
		Title:   opts.Title,
		Message: opts.Message,
		Kind:    opts.Kind,
	})
}
