//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// ManagedWebview is the webview receiving a download or permission request.
// Use Label to identify the view and WindowLabel to identify its parent.
type ManagedWebview = desktopadapter.ManagedWebview

// WebviewDownloadEvent is either DownloadEventRequested or DownloadEventFinished.
type WebviewDownloadEvent = rt.DownloadEvent
type DownloadEventRequested = rt.DownloadEventRequested
type DownloadEventFinished = rt.DownloadEventFinished
type WebviewDownloadHandler = desktopadapter.WebviewDownloadHandler

// OnDownload handles requests and completions for a child webview.
func (b *WebviewBuilder) OnDownload(fn WebviewDownloadHandler) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnDownload(desktopadapter.DownloadPolicy(fn))
	})
}

// PermissionKind and PermissionResponse refer to browser permissions, not
// to the capabilities that authorize IPC commands.
type PermissionKind = rt.PermissionKind
type PermissionResponse = rt.PermissionResponse
type PermissionRequestHandler = desktopadapter.PermissionRequestHandler

const (
	PermissionKindMicrophone           = rt.PermissionKindMicrophone
	PermissionKindCamera               = rt.PermissionKindCamera
	PermissionKindGeolocation          = rt.PermissionKindGeolocation
	PermissionKindNotifications        = rt.PermissionKindNotifications
	PermissionKindClipboardRead        = rt.PermissionKindClipboardRead
	PermissionKindDisplayCapture       = rt.PermissionKindDisplayCapture
	PermissionKindMidi                 = rt.PermissionKindMidi
	PermissionKindSensors              = rt.PermissionKindSensors
	PermissionKindMediaKeySystemAccess = rt.PermissionKindMediaKeySystemAccess
	PermissionKindLocalFonts           = rt.PermissionKindLocalFonts
	PermissionKindWindowManagement     = rt.PermissionKindWindowManagement
	PermissionKindPointerLock          = rt.PermissionKindPointerLock
	PermissionKindAutomaticDownloads   = rt.PermissionKindAutomaticDownloads
	PermissionKindFileSystemAccess     = rt.PermissionKindFileSystemAccess
	PermissionKindAutoplay             = rt.PermissionKindAutoplay
	PermissionKindOther                = rt.PermissionKindOther
	PermissionResponseAllow            = rt.PermissionResponseAllow
	PermissionResponseDeny             = rt.PermissionResponseDeny
	PermissionResponseDefault          = rt.PermissionResponseDefault
)

// WithOnPermissionRequest sets the application's fallback for browser permission
// requests. An individual webview gets the first decision. Returning Default
// here leaves the choice to the browser. The last handler replaces earlier ones.
func WithOnPermissionRequest(fn PermissionRequestHandler) AppOption {
	return func(o *AppOptions) { o.OnPermissionRequest = fn }
}

// OnPermissionRequest handles browser permission requests in a child view.
func (b *WebviewBuilder) OnPermissionRequest(fn PermissionRequestHandler) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnPermissionRequest(desktopadapter.PermissionPolicy(fn))
	})
}
