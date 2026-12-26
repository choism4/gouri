//go:build windows || (linux && !android)

package desktopapp

import "slices"

func (a *App) openURLs(urls []string) {
	if len(urls) == 0 {
		return
	}
	if fn := a.hooks.Get().OnOpenURLs; fn != nil {
		func() {
			defer a.recovered("on_open_urls_panic")
			fn(slices.Clone(urls))
		}()
	}
	if err := a.Emit("gouri://open-urls", urls); err != nil {
		a.Logger().Error("open_urls_emit_failed", "error", err)
	}
}

// reopen brings the first window to the user if none is visible and the application has no function for it.
func (a *App) reopen(hasVisibleWindows bool) (handled bool) {
	if fn := a.hooks.Get().OnReopen; fn != nil {
		handled = true // also if it panics
		defer a.recovered("on_reopen_panic")
		return fn(hasVisibleWindows)
	}
	if windows := a.Windows(); !hasVisibleWindows && len(windows) > 0 {
		// Show alone does not put a window in front, and Focus alone skips one that is hidden or minimized.
		first := windows[0]
		for _, do := range []func() error{first.Show, first.Unminimize, first.Focus} {
			if err := do(); err != nil {
				a.Logger().Error("reopen_failed", "window", first.ID(), "error", err)
			}
		}
	}
	return true
}
