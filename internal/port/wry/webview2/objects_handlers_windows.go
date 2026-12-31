// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The interface pointers of WebView2 for the second half of mod.rs, and the event
// handlers. The slots and interface ids are those of webview2-com-sys 0.39.1.

//go:build windows

package webview2

import (
	"log"
	"syscall"
	"unicode/utf8"
	"unsafe"

	webview2sys "github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

const (
	slotEnvironmentCreateWebResourceResponse = 4
	slotEnvironment2CreateWebResourceRequest = 8

	slotControllerSetZoomFactor         = 8
	slotController4SetAllowExternalDrop = 37

	slotWebViewSource                 = 4
	slotWebViewNavigationStarting     = 7
	slotWebViewContentLoading         = 9
	slotWebViewNavigationCompleted    = 15
	slotWebViewPermissionRequested    = 23
	slotWebViewProcessFailed          = 25
	slotWebViewAddScript              = 27
	slotWebViewExecuteScript          = 29
	slotWebViewReload                 = 31
	slotWebViewWebMessageReceived     = 34
	slotWebViewCanGoBack              = 38
	slotWebViewCanGoForward           = 39
	slotWebViewGoBack                 = 40
	slotWebViewGoForward              = 41
	slotWebViewNewWindowRequested     = 44
	slotWebViewDocumentTitleChanged   = 46
	slotWebViewDocumentTitle          = 48
	slotWebViewWebResourceRequested   = 55
	slotWebViewAddFilter              = 57
	slotWebViewWindowCloseRequested   = 59
	slotWebView2NavigateWithRequest   = 63
	slotWebView2CookieManager         = 66
	slotWebView4DownloadStarting      = 75
	slotWebView21ExecuteScript        = 122
	slotWebView22AddFilterWithSources = 123

	slotProfile2ClearBrowsingDataAll = 12
	slotProfile7AddBrowserExtension  = 22

	slotScriptResultSucceeded = 3
	slotScriptResultJSON      = 4

	slotNavigationStartingUri       = 3
	slotNavigationStartingSetCancel = 8
	slotNavigationStartingId        = 9

	slotContentLoadingIsErrorPage  = 3
	slotContentLoadingNavigationId = 4

	slotNavigationCompletedIsSuccess      = 3
	slotNavigationCompletedWebErrorStatus = 4

	slotProcessFailedKind = 3

	slotNewWindowUri            = 3
	slotNewWindowSetNewWindow   = 4
	slotNewWindowSetHandled     = 6
	slotNewWindowGetDeferral    = 9
	slotNewWindowWindowFeatures = 10

	slotFeaturesHasPosition = 3
	slotFeaturesHasSize     = 4
	slotFeaturesLeft        = 5
	slotFeaturesTop         = 6
	slotFeaturesHeight      = 7
	slotFeaturesWidth       = 8

	slotDeferralComplete = 3

	slotPermissionKind     = 4
	slotPermissionSetState = 7

	slotDownloadStartingOperation         = 3
	slotDownloadStartingSetCancel         = 5
	slotDownloadStartingResultFilePath    = 6
	slotDownloadStartingSetResultFilePath = 7
	slotDownloadStartingSetHandled        = 9

	slotDownloadStateChanged    = 7
	slotDownloadUri             = 9
	slotDownloadResultFilePath  = 15
	slotDownloadState           = 16
	slotDownloadInterruptReason = 17

	slotMessageSource   = 3
	slotMessageAsString = 5

	slotResourceArgsRequest     = 3
	slotResourceArgsSetResponse = 5
	slotResourceArgsGetDeferral = 6

	slotRequestUri     = 3
	slotRequestMethod  = 5
	slotRequestContent = 7
	slotRequestHeaders = 9

	slotHeadersGetIterator  = 8
	slotIteratorCurrent     = 3
	slotIteratorHasCurrent  = 4
	slotIteratorMoveNext    = 5
	slotStreamRead          = 3
	slotCookiesCreate       = 3
	slotCookiesGet          = 5
	slotCookiesAddOrUpdate  = 6
	slotCookiesDelete       = 7
	slotCookieListCount     = 3
	slotCookieListValue     = 4
	slotCookieName          = 3
	slotCookieValue         = 4
	slotCookieDomain        = 6
	slotCookiePath          = 7
	slotCookieExpires       = 8
	slotCookieSetExpires    = 9
	slotCookieIsHttpOnly    = 10
	slotCookieSetIsHttpOnly = 11
	slotCookieSameSite      = 12
	slotCookieSetSameSite   = 13
	slotCookieIsSecure      = 14
	slotCookieSetIsSecure   = 15
	slotCookieIsSession     = 16
)

var (
	iidEnvironment9 = win32.MustParseGUID("{F06F41BF-4B5A-49D8-B9F6-FA16CD29F274}")
	iidController4  = win32.MustParseGUID("{97D418D5-A426-4E49-A151-E1A10F327D9E}")
	iidWebView2_2   = win32.MustParseGUID("{9E8F0CF8-E670-4B5E-B2BC-73E061E3184C}")
	iidWebView4     = win32.MustParseGUID("{20D02D59-6DF2-42DC-BD06-F98A694B1302}")
	iidWebView10    = win32.MustParseGUID("{B1690564-6F5A-4983-8E48-31D1143FECDB}")
	iidWebView21    = win32.MustParseGUID("{C4980DEA-587B-43B9-8143-3EF3BF552D95}")
	iidWebView22    = win32.MustParseGUID("{DB75DFC7-A857-4632-A398-6969DDE26C0A}")
	iidProfile2     = win32.MustParseGUID("{FA740D4B-5EAE-4344-A8AD-74BE31925397}")
	iidProfile7     = win32.MustParseGUID("{7B4C7906-A1AA-4CB4-B723-DB09F813D541}")

	iidAddScriptCompleted     = win32.MustParseGUID("{B99369F3-9B11-47B5-BC6F-8E7895FCEA17}")
	iidExecuteScriptCompleted = win32.MustParseGUID("{49511172-CC67-4BCA-9923-137112F4C4CC}")
	iidExecuteWithResult      = win32.MustParseGUID("{1BB5317B-8238-4C67-A7FF-BAF6558F289D}")
	iidGetCookiesCompleted    = win32.MustParseGUID("{5A4F5069-5C15-47C3-8646-F4DE1C116670}")
	iidClearBrowsingData      = win32.MustParseGUID("{E9710A06-1D1D-49B2-8234-226F35846AE5}")
	iidAddExtensionCompleted  = win32.MustParseGUID("{DF1AAB27-82B9-4AB6-AAE8-017A49398C14}")
	iidContentLoadingHandler  = win32.MustParseGUID("{364471E7-F2BE-4910-BDBA-D72077D51C4B}")
	iidTitleChangedHandler    = win32.MustParseGUID("{F5F2B923-953E-4042-9F95-F3A118E1AFD4}")
	iidPermissionRequested    = win32.MustParseGUID("{15E1C6A3-C72A-4DF3-91D7-D097FBEC6BFD}")
)

// --- Values ---

func (o comObject) string(slot uintptr) (string, error) {
	var text *uint16
	if err := o.call(slot, uintptr(unsafe.Pointer(&text))); err != nil {
		return "", err
	}
	return win32.TakeCOMString(text), nil
}

func (o comObject) bool(slot uintptr) (bool, error) {
	value, err := o.uint32(slot)
	return value != 0, err
}

func (o comObject) int32(slot uintptr) (int32, error) {
	value, err := o.uint32(slot)
	return int32(value), err
}

func (o comObject) uint32(slot uintptr) (uint32, error) {
	var value uint32
	err := o.call(slot, uintptr(unsafe.Pointer(&value)))
	return value, err
}

func (o comObject) uint64(slot uintptr) (uint64, error) {
	var value uint64
	err := o.call(slot, uintptr(unsafe.Pointer(&value)))
	return value, err
}

// widePath is HSTRING::from(&Path): a path can have units that are not valid UTF-16.
func widePath(path string) *uint16 {
	if !utf8.ValidString(path) {
		if units, err := syscall.UTF16FromString(path); err == nil {
			return &units[0]
		}
	}
	return wide(path)
}

// resultOf is From<Error> for HRESULT, the result of an Invoke.
func resultOf(err error) uintptr {
	if err == nil {
		return win32.HRESULT_S_OK
	}
	if native, ok := err.(WindowsError); ok {
		return uintptr(uint32(native.Code))
	}
	return win32.HRESULT_E_FAIL
}

// addEvent makes a handler and gives it to WebView2, which then has the only reference.
func (o comObject) addEvent(slot uintptr, iid win32.GUID, invoke func(sender, args unsafe.Pointer) error, dropped func()) error {
	handler := webview2sys.NewCOMHandlerWithDrop(iid, func(sender, args uintptr) (result uintptr) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("webview2: panic in an event handler: %v", r)
				result = win32.HRESULT_E_FAIL
			}
		}()
		return resultOf(invoke(win32.PtrFromUintptr(sender), win32.PtrFromUintptr(args)))
	}, dropped)
	defer win32.ComRelease(win32.PtrFromUintptr(handler))
	var token int64
	return o.call(slot, handler, uintptr(unsafe.Pointer(&token)))
}

