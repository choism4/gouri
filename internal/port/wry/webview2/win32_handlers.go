// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The constants, interfaces and calls of the second half of mod.rs and of drag_drop.rs.

package webview2

const (
	RDW_INTERNALPAINT uint32 = 0x0002

	DRAGDROP_E_INVALIDHWND HRESULT = -2147221246 // 0x80040102

	DROPEFFECT_NONE uint32 = 0
	DROPEFFECT_COPY uint32 = 1
)

const (
	COREWEBVIEW2_PERMISSION_KIND_MICROPHONE                     int32 = 1
	COREWEBVIEW2_PERMISSION_KIND_CAMERA                         int32 = 2
	COREWEBVIEW2_PERMISSION_KIND_GEOLOCATION                    int32 = 3
	COREWEBVIEW2_PERMISSION_KIND_NOTIFICATIONS                  int32 = 4
	COREWEBVIEW2_PERMISSION_KIND_OTHER_SENSORS                  int32 = 5
	COREWEBVIEW2_PERMISSION_KIND_CLIPBOARD_READ                 int32 = 6
	COREWEBVIEW2_PERMISSION_KIND_MULTIPLE_AUTOMATIC_DOWNLOADS   int32 = 7
	COREWEBVIEW2_PERMISSION_KIND_FILE_READ_WRITE                int32 = 8
	COREWEBVIEW2_PERMISSION_KIND_AUTOPLAY                       int32 = 9
	COREWEBVIEW2_PERMISSION_KIND_LOCAL_FONTS                    int32 = 10
	COREWEBVIEW2_PERMISSION_KIND_MIDI_SYSTEM_EXCLUSIVE_MESSAGES int32 = 11
	COREWEBVIEW2_PERMISSION_KIND_WINDOW_MANAGEMENT              int32 = 12

	COREWEBVIEW2_PERMISSION_STATE_ALLOW int32 = 1
	COREWEBVIEW2_PERMISSION_STATE_DENY  int32 = 2

	COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS int32 = 0
	COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED   int32 = 2

	COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL              int32  = 0
	COREWEBVIEW2_WEB_RESOURCE_REQUEST_SOURCE_KINDS_ALL uint32 = 0xFFFFFFFF

	COREWEBVIEW2_COOKIE_SAME_SITE_KIND_NONE   int32 = 0
	COREWEBVIEW2_COOKIE_SAME_SITE_KIND_LAX    int32 = 1
	COREWEBVIEW2_COOKIE_SAME_SITE_KIND_STRICT int32 = 2
)

// Events. WebView2 owns a handler from the Add call until the web view, or the download,
// is closed; upstream never removes one. Its arguments are borrowed for the call and may be
// nil. The error is the result of Invoke. The function dropped runs once, on the thread
// of the web view, when nobody can call the handler anymore, also if the Add call fails.

// EventsWebView2 has the members of ICoreWebView2 that this half uses.
type EventsWebView2 interface {
	Source() (string, error)
	DocumentTitle() (string, error)
	Reload() error
	GoBack() error
	GoForward() error
	CanGoBack() (bool, error)
	CanGoForward() (bool, error)

	// The completed functions are Invoke of the handlers, which WebView2 may call during
	// the call, later or never. The id of the script is not passed on.
	AddScriptToExecuteOnDocumentCreated(js string, completed func(errorCode HRESULT) HRESULT) error
	ExecuteScript(js string, completed func(errorCode HRESULT, result string) HRESULT) error

	AddWindowCloseRequested(handler func() error) error
	AddDocumentTitleChanged(handler func(sender WebView2) error) error
	AddContentLoading(handler func(sender WebView2, args ContentLoadingEventArgs) error) error
	AddNavigationCompleted(handler func(sender WebView2, args NavigationCompletedEventArgs) error) error
	AddProcessFailed(handler func(args ProcessFailedEventArgs) error) error
	AddNavigationStarting(handler func(args NavigationStartingEventArgs) error) error
	AddNewWindowRequested(handler func(sender WebView2, args NewWindowRequestedEventArgs) error, dropped func()) error
	AddPermissionRequested(handler func(args PermissionRequestedEventArgs) error) error
	AddWebMessageReceived(handler func(args WebMessageReceivedEventArgs) error) error
	AddWebResourceRequested(handler func(args WebResourceRequestedEventArgs) error, dropped func()) error
	AddWebResourceRequestedFilter(uri string, context int32) error

	AsWebView2_2() (WebView2_2, error)
	AsWebView4() (WebView4, error)
	AsWebView10() (WebView10, error)
	AsWebView21() (WebView21, bool)
	AsWebView22() (WebView22, bool)
}

