//go:build linux && (!android || !gouri_port)

package linux

import (
	"context"
	"fmt"
	"strings"
	"unsafe"
)

// OpenFileDialog presents a native GTK3 open file/directory chooser dialog
// on the GTK main thread via gtk_file_chooser_dialog_new.
func OpenFileDialog(ctx context.Context, parentWindow uintptr, opts OpenDialogOptions) ([]string, bool, error) {
	l, err := loadNativeLibs()
	if err != nil {
		return nil, false, err
	}
	if err := ensureGTKInitialized(l); err != nil {
		return nil, false, err
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, false, ctx.Err()
	}

	var (
		paths     []string
		confirmed bool
		dlgErr    error
	)

	DispatchMainSync(func() {
		title := strings.TrimSpace(opts.Title)
		action := gtkFileChooserActionOpen
		acceptLabel := "_Open"
		if opts.Directory {
			action = gtkFileChooserActionSelectFolder
			acceptLabel = "_Select"
			if title == "" {
				title = "Select Folder"
			}
		} else if title == "" {
			title = "Open File"
		}

		// Pass NULL for first_button_text (zero variadic args) and attach buttons via gtk_dialog_add_button.
		dialog := l.gtkFileChooserDialogNew(title, parentWindow, action, 0)
		if dialog == 0 {
			dlgErr = fmt.Errorf("linux: gtk_file_chooser_dialog_new returned nil")
			return
		}
		defer l.gtkWidgetDestroy(dialog)

		l.gtkDialogAddButton(dialog, "_Cancel", gtkResponseCancel)
		l.gtkDialogAddButton(dialog, acceptLabel, gtkResponseAccept)
		l.gtkDialogSetDefaultResponse(dialog, gtkResponseAccept)

		l.gtkFileChooserSetSelectMultiple(dialog, gbool(opts.Multiple))
		if opts.CanCreateDirectories != nil {
			l.gtkFileChooserSetCreateFolders(dialog, gbool(*opts.CanCreateDirectories))
		}
		if dir, _ := splitDialogDefaultPath(opts.DefaultPath, false); dir != "" {
			l.gtkFileChooserSetCurrentFolder(dialog, dir)
		}
		if !opts.Directory {
			applyGTKFileFilters(l, dialog, opts.Filters)
		}

		resp := l.gtkDialogRun(dialog)
		if resp != gtkResponseAccept && resp != gtkResponseOK {
			return
		}

		if opts.Multiple {
			list := l.gtkFileChooserGetFilenames(dialog)
			for node := list; node != nil; node = node.next {
				if node.data != nil {
					if p := cStringToGo(node.data); p != "" {
						paths = append(paths, p)
					}
					l.gFree(unsafe.Pointer(node.data))
				}
			}
			if list != nil {
				l.gSListFree(list)
			}
		} else {
			if cPath := l.gtkFileChooserGetFilename(dialog); cPath != nil {
				if p := cStringToGo(cPath); p != "" {
					paths = append(paths, p)
				}
				l.gFree(unsafe.Pointer(cPath))
			}
		}
		confirmed = len(paths) > 0
	})

	if dlgErr != nil {
		return nil, false, dlgErr
	}
	return paths, confirmed, nil
}

// SaveFileDialog presents a native GTK3 save-file chooser dialog on the GTK
// main thread via gtk_file_chooser_dialog_new.
func SaveFileDialog(ctx context.Context, parentWindow uintptr, opts SaveDialogOptions) (string, bool, error) {
	l, err := loadNativeLibs()
	if err != nil {
		return "", false, err
	}
	if err := ensureGTKInitialized(l); err != nil {
		return "", false, err
	}
	if ctx != nil && ctx.Err() != nil {
		return "", false, ctx.Err()
	}

	var (
		selected  string
		confirmed bool
		dlgErr    error
	)

	DispatchMainSync(func() {
		title := strings.TrimSpace(opts.Title)
		if title == "" {
			title = "Save File"
		}

		dialog := l.gtkFileChooserDialogNew(title, parentWindow, gtkFileChooserActionSave, 0)
		if dialog == 0 {
			dlgErr = fmt.Errorf("linux: gtk_file_chooser_dialog_new returned nil")
			return
		}
		defer l.gtkWidgetDestroy(dialog)

		l.gtkDialogAddButton(dialog, "_Cancel", gtkResponseCancel)
		l.gtkDialogAddButton(dialog, "_Save", gtkResponseAccept)
		l.gtkDialogSetDefaultResponse(dialog, gtkResponseAccept)
		l.gtkFileChooserSetDoOverwriteConfirm(dialog, 1)

		if opts.CanCreateDirectories != nil {
			l.gtkFileChooserSetCreateFolders(dialog, gbool(*opts.CanCreateDirectories))
		}
		dir, fileName := splitDialogDefaultPath(opts.DefaultPath, true)
		if dir != "" {
			l.gtkFileChooserSetCurrentFolder(dialog, dir)
		}
		if fileName != "" {
			l.gtkFileChooserSetCurrentName(dialog, fileName)
		}
		applyGTKFileFilters(l, dialog, opts.Filters)

		resp := l.gtkDialogRun(dialog)
		if resp != gtkResponseAccept && resp != gtkResponseOK {
			return
		}
		if cPath := l.gtkFileChooserGetFilename(dialog); cPath != nil {
			selected = cStringToGo(cPath)
			l.gFree(unsafe.Pointer(cPath))
		}
		confirmed = selected != ""
	})

	if dlgErr != nil {
		return "", false, dlgErr
	}
	return selected, confirmed, nil
}

