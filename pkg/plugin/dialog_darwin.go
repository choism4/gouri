//go:build darwin && !ios

package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/rfd"
	"github.com/choism4/gouri/internal/port/sys/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsModalResponseCancel = uintptr(0)
	nsModalResponseOK     = uintptr(1)

	nsAlertStyleWarning       = uintptr(0)
	nsAlertStyleInformational = uintptr(1)
	nsAlertStyleCritical      = uintptr(2)

	nsAlertFirstButtonReturn  = uintptr(1000)
	nsAlertSecondButtonReturn = uintptr(1001)
)

type darwinDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &desktopDialogBackend{native: &darwinDialogBackend{}}
}

// rfdParent names a window by a view in it, as raw-window-handle does.
func rfdParent(window uintptr) *rfd.RawWindowHandle {
	if window == 0 {
		return nil
	}
	return &rfd.RawWindowHandle{NSView: objc.SendUintptr(pureobjc.ID(window), objc.Sel("contentView"))}
}

func (b *darwinDialogBackend) Open(_ context.Context, opts OpenDialogOptions) ([]string, bool, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, false, codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	var (
		paths     []string
		confirmed bool
		panelErr  error
	)

	objc.DispatchMainSync(func() {
		panelCls := objc.Class("NSOpenPanel")
		if panelCls == 0 {
			panelErr = codedErr(ErrCodeInternal, "NSOpenPanel class unavailable")
			return
		}
		panel := pureobjc.ID(panelCls).Send(objc.Sel("openPanel"))
		if panel == 0 {
			panelErr = codedErr(ErrCodeInternal, "[NSOpenPanel openPanel] returned nil")
			return
		}

		panel.Send(objc.Sel("setCanChooseFiles:"), !opts.Directory)
		panel.Send(objc.Sel("setCanChooseDirectories:"), opts.Directory)
		panel.Send(objc.Sel("setAllowsMultipleSelection:"), opts.Multiple)

		configureSavePanel(panel, opts.Title, opts.DefaultPath, opts.CanCreateDirectories, opts.Filters, false)

		if objc.SendUintptr(panel, objc.Sel("runModal")) != nsModalResponseOK {
			return
		}

		urls := panel.Send(objc.Sel("URLs"))
		if urls == 0 {
			return
		}
		paths = extractURLPaths(urls)
		confirmed = len(paths) > 0
	})

	if panelErr != nil {
		return nil, false, panelErr
	}
	return paths, confirmed, nil
}

func (b *darwinDialogBackend) Save(_ context.Context, opts SaveDialogOptions) (string, bool, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return "", false, codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	var (
		selected  string
		confirmed bool
		panelErr  error
	)

	objc.DispatchMainSync(func() {
		panelCls := objc.Class("NSSavePanel")
		if panelCls == 0 {
			panelErr = codedErr(ErrCodeInternal, "NSSavePanel class unavailable")
			return
		}
		panel := pureobjc.ID(panelCls).Send(objc.Sel("savePanel"))
		if panel == 0 {
			panelErr = codedErr(ErrCodeInternal, "[NSSavePanel savePanel] returned nil")
			return
		}

		configureSavePanel(panel, opts.Title, opts.DefaultPath, opts.CanCreateDirectories, opts.Filters, true)

		if objc.SendUintptr(panel, objc.Sel("runModal")) != nsModalResponseOK {
			return
		}

		urlID := panel.Send(objc.Sel("URL"))
		if urlID == 0 {
			return
		}
		selected = objc.GoString(urlID.Send(objc.Sel("path")))
		confirmed = selected != ""
	})

	if panelErr != nil {
		return "", false, panelErr
	}
	return selected, confirmed, nil
}