// WebView2_2 is ICoreWebView2_2.
type WebView2_2 interface {
	COMObject
	CookieManager() (CookieManager, error)
}

// WebView4 is ICoreWebView2_4.
type WebView4 interface {
	COMObject
	AddDownloadStarting(handler func(args DownloadStartingEventArgs) error) error
}

// WebView10 is ICoreWebView2_10.
type WebView10 interface {
	COMObject
	NavigateWithWebResourceRequest(request WebResourceRequest) error
}

// WebView21 is ICoreWebView2_21.
type WebView21 interface {
	COMObject
	ExecuteScriptWithResult(js string, completed func(errorCode HRESULT, result ExecuteScriptResult) HRESULT) error
}

// WebView22 is ICoreWebView2_22.
type WebView22 interface {
	COMObject
	AddWebResourceRequestedFilterWithRequestSourceKinds(uri string, context int32, sourceKinds uint32) error
}

// ExecuteScriptResult is ICoreWebView2ExecuteScriptResult.
type ExecuteScriptResult interface {
	COMObject
	Succeeded() (bool, error)
	ResultAsJson() (string, error)
}

// Environment9 is ICoreWebView2Environment9.
type Environment9 interface {
	COMObject
	// CreateWebResourceRequest makes a request without a body.
	CreateWebResourceRequest(uri, method, headers string) (WebResourceRequest, error)
}

// Controller4 is ICoreWebView2Controller4.
type Controller4 interface {
	COMObject
	SetAllowExternalDrop(allow bool) error
}

// Profile2 is ICoreWebView2Profile2.
type Profile2 interface {
	COMObject
	ClearBrowsingDataAll(completed func(errorCode HRESULT) HRESULT) error
}

// Profile7 is ICoreWebView2Profile7.
type Profile7 interface {
	COMObject
	AddBrowserExtension(path string, completed func(errorCode HRESULT) HRESULT) error
}

// NavigationStartingEventArgs is ICoreWebView2NavigationStartingEventArgs.
type NavigationStartingEventArgs interface {
	COMObject
	Uri() (string, error)
	SetCancel(cancel bool) error
	NavigationId() (uint64, error)
}

// ContentLoadingEventArgs is ICoreWebView2ContentLoadingEventArgs.
type ContentLoadingEventArgs interface {
	COMObject
	IsErrorPage() (bool, error)
	NavigationId() (uint64, error)
}

// NavigationCompletedEventArgs is ICoreWebView2NavigationCompletedEventArgs.
type NavigationCompletedEventArgs interface {
	COMObject
	IsSuccess() (bool, error)
	WebErrorStatus() (int32, error)
}

// ProcessFailedEventArgs is ICoreWebView2ProcessFailedEventArgs.
type ProcessFailedEventArgs interface {
	COMObject
	ProcessFailedKind() (int32, error)
}

// NewWindowRequestedEventArgs is ICoreWebView2NewWindowRequestedEventArgs.
type NewWindowRequestedEventArgs interface {
	COMObject
	Uri() (string, error)
	SetNewWindow(webview WebView2) error
	SetHandled(handled bool) error
	GetDeferral() (Deferral, error)
	WindowFeatures() (WindowFeatures, error)
}

// WindowFeatures is ICoreWebView2WindowFeatures.
type WindowFeatures interface {
	COMObject
	HasPosition() (bool, error)
	HasSize() (bool, error)
	Left() (uint32, error)
	Top() (uint32, error)
	Height() (uint32, error)
	Width() (uint32, error)
}

// Deferral is ICoreWebView2Deferral.
type Deferral interface {
	COMObject
	Complete() error
}

// PermissionRequestedEventArgs is ICoreWebView2PermissionRequestedEventArgs.
type PermissionRequestedEventArgs interface {
	COMObject
	PermissionKind() (int32, error)
	SetState(state int32) error
}

// DownloadStartingEventArgs is ICoreWebView2DownloadStartingEventArgs.
type DownloadStartingEventArgs interface {
	COMObject
	DownloadOperation() (DownloadOperation, error)
	SetCancel(cancel bool) error
	ResultFilePath() (string, error)
	SetResultFilePath(path string) error
	SetHandled(handled bool) error
}

// DownloadOperation is ICoreWebView2DownloadOperation.
type DownloadOperation interface {
	COMObject
	AddStateChanged(handler func(sender DownloadOperation) error) error
	Uri() (string, error)
	ResultFilePath() (string, error)
	State() (int32, error)
	InterruptReason() (int32, error)
}

