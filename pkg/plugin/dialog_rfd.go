//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package plugin

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/pkg/ipc"
)

// desktopDialogBackend shows dialogs with the port of rfd when the port owns the application, as children of the
// window that asked, and with those of the default runtime otherwise.
type desktopDialogBackend struct{ native desktopDialogs }

// desktopDialogs is what every desktop has.
type desktopDialogs interface {
	DialogBackend
	AlertDialogBackend
	ButtonsDialogBackend
}

func portDialogs(native desktopDialogs) DialogBackend { return &desktopDialogBackend{native} }

// showDialog runs show on the owner thread with the window that asked, and waits for the answer outside of it.
func showDialog[T any](ctx context.Context, svc desktopowner.Dialog, show func(parent *rfd.RawWindowHandle) rfd.DialogFutureType[T]) (T, error) {
	var answer rfd.DialogFutureType[T]
	if err := svc.Call(func() {
		answer = show(rfdParent(svc.Parent(ipc.WindowLabelFromContext(ctx))))
	}); err != nil {
		var none T
		return none, err
	}
	return answer(), nil
}

func (b *desktopDialogBackend) Open(ctx context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	svc := desktopowner.DialogService()
	if svc == nil {
		return b.native.Open(ctx, opts)
	}
	pick := rfd.AsyncFileDialog.PickFiles
	switch {
	case opts.Directory && opts.Multiple:
		pick = rfd.AsyncFileDialog.PickFolders
	case opts.Directory:
		pick = onePath(rfd.AsyncFileDialog.PickFolder)
	case !opts.Multiple:
		pick = onePath(rfd.AsyncFileDialog.PickFile)
	}
	paths, err := showDialog(ctx, svc, func(parent *rfd.RawWindowHandle) rfd.DialogFutureType[[]string] {
		return pick(rfdFileDialog(parent, opts.Title, opts.DefaultPath, opts.CanCreateDirectories, opts.Filters))
	})
	return paths, len(paths) > 0, err
}

func (b *desktopDialogBackend) Save(ctx context.Context, opts SaveDialogOptions) (string, bool, error) {
	svc := desktopowner.DialogService()
	if svc == nil {
		return b.native.Save(ctx, opts)
	}
	path, err := showDialog(ctx, svc, func(parent *rfd.RawWindowHandle) rfd.DialogFutureType[*string] {
		return rfdFileDialog(parent, opts.Title, opts.DefaultPath, opts.CanCreateDirectories, opts.Filters).SaveFile()
	})
	if err != nil || path == nil {
		return "", false, err
	}
	return *path, true, nil
}

func (b *desktopDialogBackend) Ask(ctx context.Context, opts AskDialogOptions) (bool, error) {
	svc := desktopowner.DialogService()
	if svc == nil {
		return b.native.Ask(ctx, opts)
	}
	dialog, labels := rfdAskDialog(opts)
	answer, err := showDialog(ctx, svc, func(parent *rfd.RawWindowHandle) rfd.DialogFutureType[rfd.MessageDialogResult] {
		return withParent(dialog, parent).Show()
	})
	return err == nil && dialogLabel(answer, dialogButtons(labels)) == labels[0], err
}

func (b *desktopDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	if desktopowner.DialogService() == nil {
		return b.native.Message(ctx, opts)
	}
	_, err := b.MessageWithButtons(ctx, opts)
	return err
}

func (b *desktopDialogBackend) MessageWithButtons(ctx context.Context, opts MessageDialogOptions) (string, error) {
	svc := desktopowner.DialogService()
	if svc == nil {
		return b.native.MessageWithButtons(ctx, opts)
	}
	buttons := dialogButtons(opts.ResolveButtons())
	answer, err := showDialog(ctx, svc, func(parent *rfd.RawWindowHandle) rfd.DialogFutureType[rfd.MessageDialogResult] {
		return withParent(rfdMessageDialog(opts.Title, opts.Message, opts.Kind, buttons), parent).Show()
	})
	if err != nil {
		return "", err
	}
	return dialogLabel(answer, buttons), nil
}

// onePath makes a dialog for one path answer like one for several.
func onePath(pick func(rfd.AsyncFileDialog) rfd.DialogFutureType[*string]) func(rfd.AsyncFileDialog) rfd.DialogFutureType[[]string] {
	return func(d rfd.AsyncFileDialog) rfd.DialogFutureType[[]string] {
		answer := pick(d)
		return func() []string {
			if path := answer(); path != nil {
				return []string{*path}
			}
			return nil
		}
	}
}

