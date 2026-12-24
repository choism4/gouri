//go:build linux

package plugin

import (
	"context"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/ipc"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

type linuxDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &linuxDialogBackend{}
}

func runLinuxDialog(ctx context.Context, fn func(parent uintptr)) error {
	svc := desktopowner.DialogService()
	if svc == nil {
		fn(0)
		return nil
	}
	label := ipc.WindowLabelFromContext(ctx)
	return svc.Call(func() {
		fn(svc.Parent(label))
	})
}

func (b *linuxDialogBackend) Open(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	filters := make([]linuxrt.FileFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, linuxrt.FileFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	var (
		paths []string
		ok    bool
		err   error
	)
	if callErr := runLinuxDialog(ctx, func(parent uintptr) {
		paths, ok, err = linuxrt.OpenFileDialog(ctx, parent, linuxrt.OpenDialogOptions{
			Title:                opts.Title,
			DefaultPath:          opts.DefaultPath,
			Directory:            opts.Directory,
			Multiple:             opts.Multiple,
			Recursive:            opts.Recursive,
			CanCreateDirectories: opts.CanCreateDirectories,
			Filters:              filters,
		})
	}); callErr != nil {
		return nil, false, callErr
	}
	return paths, ok, err
}

func (b *linuxDialogBackend) Save(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	filters := make([]linuxrt.FileFilter, 0, len(opts.Filters))
	for _, f := range opts.Filters {
		filters = append(filters, linuxrt.FileFilter{
			Name:       f.Name,
			Extensions: f.Extensions,
		})
	}
	var (
		path string
		ok   bool
		err  error
	)
	if callErr := runLinuxDialog(ctx, func(parent uintptr) {
		path, ok, err = linuxrt.SaveFileDialog(ctx, parent, linuxrt.SaveDialogOptions{
			Title:                opts.Title,
			DefaultPath:          opts.DefaultPath,
			CanCreateDirectories: opts.CanCreateDirectories,
			Filters:              filters,
		})
	}); callErr != nil {
		return "", false, callErr
	}
	return path, ok, err
}

func (b *linuxDialogBackend) Ask(ctx context.Context, opts AskDialogOptions) (bool, error) {
	var (
		yes bool
		err error
	)
	if callErr := runLinuxDialog(ctx, func(uintptr) {
		yes, err = linuxrt.AskDialog(ctx, linuxrt.AskDialogOptions{
			Message:     opts.Message,
			Title:       opts.Title,
			Kind:        opts.Kind,
			OKLabel:     opts.OKLabel,
			CancelLabel: opts.CancelLabel,
		})
	}); callErr != nil {
		return false, callErr
	}
	return yes, err
}

func (b *linuxDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	var err error
	if callErr := runLinuxDialog(ctx, func(uintptr) {
		err = linuxrt.MessageDialog(ctx, linuxrt.MessageDialogOptions{
			Message: opts.Message,
			Title:   opts.Title,
			Kind:    opts.Kind,
			OKLabel: opts.OKLabel,
		})
	}); callErr != nil {
		return callErr
	}
	return err
}