// WebMessageReceivedEventArgs is ICoreWebView2WebMessageReceivedEventArgs.
type WebMessageReceivedEventArgs interface {
	COMObject
	Source() (string, error)
	TryGetWebMessageAsString() (string, error)
}

// WebResourceRequestedEventArgs is ICoreWebView2WebResourceRequestedEventArgs.
type WebResourceRequestedEventArgs interface {
	COMObject
	Request() (WebResourceRequest, error)
	SetResponse(response WebResourceResponse) error
	GetDeferral() (Deferral, error)
}

// WebResourceRequest is ICoreWebView2WebResourceRequest.
type WebResourceRequest interface {
	COMObject
	Uri() (string, error)
	Method() (string, error)
	// Content fails if there is no body.
	Content() (Stream, error)
	Headers() (HttpRequestHeaders, error)
}

// WebResourceResponse is ICoreWebView2WebResourceResponse.
type WebResourceResponse interface{ COMObject }

// HttpRequestHeaders is ICoreWebView2HttpRequestHeaders.
type HttpRequestHeaders interface {
	COMObject
	GetIterator() (HttpHeadersIterator, error)
}

// HttpHeadersIterator is ICoreWebView2HttpHeadersCollectionIterator.
type HttpHeadersIterator interface {
	COMObject
	GetCurrentHeader() (name, value string, err error)
	HasCurrentHeader() (bool, error)
	MoveNext() (bool, error)
}

// Stream is IStream.
type Stream interface {
	COMObject
	Read(buffer []byte) (read uint32, err error)
}

// CookieManager is ICoreWebView2CookieManager.
type CookieManager interface {
	COMObject
	CreateCookie(name, value, domain, path string) (Cookie, error)
	// GetCookies takes a nil uri for all cookies.
	GetCookies(uri *string, completed func(errorCode HRESULT, list CookieList) HRESULT) error
	AddOrUpdateCookie(cookie Cookie) error
	DeleteCookie(cookie Cookie) error
}

// CookieList is ICoreWebView2CookieList.
type CookieList interface {
	COMObject
	Count() (uint32, error)
	GetValueAtIndex(index uint32) (Cookie, error)
}

// Cookie is ICoreWebView2Cookie.
type Cookie interface {
	COMObject
	Name() (string, error)
	Value() (string, error)
	Domain() (string, error)
	Path() (string, error)
	Expires() (float64, error)
	SetExpires(expires float64) error
	IsHttpOnly() (bool, error)
	SetIsHttpOnly(httpOnly bool) error
	SameSite() (int32, error)
	SetSameSite(sameSite int32) error
	IsSecure() (bool, error)
	SetIsSecure(secure bool) error
	IsSession() (bool, error)
}

// DataObject is IDataObject.
type DataObject interface {
	COMObject
	// GetHDrop is GetData for CF_HDROP in global memory.
	GetHDrop() (HDROP, error)
}

type HDROP = uintptr

// ShellItemArray is IShellItemArray.
type ShellItemArray interface {
	COMObject
	GetCount() (uint32, error)
	GetItemAt(index uint32) (ShellItem, error)
}

// ShellItem is IShellItem.
type ShellItem interface {
	COMObject
	// FileSystemPath is GetDisplayName(SIGDN_FILESYSPATH).
	FileSystemPath() (string, error)
}

// DropTarget is IDropTarget as this package implements it. data is borrowed and may be
// nil, effect too. NewDropTarget keeps the object alive during a call.
type DropTarget interface {
	DragEnter(data DataObject, pt POINT, effect *uint32) error
	DragOver(pt POINT, effect *uint32) error
	DragLeave() error
	Drop(data DataObject, pt POINT) error
}

// HandlersSys has the system calls of this half. GetCurrentThreadId and PostMessageW are
// called on every thread.
type HandlersSys interface {
	GetCurrentThreadId() uint32
	RegisterWindowMessageA(name string) uint32
	PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) error
	RedrawWindow(hwnd HWND, flags uint32) bool

	// EnumChildWindows calls the function for all descendants.
	EnumChildWindows(hwnd HWND, function func(HWND))
	ScreenToClient(hwnd HWND, pt *POINT) bool
	// NewDropTarget makes the COM object, with one reference for the caller.
	NewDropTarget(target DropTarget) COMObject
	RegisterDragDrop(hwnd HWND, target COMObject) error
	RevokeDragDrop(hwnd HWND) error
	// DragQueryFileCount and DragQueryFile are the uses of DragQueryFileW.
	DragQueryFileCount(drop HDROP) uint32
	DragQueryFile(drop HDROP, index uint32) string
	DragFinish(drop HDROP)
	SHCreateShellItemArrayFromDataObject(data DataObject) (ShellItemArray, error)
}