// AskDialog presents a native GTK3 confirmation dialog with OK/Cancel buttons.
func AskDialog(ctx context.Context, opts AskDialogOptions) (bool, error) {
	l, err := loadNativeLibs()
	if err != nil {
		return false, err
	}
	if err := ensureGTKInitialized(l); err != nil {
		return false, err
	}
	if ctx != nil && ctx.Err() != nil {
		return false, ctx.Err()
	}

	okLabel := strings.TrimSpace(opts.OKLabel)
	if okLabel == "" {
		okLabel = "OK"
	}
	cancelLabel := strings.TrimSpace(opts.CancelLabel)
	if cancelLabel == "" {
		cancelLabel = "Cancel"
	}

	var confirmed bool
	var dlgErr error
	DispatchMainSync(func() {
		dialog := l.gtkDialogNew()
		if dialog == 0 {
			dlgErr = fmt.Errorf("linux: gtk_dialog_new returned nil")
			return
		}
		defer l.gtkWidgetDestroy(dialog)

		if title := strings.TrimSpace(opts.Title); title != "" {
			l.gtkWindowSetTitle(dialog, title)
		}
		if content := l.gtkDialogGetContentArea(dialog); content != 0 {
			lbl := l.gtkLabelNew(opts.Message)
			if lbl != 0 {
				applyDialogLabelMargins(l, lbl)
				l.gtkContainerAdd(content, lbl)
				l.gtkWidgetShow(lbl)
			}
		}
		l.gtkDialogAddButton(dialog, cancelLabel, gtkResponseCancel)
		l.gtkDialogAddButton(dialog, okLabel, gtkResponseOK)
		l.gtkDialogSetDefaultResponse(dialog, gtkResponseOK)

		resp := l.gtkDialogRun(dialog)
		confirmed = resp == gtkResponseOK || resp == gtkResponseAccept
	})
	return confirmed, dlgErr
}

// MessageDialog presents a native GTK3 informational/alert dialog with an OK button.
func MessageDialog(ctx context.Context, opts MessageDialogOptions) error {
	l, err := loadNativeLibs()
	if err != nil {
		return err
	}
	if err := ensureGTKInitialized(l); err != nil {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}

	okLabel := strings.TrimSpace(opts.OKLabel)
	if okLabel == "" {
		okLabel = "OK"
	}

	var dlgErr error
	DispatchMainSync(func() {
		dialog := l.gtkDialogNew()
		if dialog == 0 {
			dlgErr = fmt.Errorf("linux: gtk_dialog_new returned nil")
			return
		}
		defer l.gtkWidgetDestroy(dialog)

		if title := strings.TrimSpace(opts.Title); title != "" {
			l.gtkWindowSetTitle(dialog, title)
		}
		if content := l.gtkDialogGetContentArea(dialog); content != 0 {
			lbl := l.gtkLabelNew(opts.Message)
			if lbl != 0 {
				applyDialogLabelMargins(l, lbl)
				l.gtkContainerAdd(content, lbl)
				l.gtkWidgetShow(lbl)
			}
		}
		l.gtkDialogAddButton(dialog, okLabel, gtkResponseOK)
		l.gtkDialogSetDefaultResponse(dialog, gtkResponseOK)
		_ = l.gtkDialogRun(dialog)
	})
	return dlgErr
}

func applyGTKFileFilters(l *nativeLibs, dialog uintptr, filters []FileFilter) {
	for _, f := range filters {
		patterns := normalizeFilterPatterns(f.Extensions)
		if len(patterns) == 0 {
			continue
		}
		gf := l.gtkFileFilterNew()
		if gf == 0 {
			continue
		}
		if name := strings.TrimSpace(f.Name); name != "" {
			l.gtkFileFilterSetName(gf, name)
		}
		for _, pat := range patterns {
			l.gtkFileFilterAddPattern(gf, pat)
		}
		l.gtkFileChooserAddFilter(dialog, gf)
	}
}

func applyDialogLabelMargins(l *nativeLibs, lbl uintptr) {
	if l.gtkWidgetSetMarginTop != nil {
		l.gtkWidgetSetMarginTop(lbl, 16)
	}
	if l.gtkWidgetSetMarginBottom != nil {
		l.gtkWidgetSetMarginBottom(lbl, 16)
	}
	if l.gtkWidgetSetMarginStart != nil {
		l.gtkWidgetSetMarginStart(lbl, 20)
	}
	if l.gtkWidgetSetMarginEnd != nil {
		l.gtkWidgetSetMarginEnd(lbl, 20)
	}
}