func rfdFileDialog(parent *rfd.RawWindowHandle, title, defaultPath string, canCreateDirectories *bool, filters []FileFilter) rfd.AsyncFileDialog {
	d := rfd.NewAsyncFileDialog().SetCanCreateDirectories(canCreateDirectories == nil || *canCreateDirectories)
	if parent != nil {
		d = d.SetParent(*parent)
	}
	if title != "" {
		d = d.SetTitle(title)
	}
	if defaultPath != "" {
		// As set_default_path of the dialog plugin: a directory that exists, or a directory and a name.
		defaultPath = filepath.Clean(defaultPath)
		dir, name := filepath.Split(defaultPath)
		if info, err := os.Stat(defaultPath); name == "" || err == nil && info.IsDir() {
			d = d.SetDirectory(defaultPath)
		} else {
			if dir != "" {
				d = d.SetDirectory(filepath.Clean(dir))
			}
			d = d.SetFileName(name)
		}
	}
	for _, f := range filters {
		var extensions []string
		for _, ext := range f.Extensions {
			ext = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(ext), "*."), ".")
			// AppKit takes no pattern: a panel shows every file if nobody names a type.
			if ext != "" && (ext != "*" || runtime.GOOS != "darwin") {
				extensions = append(extensions, ext)
			}
		}
		if len(extensions) > 0 {
			d = d.AddFilter(f.Name, extensions)
		}
	}
	return d
}

// dialogButtons picks the buttons of the system where the labels are its own, so that they are in its language.
func dialogButtons(labels []string) rfd.MessageButtons {
	for _, preset := range []struct {
		labels []string
		kind   rfd.ButtonsKind
	}{
		{[]string{"Ok"}, rfd.Ok},
		{[]string{"Ok", "Cancel"}, rfd.OkCancel},
		{[]string{"Yes", "No"}, rfd.YesNo},
		{[]string{"Yes", "No", "Cancel"}, rfd.YesNoCancel},
	} {
		if slices.Equal(labels, preset.labels) {
			return rfd.MessageButtons{Kind: preset.kind}
		}
	}
	switch len(labels) {
	case 0:
		return rfd.MessageButtons{Kind: rfd.Ok}
	case 1:
		return rfd.ButtonOkCustom(labels[0])
	case 2:
		return rfd.ButtonOkCancelCustom(labels[0], labels[1])
	default:
		return rfd.ButtonYesNoCancelCustom(labels[0], labels[1], labels[2])
	}
}

// dialogLabel is the label of the button that was pressed. GTK, and Windows without version 6 of its controls,
// say which button it was, not what is on it.
func dialogLabel(answer rfd.MessageDialogResult, buttons rfd.MessageButtons) string {
	labels := buttons.Labels
	switch {
	case answer.Kind == rfd.ResultCustom:
		return answer.Label
	case answer.Kind == rfd.ResultOk && (buttons.Kind == rfd.OkCustom || buttons.Kind == rfd.OkCancelCustom),
		answer.Kind == rfd.ResultYes && buttons.Kind == rfd.YesNoCancelCustom:
		return labels[0]
	case answer.Kind == rfd.ResultCancel && buttons.Kind == rfd.OkCancelCustom,
		answer.Kind == rfd.ResultNo && buttons.Kind == rfd.YesNoCancelCustom:
		return labels[1]
	case answer.Kind == rfd.ResultCancel && buttons.Kind == rfd.YesNoCancelCustom:
		return labels[2]
	default:
		return answer.String()
	}
}

func rfdMessageDialog(title, message, kind string, buttons rfd.MessageButtons) rfd.AsyncMessageDialog {
	if title == "" {
		if runtime.GOOS == "windows" {
			title = "Notice"
		} else { // where the title is the first line in the dialog
			title, message = message, ""
		}
	}
	level := rfd.Info
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "warning":
		level = rfd.Warning
	case "error", "critical":
		level = rfd.Error
	}
	return rfd.NewAsyncMessageDialog().SetTitle(title).SetDescription(message).SetLevel(level).SetButtons(buttons)
}

// rfdAskDialog also returns the labels, that of yes first.
func rfdAskDialog(opts AskDialogOptions) (rfd.AsyncMessageDialog, []string) {
	if opts.Title == "" && runtime.GOOS == "windows" {
		opts.Title = "Confirm"
	}
	labels := []string{"Ok", "Cancel"}
	for i, label := range []string{opts.OKLabel, opts.CancelLabel} {
		if label = strings.TrimSpace(label); label != "" {
			labels[i] = label
		}
	}
	return rfdMessageDialog(opts.Title, opts.Message, opts.Kind, dialogButtons(labels)), labels
}

func withParent(d rfd.AsyncMessageDialog, parent *rfd.RawWindowHandle) rfd.AsyncMessageDialog {
	if parent == nil {
		return d
	}
	return d.SetParent(*parent)
}
