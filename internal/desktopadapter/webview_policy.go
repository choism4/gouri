//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// ManagedWebview is the webview that received a request. It may be
// a child whose label differs from the window's label.
type ManagedWebview struct{ *tauri.Webview }

// WebviewDownloadHandler can change the requested destination before
// returning true or reject a request by returning false.
type WebviewDownloadHandler func(*ManagedWebview, rt.DownloadEvent) bool

func DownloadPolicy(fn WebviewDownloadHandler) func(*tauri.Webview, rt.DownloadEvent) bool {
	return func(v *tauri.Webview, e rt.DownloadEvent) bool {
		defer GuardViewCallback("on_download_panic")
		return v != nil && fn(&ManagedWebview{v}, e)
	}
}

// OnDownload sets this view's policy in place of the application's fallback.
func (b *WebviewWindowBuilder) OnDownload(fn WebviewDownloadHandler) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnDownload(DownloadPolicy(fn))
	})
}

// PermissionRequestHandler decides a web engine request, such as geolocation.
type PermissionRequestHandler func(*ManagedWebview, rt.PermissionKind) rt.PermissionResponse

func PermissionPolicy(fn PermissionRequestHandler) func(*tauri.Webview, rt.PermissionKind) rt.PermissionResponse {
	return func(v *tauri.Webview, k rt.PermissionKind) (answer rt.PermissionResponse) {
		// The zero value means allow. A failed callback must not grant access.
		answer = rt.PermissionResponseDeny
		defer GuardViewCallback("on_permission_request_panic")
		if v != nil {
			switch a := fn(&ManagedWebview{v}, k); a {
			case rt.PermissionResponseAllow, rt.PermissionResponseDeny, rt.PermissionResponseDefault:
				return a
			}
		}
		return answer
	}
}

// OnPermissionRequest handles permission requests from this webview.
func (b *WebviewWindowBuilder) OnPermissionRequest(fn PermissionRequestHandler) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnPermissionRequest(PermissionPolicy(fn))
	})
}
