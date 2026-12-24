//go:build linux && !android

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/port/rfd"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

type linuxDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &desktopDialogBackend{native: &linuxDialogBackend{}}
}

// rfdParent is nothing: rfd has no use for a window with GTK.
func rfdParent(uintptr) *rfd.RawWindowHandle { return nil }

func (b *linuxDialogBackend) Open(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	filters := make([]linuxrt.FileFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, linuxrt.FileFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return linuxrt.OpenFileDialog(ctx, 0, linuxrt.OpenDialogOptions{
		Title:                opts.Title,
		DefaultPath:          opts.DefaultPath,
		Directory:            opts.Directory,
		Multiple:             opts.Multiple,
		Recursive:            opts.Recursive,
		CanCreateDirectories: opts.CanCreateDirectories,
		Filters:              filters,
	})
}

func (b *linuxDialogBackend) Save(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	filters := make([]linuxrt.FileFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, linuxrt.FileFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	return linuxrt.SaveFileDialog(ctx, 0, linuxrt.SaveDialogOptions{
		Title:                opts.Title,
		DefaultPath:          opts.DefaultPath,
		CanCreateDirectories: opts.CanCreateDirectories,
		Filters:              filters,
	})
}

func (b *linuxDialogBackend) Ask(ctx context.Context, opts AskDialogOptions) (bool, error) {
	return linuxrt.AskDialog(ctx, linuxrt.AskDialogOptions{
		Message:     opts.Message,
		Title:       opts.Title,
		Kind:        opts.Kind,
		OKLabel:     opts.OKLabel,
		CancelLabel: opts.CancelLabel,
	})
}

func (b *linuxDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	return linuxrt.MessageDialog(ctx, linuxrt.MessageDialogOptions{
		Message: opts.Message,
		Title:   opts.Title,
		Kind:    opts.Kind,
		OKLabel: opts.OKLabel,
	})
}

// MessageWithButtons asks rfd, as a dialog of the default runtime has one button.
func (b *linuxDialogBackend) MessageWithButtons(_ context.Context, opts MessageDialogOptions) (string, error) {
	buttons := dialogButtons(opts.ResolveButtons())
	return dialogLabel(rfdMessageDialog(opts.Title, opts.Message, opts.Kind, buttons).Show()(), buttons), nil
}
