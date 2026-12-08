//go:build darwin

package darwin

import (
	"fmt"
	"log/slog"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

const (
	nsAppPresentationAutoHideDock    = uintptr(1 << 0)
	nsAppPresentationAutoHideMenuBar = uintptr(1 << 2)
)

// simpleFullscreenState is what set_simple_fullscreen(true) changed, restored
// by set_simple_fullscreen(false) (tao saved_style / standard_frame /
// save_presentation_opts). Guarded by Window.mu, changed on the main thread.
type simpleFullscreenState struct {
	active       bool
	mask         uintptr
	frame        objc.NSRect
	presentation uintptr
}

// SetWindowShadow is Window.setShadow on macOS: NSWindow setHasShadow: (tao).
func (a *App) SetWindowShadow(label string, enable bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("setHasShadow:"), enable)
	})
}

// SetWindowTitleBarStyle is Window.setTitleBarStyle, applied exactly as
// tauri-runtime-wry does: visible = opaque title bar with FullSizeContentView
// (wry's fix for tauri#3914; WKWebView insets the page below the bar),
// transparent = transparent title bar over a content view that stops below
// it, overlay = transparent title bar with the content view under it.
func (a *App) SetWindowTitleBarStyle(label, style string) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	transparent := style == "transparent" || style == "overlay"
	fullSize := style != "transparent"
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("setTitlebarAppearsTransparent:"), transparent)
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		next := mask &^ nsWindowStyleMaskFullSizeContentView
		if fullSize {
			next |= nsWindowStyleMaskFullSizeContentView
		}
		w.mu.Lock()
		deferred := w.fullscreenDeferLocked(mask) || w.simpleFS.active
		if deferred {
			// The mask in effect after fullscreen ends carries the change.
			if w.simpleFS.active {
				w.simpleFS.mask = (w.simpleFS.mask &^ nsWindowStyleMaskFullSizeContentView) | (next & nsWindowStyleMaskFullSizeContentView)
			} else {
				set, clear := uintptr(0), nsWindowStyleMaskFullSizeContentView
				if fullSize {
					set, clear = nsWindowStyleMaskFullSizeContentView, 0
				}
				w.deferMaskChangeLocked(mask, set, clear)
			}
		}
		w.mu.Unlock()
		if !deferred && next != mask {
			nsWin.Send(objc.Sel("setStyleMask:"), next)
		}
	})
}

// SetWindowSimpleFullscreen is Window.setSimpleFullscreen on macOS: tao's
// pre-Lion fullscreen. The window stays in its Space, loses its title bar
// and covers its screen while the Dock and menu bar auto-hide. It does
// nothing while native fullscreen is active or when already in the
// requested state, as tao does.
func (a *App) SetWindowSimpleFullscreen(label string, enable bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	var err error
	callErr := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		err = w.setSimpleFullscreenOnMain(nsWin, enable)
	})
	if callErr != nil {
		return callErr
	}
	return err
}

func (w *Window) setSimpleFullscreenOnMain(nsWin pureobjc.ID, enable bool) error {
	app := sharedApplication()
	mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
	w.mu.Lock()
	native := mask&nsWindowStyleMaskFullScreen != 0 || w.fsTransition
	active := w.simpleFS.active
	w.mu.Unlock()
	if native {
		slog.Debug("set_simple_fullscreen ignored: native fullscreen is active", "window", w.id)
		return nil
	}
	if enable == active {
		return nil
	}

	if enable {
		screen := nsWin.Send(objc.Sel("screen"))
		if screen == 0 {
			return fmt.Errorf("window %q is not on a screen", w.id)
		}
		state := simpleFullscreenState{
			active:       true,
			mask:         mask,
			frame:        objc.SendRect(nsWin, objc.Sel("frame")),
			presentation: objc.SendUintptr(app, objc.Sel("presentationOptions")),
		}
		w.mu.Lock()
		w.simpleFS = state
		w.mu.Unlock()
		app.Send(objc.Sel("setPresentationOptions:"), nsAppPresentationAutoHideDock|nsAppPresentationAutoHideMenuBar)
		nsWin.Send(objc.Sel("setStyleMask:"), mask&^(nsWindowStyleMaskTitled|nsWindowStyleMaskMiniaturizable|nsWindowStyleMaskResizable))
		nsWin.Send(objc.Sel("setFrame:display:"), objc.SendRect(screen, objc.Sel("frame")), true)
		nsWin.Send(objc.Sel("setMovable:"), false)
		return nil
	}

	w.mu.Lock()
	state := w.simpleFS
	w.simpleFS = simpleFullscreenState{}
	w.mu.Unlock()
	app.Send(objc.Sel("setPresentationOptions:"), state.presentation)
	nsWin.Send(objc.Sel("setStyleMask:"), state.mask)
	nsWin.Send(objc.Sel("setFrame:display:"), state.frame, true)
	nsWin.Send(objc.Sel("setMovable:"), true)
	return nil
}

// emitCreated announces a new window to every page, as Tauri does when a
// WebviewWindow is built: tauri://webview-created, then tauri://window-created,
// both with {label}.
func (a *App) emitCreated(label string) {
	payload := map[string]string{"label": label}
	for _, event := range []string{"tauri://webview-created", "tauri://window-created"} {
		if err := a.Emit(event, payload); err != nil {
			slog.Warn("created event not emitted", "event", event, "window", label, "error", err)
		}
	}
}