// borrowed makes the interface value of an argument, nil for a null pointer.
func borrowed[T any](pointer unsafe.Pointer, wrap func(comObject) T) T {
	if pointer == nil {
		var none T
		return none
	}
	return wrap(comObject{pointer})
}

func wrapWebView(o comObject) WebView2 { return webView2{o} }

// withHandler calls a method whose last argument is a completion handler. For the rest see call.
//
//go:uintptrescapes
//go:noinline
func (o comObject) withHandler(slot uintptr, handler unsafe.Pointer, args ...uintptr) error {
	defer win32.ComRelease(handler)
	return o.call(slot, append(args, uintptr(handler))...)
}

func ignoreObject(completed func(HRESULT) HRESULT) func(HRESULT, unsafe.Pointer) HRESULT {
	return func(code HRESULT, _ unsafe.Pointer) HRESULT { return completed(code) }
}

// --- Environment and controller ---

func (e environment) AsEnvironment9() (Environment9, error) {
	object, err := e.as(iidEnvironment9)
	return environment9{object}, err
}

func (e environment) CreateWebResourceResponse(content []byte, statusCode int32, reasonPhrase, headers string) (WebResourceResponse, error) {
	var stream uintptr
	if len(content) != 0 {
		stream, _, _ = win32.ProcSHCreateMemStream.Call(uintptr(unsafe.Pointer(unsafe.SliceData(content))), uintptr(len(content)))
		defer win32.ComRelease(win32.PtrFromUintptr(stream))
	}
	var out unsafe.Pointer
	if err := e.call(slotEnvironmentCreateWebResourceResponse, stream, uintptr(statusCode),
		uintptr(unsafe.Pointer(wide(reasonPhrase))), uintptr(unsafe.Pointer(wide(headers))), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	return notNil(out)
}

type environment9 struct{ comObject }

func (e environment9) CreateWebResourceRequest(uri, method, headers string) (WebResourceRequest, error) {
	var out unsafe.Pointer
	if err := e.call(slotEnvironment2CreateWebResourceRequest, uintptr(unsafe.Pointer(wide(uri))), uintptr(unsafe.Pointer(wide(method))), 0,
		uintptr(unsafe.Pointer(wide(headers))), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	object, err := notNil(out)
	return webResourceRequest{object}, err
}

func (c controller) SetZoomFactor(factor float64) error {
	return c.setDouble(slotControllerSetZoomFactor, factor)
}

func (c controller) AsController4() (Controller4, error) {
	object, err := c.as(iidController4)
	return controller4{object}, err
}

type controller4 struct{ comObject }

func (c controller4) SetAllowExternalDrop(allow bool) error {
	return c.setBool(slotController4SetAllowExternalDrop, allow)
}

// --- Web view ---

func (w webView2) Source() (string, error)        { return w.string(slotWebViewSource) }
func (w webView2) DocumentTitle() (string, error) { return w.string(slotWebViewDocumentTitle) }
func (w webView2) Reload() error                  { return w.call(slotWebViewReload) }
func (w webView2) GoBack() error                  { return w.call(slotWebViewGoBack) }
func (w webView2) GoForward() error               { return w.call(slotWebViewGoForward) }
func (w webView2) CanGoBack() (bool, error)       { return w.bool(slotWebViewCanGoBack) }
func (w webView2) CanGoForward() (bool, error)    { return w.bool(slotWebViewCanGoForward) }

func (w webView2) AddScriptToExecuteOnDocumentCreated(js string, completed func(HRESULT) HRESULT) error {
	return w.withHandler(slotWebViewAddScript, completedHandler(iidAddScriptCompleted, ignoreObject(completed)), uintptr(unsafe.Pointer(wide(js))))
}

func (w webView2) ExecuteScript(js string, completed func(HRESULT, string) HRESULT) error {
	return w.withHandler(slotWebViewExecuteScript, completedHandler(iidExecuteScriptCompleted, func(code HRESULT, result unsafe.Pointer) HRESULT {
		return completed(code, win32.UTF16PtrToString((*uint16)(result)))
	}), uintptr(unsafe.Pointer(wide(js))))
}

func (w webView2) AddWindowCloseRequested(handler func() error) error {
	return w.addEvent(slotWebViewWindowCloseRequested, webview2sys.IIDCoreWebView2WindowCloseRequestedEventHandler,
		func(_, _ unsafe.Pointer) error { return handler() }, nil)
}

func (w webView2) senderEvent(slot uintptr, iid win32.GUID, handler func(WebView2) error) error {
	return w.addEvent(slot, iid, func(sender, _ unsafe.Pointer) error { return handler(borrowed(sender, wrapWebView)) }, nil)
}

func (w webView2) AddDocumentTitleChanged(handler func(WebView2) error) error {
	return w.senderEvent(slotWebViewDocumentTitleChanged, iidTitleChangedHandler, handler)
}

func (w webView2) AddContentLoading(handler func(WebView2, ContentLoadingEventArgs) error) error {
	return w.addEvent(slotWebViewContentLoading, iidContentLoadingHandler, func(sender, args unsafe.Pointer) error {
		return handler(borrowed(sender, wrapWebView),
			borrowed(args, func(o comObject) ContentLoadingEventArgs { return contentLoadingEventArgs{o} }))
	}, nil)
}

func (w webView2) AddNavigationCompleted(handler func(WebView2, NavigationCompletedEventArgs) error) error {
	return w.addEvent(slotWebViewNavigationCompleted, webview2sys.IIDCoreWebView2NavigationCompletedEventHandler, func(sender, args unsafe.Pointer) error {
		return handler(borrowed(sender, wrapWebView),
			borrowed(args, func(o comObject) NavigationCompletedEventArgs { return navigationCompletedEventArgs{o} }))
	}, nil)
}

func (w webView2) AddProcessFailed(handler func(ProcessFailedEventArgs) error) error {
	return w.addEvent(slotWebViewProcessFailed, webview2sys.IIDCoreWebView2ProcessFailedEventHandler, func(_, args unsafe.Pointer) error {
		return handler(borrowed(args, func(o comObject) ProcessFailedEventArgs { return processFailedEventArgs{o} }))
	}, nil)
}

func (w webView2) AddNavigationStarting(handler func(NavigationStartingEventArgs) error) error {
	return w.addEvent(slotWebViewNavigationStarting, webview2sys.IIDCoreWebView2NavigationStartingEventHandler, func(_, args unsafe.Pointer) error {
		return handler(borrowed(args, func(o comObject) NavigationStartingEventArgs { return navigationStartingEventArgs{o} }))
	}, nil)
}

func (w webView2) AddNewWindowRequested(handler func(WebView2, NewWindowRequestedEventArgs) error, dropped func()) error {
	return w.addEvent(slotWebViewNewWindowRequested, webview2sys.IIDCoreWebView2NewWindowRequestedEventHandler, func(sender, args unsafe.Pointer) error {
		return handler(borrowed(sender, wrapWebView),
			borrowed(args, func(o comObject) NewWindowRequestedEventArgs { return newWindowRequestedEventArgs{o} }))
	}, dropped)
}

func (w webView2) AddPermissionRequested(handler func(PermissionRequestedEventArgs) error) error {
	return w.addEvent(slotWebViewPermissionRequested, iidPermissionRequested, func(_, args unsafe.Pointer) error {
		return handler(borrowed(args, func(o comObject) PermissionRequestedEventArgs { return permissionRequestedEventArgs{o} }))
	}, nil)
}

func (w webView2) AddWebMessageReceived(handler func(WebMessageReceivedEventArgs) error) error {
	return w.addEvent(slotWebViewWebMessageReceived, webview2sys.IIDCoreWebView2WebMessageReceivedEventHandler, func(_, args unsafe.Pointer) error {
		return handler(borrowed(args, func(o comObject) WebMessageReceivedEventArgs { return webMessageReceivedEventArgs{o} }))
	}, nil)
}

func (w webView2) AddWebResourceRequested(handler func(WebResourceRequestedEventArgs) error, dropped func()) error {
	return w.addEvent(slotWebViewWebResourceRequested, webview2sys.IIDCoreWebView2WebResourceRequestedEventHandler, func(_, args unsafe.Pointer) error {
		return handler(borrowed(args, func(o comObject) WebResourceRequestedEventArgs { return webResourceRequestedEventArgs{o} }))
	}, dropped)
}

func (w webView2) AddWebResourceRequestedFilter(uri string, context int32) error {
	return w.call(slotWebViewAddFilter, uintptr(unsafe.Pointer(wide(uri))), uintptr(context))
}

func (w webView2) AsWebView2_2() (WebView2_2, error) {
	object, err := w.as(iidWebView2_2)
	return webView2_2{object}, err
}

func (w webView2) AsWebView4() (WebView4, error) {
	object, err := w.as(iidWebView4)
	return webView4{object}, err
}

func (w webView2) AsWebView10() (WebView10, error) {
	object, err := w.as(iidWebView10)
	return webView10{object}, err
}

func (w webView2) AsWebView21() (WebView21, bool) {
	object, err := w.as(iidWebView21)
	return webView21{object}, err == nil
}

func (w webView2) AsWebView22() (WebView22, bool) {
	object, err := w.as(iidWebView22)
	return webView22{object}, err == nil
}

type (
	webView2_2 struct{ comObject }
	webView4   struct{ comObject }
	webView10  struct{ comObject }
	webView21  struct{ comObject }
	webView22  struct{ comObject }
)

func (w webView2_2) CookieManager() (CookieManager, error) {
	object, err := w.object(slotWebView2CookieManager)
	return cookieManager{object}, err
}

func (w webView4) AddDownloadStarting(handler func(DownloadStartingEventArgs) error) error {
	return w.addEvent(slotWebView4DownloadStarting, webview2sys.IIDCoreWebView2DownloadStartingEventHandler, func(_, args unsafe.Pointer) error {
		return handler(borrowed(args, func(o comObject) DownloadStartingEventArgs { return downloadStartingEventArgs{o} }))
	}, nil)
}

func (w webView10) NavigateWithWebResourceRequest(request WebResourceRequest) error {
	return w.call(slotWebView2NavigateWithRequest, uintptr(request.(webResourceRequest).pointer))
}

func (w webView21) ExecuteScriptWithResult(js string, completed func(HRESULT, ExecuteScriptResult) HRESULT) error {
	return w.withHandler(slotWebView21ExecuteScript, completedHandler(iidExecuteWithResult, func(code HRESULT, result unsafe.Pointer) HRESULT {
		return completed(code, borrowed(result, func(o comObject) ExecuteScriptResult { return executeScriptResult{o} }))
	}), uintptr(unsafe.Pointer(wide(js))))
}

func (w webView22) AddWebResourceRequestedFilterWithRequestSourceKinds(uri string, context int32, sourceKinds uint32) error {
	return w.call(slotWebView22AddFilterWithSources, uintptr(unsafe.Pointer(wide(uri))), uintptr(context), uintptr(sourceKinds))
}

type executeScriptResult struct{ comObject }

func (r executeScriptResult) Succeeded() (bool, error)      { return r.bool(slotScriptResultSucceeded) }
func (r executeScriptResult) ResultAsJson() (string, error) { return r.string(slotScriptResultJSON) }

func (p profile) AsProfile2() (Profile2, error) {
	object, err := p.as(iidProfile2)
	return profile2{object}, err
}

func (p profile) AsProfile7() (Profile7, error) {
	object, err := p.as(iidProfile7)
	return profile7{object}, err
}

type profile2 struct{ comObject }

func (p profile2) ClearBrowsingDataAll(completed func(HRESULT) HRESULT) error {
	return p.withHandler(slotProfile2ClearBrowsingDataAll, completedHandler(iidClearBrowsingData, ignoreObject(completed)))
}

type profile7 struct{ comObject }

func (p profile7) AddBrowserExtension(path string, completed func(HRESULT) HRESULT) error {
	return p.withHandler(slotProfile7AddBrowserExtension, completedHandler(iidAddExtensionCompleted, ignoreObject(completed)),
		uintptr(unsafe.Pointer(widePath(path))))
}

// --- Arguments of the events ---

type navigationStartingEventArgs struct{ comObject }

func (a navigationStartingEventArgs) Uri() (string, error) {
	return a.string(slotNavigationStartingUri)
}
func (a navigationStartingEventArgs) SetCancel(cancel bool) error {
	return a.setBool(slotNavigationStartingSetCancel, cancel)
}
func (a navigationStartingEventArgs) NavigationId() (uint64, error) {
	return a.uint64(slotNavigationStartingId)
}

type contentLoadingEventArgs struct{ comObject }

func (a contentLoadingEventArgs) IsErrorPage() (bool, error) {
	return a.bool(slotContentLoadingIsErrorPage)
}
func (a contentLoadingEventArgs) NavigationId() (uint64, error) {
	return a.uint64(slotContentLoadingNavigationId)
}

type navigationCompletedEventArgs struct{ comObject }

func (a navigationCompletedEventArgs) IsSuccess() (bool, error) {
	return a.bool(slotNavigationCompletedIsSuccess)
}
func (a navigationCompletedEventArgs) WebErrorStatus() (int32, error) {
	return a.int32(slotNavigationCompletedWebErrorStatus)
}

type processFailedEventArgs struct{ comObject }

func (a processFailedEventArgs) ProcessFailedKind() (int32, error) {
	return a.int32(slotProcessFailedKind)
}

type newWindowRequestedEventArgs struct{ comObject }

func (a newWindowRequestedEventArgs) Uri() (string, error) { return a.string(slotNewWindowUri) }
func (a newWindowRequestedEventArgs) SetNewWindow(webview WebView2) error {
	return a.call(slotNewWindowSetNewWindow, uintptr(webview.(webView2).pointer))
}
func (a newWindowRequestedEventArgs) SetHandled(handled bool) error {
	return a.setBool(slotNewWindowSetHandled, handled)
}
func (a newWindowRequestedEventArgs) GetDeferral() (Deferral, error) {
	object, err := a.object(slotNewWindowGetDeferral)
	return deferral{object}, err
}
func (a newWindowRequestedEventArgs) WindowFeatures() (WindowFeatures, error) {
	object, err := a.object(slotNewWindowWindowFeatures)
	return windowFeaturesObject{object}, err
}

type windowFeaturesObject struct{ comObject }

func (f windowFeaturesObject) HasPosition() (bool, error) { return f.bool(slotFeaturesHasPosition) }
func (f windowFeaturesObject) HasSize() (bool, error)     { return f.bool(slotFeaturesHasSize) }
func (f windowFeaturesObject) Left() (uint32, error)      { return f.uint32(slotFeaturesLeft) }
func (f windowFeaturesObject) Top() (uint32, error)       { return f.uint32(slotFeaturesTop) }
func (f windowFeaturesObject) Height() (uint32, error)    { return f.uint32(slotFeaturesHeight) }
func (f windowFeaturesObject) Width() (uint32, error)     { return f.uint32(slotFeaturesWidth) }

type deferral struct{ comObject }

func (d deferral) Complete() error { return d.call(slotDeferralComplete) }

type permissionRequestedEventArgs struct{ comObject }

func (a permissionRequestedEventArgs) PermissionKind() (int32, error) {
	return a.int32(slotPermissionKind)
}
func (a permissionRequestedEventArgs) SetState(state int32) error {
	return a.call(slotPermissionSetState, uintptr(state))
}

type downloadStartingEventArgs struct{ comObject }

func (a downloadStartingEventArgs) DownloadOperation() (DownloadOperation, error) {
	object, err := a.object(slotDownloadStartingOperation)
	return downloadOperation{object}, err
}
func (a downloadStartingEventArgs) SetCancel(cancel bool) error {
	return a.setBool(slotDownloadStartingSetCancel, cancel)
}
func (a downloadStartingEventArgs) ResultFilePath() (string, error) {
	return a.string(slotDownloadStartingResultFilePath)
}
func (a downloadStartingEventArgs) SetResultFilePath(path string) error {
	return a.call(slotDownloadStartingSetResultFilePath, uintptr(unsafe.Pointer(widePath(path))))
}
func (a downloadStartingEventArgs) SetHandled(handled bool) error {
	return a.setBool(slotDownloadStartingSetHandled, handled)
}

type downloadOperation struct{ comObject }

func (d downloadOperation) AddStateChanged(handler func(DownloadOperation) error) error {
	return d.addEvent(slotDownloadStateChanged, webview2sys.IIDCoreWebView2StateChangedEventHandler, func(sender, _ unsafe.Pointer) error {
		return handler(borrowed(sender, func(o comObject) DownloadOperation { return downloadOperation{o} }))
	}, nil)
}
func (d downloadOperation) Uri() (string, error) { return d.string(slotDownloadUri) }
func (d downloadOperation) ResultFilePath() (string, error) {
	return d.string(slotDownloadResultFilePath)
}
func (d downloadOperation) State() (int32, error) { return d.int32(slotDownloadState) }
func (d downloadOperation) InterruptReason() (int32, error) {
	return d.int32(slotDownloadInterruptReason)
}

type webMessageReceivedEventArgs struct{ comObject }

func (a webMessageReceivedEventArgs) Source() (string, error) { return a.string(slotMessageSource) }
func (a webMessageReceivedEventArgs) TryGetWebMessageAsString() (string, error) {
	return a.string(slotMessageAsString)
}

// --- Web resources ---

type webResourceRequestedEventArgs struct{ comObject }

func (a webResourceRequestedEventArgs) Request() (WebResourceRequest, error) {
	object, err := a.object(slotResourceArgsRequest)
	return webResourceRequest{object}, err
}
func (a webResourceRequestedEventArgs) SetResponse(response WebResourceResponse) error {
	return a.call(slotResourceArgsSetResponse, uintptr(response.(comObject).pointer))
}
func (a webResourceRequestedEventArgs) GetDeferral() (Deferral, error) {
	object, err := a.object(slotResourceArgsGetDeferral)
	return deferral{object}, err
}

type webResourceRequest struct{ comObject }

func (r webResourceRequest) Uri() (string, error)    { return r.string(slotRequestUri) }
func (r webResourceRequest) Method() (string, error) { return r.string(slotRequestMethod) }
func (r webResourceRequest) Content() (Stream, error) {
	object, err := r.object(slotRequestContent)
	return stream{object}, err
}
func (r webResourceRequest) Headers() (HttpRequestHeaders, error) {
	object, err := r.object(slotRequestHeaders)
	return httpRequestHeaders{object}, err
}

type httpRequestHeaders struct{ comObject }

func (h httpRequestHeaders) GetIterator() (HttpHeadersIterator, error) {
	object, err := h.object(slotHeadersGetIterator)
	return httpHeadersIterator{object}, err
}

type httpHeadersIterator struct{ comObject }

func (i httpHeadersIterator) GetCurrentHeader() (string, string, error) {
	var name, value *uint16
	if err := i.call(slotIteratorCurrent, uintptr(unsafe.Pointer(&name)), uintptr(unsafe.Pointer(&value))); err != nil {
		return "", "", err
	}
	return win32.TakeCOMString(name), win32.TakeCOMString(value), nil
}
func (i httpHeadersIterator) HasCurrentHeader() (bool, error) { return i.bool(slotIteratorHasCurrent) }
func (i httpHeadersIterator) MoveNext() (bool, error)         { return i.bool(slotIteratorMoveNext) }

type stream struct{ comObject }

func (s stream) Read(buffer []byte) (uint32, error) {
	var read uint32
	err := s.call(slotStreamRead, uintptr(unsafe.Pointer(unsafe.SliceData(buffer))), uintptr(len(buffer)), uintptr(unsafe.Pointer(&read)))
	return read, err
}

// --- Cookies ---

type cookieManager struct{ comObject }

func (m cookieManager) CreateCookie(name, value, domain, path string) (Cookie, error) {
	var out unsafe.Pointer
	if err := m.call(slotCookiesCreate, uintptr(unsafe.Pointer(wide(name))), uintptr(unsafe.Pointer(wide(value))),
		uintptr(unsafe.Pointer(wide(domain))), uintptr(unsafe.Pointer(wide(path))), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	object, err := notNil(out)
	return cookieObject{object}, err
}
func (m cookieManager) GetCookies(uri *string, completed func(HRESULT, CookieList) HRESULT) error {
	var address *uint16
	if uri != nil {
		address = wide(*uri)
	}
	return m.withHandler(slotCookiesGet, completedHandler(iidGetCookiesCompleted, func(code HRESULT, list unsafe.Pointer) HRESULT {
		return completed(code, borrowed(list, func(o comObject) CookieList { return cookieList{o} }))
	}), uintptr(unsafe.Pointer(address)))
}
func (m cookieManager) AddOrUpdateCookie(cookie Cookie) error {
	return m.call(slotCookiesAddOrUpdate, uintptr(cookie.(cookieObject).pointer))
}
func (m cookieManager) DeleteCookie(cookie Cookie) error {
	return m.call(slotCookiesDelete, uintptr(cookie.(cookieObject).pointer))
}

type cookieList struct{ comObject }

func (l cookieList) Count() (uint32, error) { return l.uint32(slotCookieListCount) }
func (l cookieList) GetValueAtIndex(index uint32) (Cookie, error) {
	var out unsafe.Pointer
	if err := l.call(slotCookieListValue, uintptr(index), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	object, err := notNil(out)
	return cookieObject{object}, err
}

type cookieObject struct{ comObject }

func (c cookieObject) Name() (string, error)   { return c.string(slotCookieName) }
func (c cookieObject) Value() (string, error)  { return c.string(slotCookieValue) }
func (c cookieObject) Domain() (string, error) { return c.string(slotCookieDomain) }
func (c cookieObject) Path() (string, error)   { return c.string(slotCookiePath) }
func (c cookieObject) Expires() (float64, error) {
	var expires float64
	err := c.call(slotCookieExpires, uintptr(unsafe.Pointer(&expires)))
	return expires, err
}
func (c cookieObject) SetExpires(expires float64) error {
	return c.setDouble(slotCookieSetExpires, expires)
}
func (c cookieObject) IsHttpOnly() (bool, error)   { return c.bool(slotCookieIsHttpOnly) }
func (c cookieObject) SetIsHttpOnly(on bool) error { return c.setBool(slotCookieSetIsHttpOnly, on) }
func (c cookieObject) SameSite() (int32, error)    { return c.int32(slotCookieSameSite) }
func (c cookieObject) SetSameSite(kind int32) error {
	return c.call(slotCookieSetSameSite, uintptr(kind))
}
func (c cookieObject) IsSecure() (bool, error)   { return c.bool(slotCookieIsSecure) }
func (c cookieObject) SetIsSecure(on bool) error { return c.setBool(slotCookieSetIsSecure, on) }
func (c cookieObject) IsSession() (bool, error)  { return c.bool(slotCookieIsSession) }
