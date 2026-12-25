//go:build linux && !android

package plugin

import (
	"context"

	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

type linuxDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return portDialogs(&linuxDialogBackend{})
}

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

// MessageWithButtons shows two buttons as a question. A dialog of the default runtime has no third button: with
// three labels it still shows one, which answers with the first label.
func (b *linuxDialogBackend) MessageWithButtons(ctx context.Context, opts MessageDialogOptions) (string, error) {
	labels := opts.ResolveButtons()
	if len(labels) == 2 {
		yes, err := b.Ask(ctx, AskDialogOptions{
			Message: opts.Message, Title: opts.Title, Kind: opts.Kind, OKLabel: labels[0], CancelLabel: labels[1],
		})
		if err != nil || yes {
			return labels[0], err
		}
		return labels[1], nil
	}
	if err := b.Message(ctx, opts); err != nil {
		return "", err
	}
	if len(labels) == 0 {
		return "Ok", nil
	}
	return labels[0], nil
}