func (b *darwinDialogBackend) Ask(_ context.Context, opts AskDialogOptions) (bool, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return false, codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	okLabel := strings.TrimSpace(opts.OKLabel)
	if okLabel == "" {
		okLabel = "OK"
	}
	cancelLabel := strings.TrimSpace(opts.CancelLabel)
	if cancelLabel == "" {
		cancelLabel = "Cancel"
	}

	var (
		confirmed bool
		alertErr  error
	)
	objc.DispatchMainSync(func() {
		alertCls := objc.Class("NSAlert")
		if alertCls == 0 {
			alertErr = codedErr(ErrCodeInternal, "NSAlert class unavailable")
			return
		}
		alert := pureobjc.ID(alertCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if alert == 0 {
			alertErr = codedErr(ErrCodeInternal, "[NSAlert alloc init] returned nil")
			return
		}
		defer objc.Release(alert)

		configureNSAlert(alert, opts.Title, opts.Message, opts.Kind, okLabel, cancelLabel)
		resp := objc.SendUintptr(alert, objc.Sel("runModal"))
		confirmed = resp == nsAlertFirstButtonReturn
	})
	if alertErr != nil {
		return false, alertErr
	}
	return confirmed, nil
}

func (b *darwinDialogBackend) Message(ctx context.Context, opts MessageDialogOptions) error {
	_, err := b.MessageWithButtons(ctx, opts)
	return err
}

func (b *darwinDialogBackend) MessageWithButtons(_ context.Context, opts MessageDialogOptions) (string, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return "", codedErrf(ErrCodeInternal, "load macOS frameworks: %v", err)
	}

	buttons := opts.ResolveButtons()
	if len(buttons) == 0 {
		buttons = []string{"OK"}
	}

	var (
		selected string
		alertErr error
	)
	objc.DispatchMainSync(func() {
		alertCls := objc.Class("NSAlert")
		if alertCls == 0 {
			alertErr = codedErr(ErrCodeInternal, "NSAlert class unavailable")
			return
		}
		alert := pureobjc.ID(alertCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if alert == 0 {
			alertErr = codedErr(ErrCodeInternal, "[NSAlert alloc init] returned nil")
			return
		}
		defer objc.Release(alert)

		configureNSAlert(alert, opts.Title, opts.Message, opts.Kind, buttons...)
		resp := objc.SendUintptr(alert, objc.Sel("runModal"))
		if resp >= nsAlertFirstButtonReturn {
			idx := int(resp - nsAlertFirstButtonReturn)
			if idx >= 0 && idx < len(buttons) {
				selected = buttons[idx]
			}
		}
	})
	if alertErr != nil {
		return "", alertErr
	}
	if selected == "" {
		selected = buttons[len(buttons)-1]
	}
	return selected, nil
}

func configureNSAlert(alert pureobjc.ID, title, message, kind string, buttons ...string) {
	alert.Send(objc.Sel("setAlertStyle:"), nsAlertStyleFromKind(kind))
	if title != "" {
		alert.Send(objc.Sel("setMessageText:"), objc.NSString(title))
		alert.Send(objc.Sel("setInformativeText:"), objc.NSString(message))
	} else {
		alert.Send(objc.Sel("setMessageText:"), objc.NSString(message))
	}
	addBtnSel := objc.Sel("addButtonWithTitle:")
	for _, btn := range buttons {
		if btn != "" {
			alert.Send(addBtnSel, objc.NSString(btn))
		}
	}
}

func nsAlertStyleFromKind(kind string) uintptr {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "warning":
		return nsAlertStyleWarning
	case "error", "critical":
		return nsAlertStyleCritical
	default:
		return nsAlertStyleInformational
	}
}

func configureSavePanel(panel pureobjc.ID, title, defaultPath string, canCreateDirs *bool, filters []FileFilter, isSave bool) {
	if title != "" {
		panel.Send(objc.Sel("setTitle:"), objc.NSString(title))
	}
	if canCreateDirs != nil {
		panel.Send(objc.Sel("setCanCreateDirectories:"), *canCreateDirs)
	}
	if defaultPath != "" {
		applyDefaultPath(panel, defaultPath, isSave)
	}
	if exts := collectFilterExtensions(filters); len(exts) > 0 {
		if objc.RespondsToSelector(panel, objc.Sel("setAllowedFileTypes:")) {
			items := make([]pureobjc.ID, len(exts))
			for i, ext := range exts {
				items[i] = objc.NSString(ext)
			}
			panel.Send(objc.Sel("setAllowedFileTypes:"), objc.NSArray(items...))
		}
	}
}

func applyDefaultPath(panel pureobjc.ID, defaultPath string, isSave bool) {
	info, err := os.Stat(defaultPath)
	if err == nil && info.IsDir() {
		if dirURL := nsFileURL(defaultPath, true); dirURL != 0 {
			panel.Send(objc.Sel("setDirectoryURL:"), dirURL)
		}
		return
	}

	dir := filepath.Dir(defaultPath)
	base := filepath.Base(defaultPath)
	if dir != "." && dir != "" {
		if dirURL := nsFileURL(dir, true); dirURL != 0 {
			panel.Send(objc.Sel("setDirectoryURL:"), dirURL)
		}
	}
	if isSave && base != "" && base != "." && base != string(filepath.Separator) {
		panel.Send(objc.Sel("setNameFieldStringValue:"), objc.NSString(base))
	}
}

func nsFileURL(path string, isDir bool) pureobjc.ID {
	if path == "" {
		return 0
	}
	cls := objc.Class("NSURL")
	if cls == 0 {
		return 0
	}
	return pureobjc.ID(cls).Send(objc.Sel("fileURLWithPath:isDirectory:"), objc.NSString(path), isDir)
}

func collectFilterExtensions(filters []FileFilter) []string {
	if len(filters) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	var exts []string
	for _, f := range filters {
		for _, raw := range f.Extensions {
			ext := strings.TrimSpace(strings.TrimPrefix(raw, "."))
			if ext == "" || ext == "*" {
				continue
			}
			if _, ok := seen[ext]; !ok {
				seen[ext] = struct{}{}
				exts = append(exts, ext)
			}
		}
	}
	return exts
}

func extractURLPaths(urls pureobjc.ID) []string {
	count := objc.SendUintptr(urls, objc.Sel("count"))
	if count == 0 {
		return nil
	}
	paths := make([]string, 0, int(count))
	objAtSel := objc.Sel("objectAtIndex:")
	pathSel := objc.Sel("path")
	for i := uintptr(0); i < count; i++ {
		urlID := urls.Send(objAtSel, i)
		if urlID == 0 {
			continue
		}
		if p := objc.GoString(urlID.Send(pathSel)); p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}
