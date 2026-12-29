// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.13.1 src/webview/mod.rs.

package tauri

import (
	"fmt"
	"log/slog"
	"sync/atomic"

	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func configNewWindowHandler(app *AppHandle, opener string, option tauriutils.OnNewWindow) (rt.NewWindowHandler, error) {
	if mobileOS || (option.Action != tauriutils.NewWindowAllowDefault && option.Action != tauriutils.NewWindowAllowTauri) {
		return nil, nil
	}
	ctx := app.manager().context
	matches, err := option.URLMatcher(ctx != nil && ctx.URLPattern)
	if err != nil {
		return nil, err
	}
	// 2.13.0 kept a counter for the lifetime of the opener. From
	// 2.13.1 each request uses the lowest label currently available.
	monotonic := ctx != nil && coreAtLeast13(ctx.TauriCrateVersion) && !coreAtLeast13Patch1(ctx.TauriCrateVersion)
	var next atomic.Uint64
	return func(target *url.URL, features rt.NewWindowFeatures) rt.NewWindowResponse {
		if target == nil || (matches != nil && !matches(target)) {
			return rt.NewWindowResponseDeny{}
		}
		if option.Action == tauriutils.NewWindowAllowDefault {
			return rt.NewWindowResponseAllow{}
		}

		// Both registries share the namespace for WebviewWindows.
		var label string
		for n := uint64(0); ; n++ {
			if monotonic {
				n = next.Add(1) - 1
			}
			label = fmt.Sprintf("%s-created-%d", opener, n)
			if app.GetWebview(label) == nil && app.GetWindow(label) == nil {
				break
			}
		}
		b := NewWebviewWindowBuilder(app, label, tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlExternal, Value: "about:blank"}).
			WindowFeatures(features).
			OnDocumentTitleChanged(func(w *WebviewWindow, title string) {
				if err := w.SetTitle(title); err != nil {
					slog.Error("failed to set window title", "error", err)
				}
			}).
			Title(target.AsStr())
		if matches != nil {
			b = b.OnNavigation(createdWindowNavigationHandler(matches))
		}
		created, err := b.Build()
		if err != nil {
			slog.Error("failed to create window for new window request", "error", err)
			return rt.NewWindowResponseDeny{}
		}
		return rt.NewWindowResponseCreate{WindowID: created.Window.detached.ID}
	}, nil
}

// A managed window first loads about:blank before the opener hands it
// the requested page. Later navigations still have to match the scope.
func createdWindowNavigationHandler(matches func(*url.URL) bool) rt.NavigationHandler {
	return func(u *url.URL) bool {
		return u != nil && (u.AsStr() == "about:blank" || matches(u))
	}
}
