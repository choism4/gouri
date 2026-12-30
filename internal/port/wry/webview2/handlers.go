// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/mod.rs, the second half: attach_handlers,
// attach_ipc_handler, attach_custom_protocol_handler, the permission handlers of
// init_webview, scripts, extensions and load_url_with_headers. See doc.go for who
// owns what.

package webview2

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// ipcScript is the script of attach_ipc_handler (1000).
const ipcScript = `Object.defineProperty(window, 'ipc', { value: Object.freeze({ postMessage: s => window.chrome.webview.postMessage(s) }) });`

// handlers is Handlers of upstream.
type handlers struct{ sys Sys }

// NewHandlers returns the functions of mod.rs. A Host without Handlers uses them.
func NewHandlers(sys Sys) Handlers { return handlers{sys} }

// AttachHandlers is attach_handlers (721).
func (h handlers) AttachHandlers(hwnd HWND, webview WebView2, attributes *wry.WebViewAttributes, env Environment) error {
	dispatcher := dispatcherOf(h.sys, hwnd)
	if dispatcher == nil {
		return ErrWebViewClosed
	}

	// Close container HWND when `window.close` is called in JS
	if err := webview.AddWindowCloseRequested(dispatcher.life.destroy); err != nil {
		return err
	}

	// Document title changed handler
	if handler := attributes.DocumentTitleChangedHandler; handler != nil {
		attributes.DocumentTitleChangedHandler = nil
		if err := webview.AddDocumentTitleChanged(func(webview WebView2) error {
			if webview == nil {
				return nil
			}
			defer Retain(webview).Release()
			title, err := webview.DocumentTitle()
			if err != nil {
				return err
			}
			handler(title)
			return nil
		}); err != nil {
			return err
		}
	}

	// Page load handler
	if handler := attributes.OnPageLoadHandler; handler != nil {
		attributes.OnPageLoadHandler = nil
		report := func(event wry.PageLoadEvent) func(WebView2) error {
			return func(webview WebView2) error {
				if webview == nil {
					return nil
				}
				defer Retain(webview).Release()
				url, err := webview.Source() // url_from_webview (1542)
				if err != nil {
					return err
				}
				handler(event, url)
				return nil
			}
		}
		started := report(wry.PageLoadStarted)
		if err := webview.AddContentLoading(func(webview WebView2, args ContentLoadingEventArgs) error {
			if tell := attributes.Extension.NavigationCommitted; tell != nil && args != nil {
				id, _ := args.NavigationId()
				tell(id)
			}
			return started(webview)
		}); err != nil {
			return err
		}
		finished := report(wry.PageLoadFinished)
		if err := webview.AddNavigationCompleted(func(webview WebView2, args NavigationCompletedEventArgs) error {
			tellFailure(attributes.Extension.PageLoadFailed, webview, args)
			return finished(webview)
		}); err != nil {
			return err
		}
	}

	if tell := attributes.Extension.ProcessTerminated; tell != nil {
		if err := webview.AddProcessFailed(func(args ProcessFailedEventArgs) error { return processFailed(args, tell) }); err != nil {
			return err
		}
	}

	// Navigation handler
	if handler := attributes.NavigationHandler; handler != nil {
		attributes.NavigationHandler = nil
		if err := webview.AddNavigationStarting(func(args NavigationStartingEventArgs) error {
			if args == nil {
				return nil
			}
			defer Retain(args).Release()
			uri, err := args.Uri()
			if err != nil {
				return err
			}
			if tell := attributes.Extension.NavigationStarted; tell != nil {
				id, _ := args.NavigationId()
				tell(id, uri)
			}
			return args.SetCancel(!handler(uri))
		}); err != nil {
			return err
		}
	}

	// New window handler
	handler := attributes.NewWindowReqHandler
	attributes.NewWindowReqHandler = nil
	if tell := attributes.Extension.Navigating; tell != nil && handler != nil {
		// Gouri reports the click when the deferred handler runs.
		open := handler
		handler = func(uri string, features wry.NewWindowFeatures) wry.NewWindowResponse {
			tell(wry.Navigation{NewWindow: true, Type: wry.NavigationLinkClicked})
			return open(uri, features)
		}
	}
	if err := attachNewWindowHandler(webview, handler, Retain(env), dispatcher); err != nil {
		return err
	}
	dispatcher.attach(nil)

	// Download handler
	if attributes.DownloadStartedHandler != nil || attributes.DownloadCompletedHandler != nil {
		started, completed := attributes.DownloadStartedHandler, withReason(attributes.DownloadCompletedHandler, attributes.Extension.DownloadFailed)
		attributes.DownloadStartedHandler, attributes.DownloadCompletedHandler = nil, nil

		webview4, err := webview.AsWebView4()
		if err != nil {
			return err
		}
		defer webview4.Release()
		return webview4.AddDownloadStarting(func(args DownloadStartingEventArgs) error {
			if args == nil {
				return nil
			}
			defer Retain(args).Release()
			return downloadStarting(args, started, completed)
		})
	}
	return nil
}

// --- New windows (809-903) ---

// newWindowRequest is what the function that upstream dispatches has moved in.
type newWindowRequest struct {
	args     Owned[NewWindowRequestedEventArgs]
	deferral Owned[Deferral]
	webview  Owned[WebView2]
	env      Owned[Environment]
	uri      string
	features wry.NewWindowFeatures
}

func (r *newWindowRequest) release() {
	r.args.Release()
	r.deferral.Release()
	r.webview.Release()
	r.env.Release()
}

// attachNewWindowHandler takes over env, for the handler.
func attachNewWindowHandler(webview WebView2, handler func(string, wry.NewWindowFeatures) wry.NewWindowResponse, env Owned[Environment], dispatcher *dispatcher) error {
	return webview.AddNewWindowRequested(func(webview WebView2, args NewWindowRequestedEventArgs) error {
		if args == nil {
			return nil
		}
		defer Retain(args).Release()
		// The handler can be dropped in the calls below, and env with it.
		env := env.Clone()
		defer env.Release()
		if handler == nil || webview == nil { // upstream panics without a sender
			return args.SetHandled(true)
		}
		uri, err := args.Uri()
		if err != nil {
			return err
		}
		size, position := windowFeatures(args)
		deferral, err := args.GetDeferral()
		if err != nil {
			return err
		}
		request := &newWindowRequest{
			args:     Retain(args),
			deferral: Own(deferral),
			webview:  Retain(webview),
			env:      env.Clone(),
			uri:      uri,
			features: wry.NewWindowFeatures{Size: size, Position: position},
		}
		// Use `dispatch_handler` to schedule the run on the message loop after this callback completes,
		// this is needed for `new_window_req_handler` to create new webviews for `NewWindowResponse::Create`
		// or it will deadlock, see https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/threading-model#reentrancy
		dispatcher.post(func() { request.run(handler) }, request.release)
		return nil
	}, env.Release)
}

// windowFeatures reads the features. Upstream ignores every error.
func windowFeatures(args NewWindowRequestedEventArgs) (size *wry.LogicalSize, position *tao.LogicalPosition) {
	features, err := args.WindowFeatures()
	if err != nil {
		return nil, nil
	}
	defer features.Release()
	if has, _ := features.HasPosition(); has {
		left, _ := features.Left()
		top, _ := features.Top()
		position = &tao.LogicalPosition{X: float64(left), Y: float64(top)}
	}
	if has, _ := features.HasSize(); has {
		width, _ := features.Width()
		height, _ := features.Height()
		size = &wry.LogicalSize{Width: float64(width), Height: float64(height)}
	}
	return size, position
}

// run asks the application and completes the deferral, once. The window can be gone by the
// end; the objects are not, and their methods only fail then.
func (r *newWindowRequest) run(handler func(string, wry.NewWindowFeatures) wry.NewWindowResponse) {
	defer r.release()
	var response wry.NewWindowResponse
	defer func() { // also if the handler panics, which would end the process upstream
		args := r.args.Get()
		switch response := response.(type) {
		case wry.NewWindowResponseAllow:
			_ = args.SetHandled(false)
		case wry.NewWindowResponseCreate:
			_ = args.SetHandled(true)
			if webview, ok := response.WebView.(Owned[WebView2]); ok && !webview.IsEmpty() {
				_ = args.SetNewWindow(webview.Get())
				defer webview.Release()
			}
		default:
			_ = args.SetHandled(true)
		}
		_ = r.deferral.Get().Complete()
	}()
	r.features.Opener = wry.NewWindowOpener{WebView: r.webview.Get(), Environment: r.env.Get()}
	response = handler(r.uri, r.features)
}

// --- Downloads (905-989) ---

func downloadStarting(args DownloadStartingEventArgs, started func(string, *string) bool, completed downloadCompleted) error {
	operation, err := args.DownloadOperation()
	if err != nil {
		return err
	}
	defer operation.Release()
	uri, err := operation.Uri()
	if err != nil {
		return err
	}

	if completed != nil {
		operation, err := args.DownloadOperation()
		if err != nil {
			return err
		}
		defer operation.Release()
		if err := operation.AddStateChanged(func(operation DownloadOperation) error {
			if operation == nil {
				return nil
			}
			defer Retain(operation).Release()
			return downloadStateChanged(operation, completed)
		}); err != nil {
			return err
		}
	}

	if started != nil {
		path, err := args.ResultFilePath()
		if err != nil {
			return err
		}
		if !started(uri, &path) {
			return args.SetCancel(true)
		}
		if err := args.SetResultFilePath(simplified(path)); err != nil {
			return err
		}
		return args.SetHandled(true)
	}
	return nil
}

func downloadStateChanged(operation DownloadOperation, completed downloadCompleted) error {
	state, err := operation.State()
	if err != nil || state == COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS {
		return err
	}
	uri, err := operation.Uri()
	if err != nil {
		return err
	}
	success := state == COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED
	var path *string
	if success {
		result, err := operation.ResultFilePath()
		if err != nil {
			return err
		}
		path = &result
	}
	completed(operation, uri, path, success)
	return nil
}

// --- IPC (993) ---

// AttachIPCHandler is attach_ipc_handler. ICoreWebView2.add_WebMessageReceived
// delivers messages from the top-level document only (iframe messages go to
// ICoreWebView2Frame2.add_WebMessageReceived), as documented by Microsoft Learn
// and verified on real WebView2 by TestNativeMessageSources and
// TestNativeWebMessageSenderProof. The Source of the event is the loaded
// document address. Messages with an empty or unreadable Source are dropped.
func (h handlers) AttachIPCHandler(webview WebView2, handler func(wry.Request[string]), stopped func() bool) error {
	if err := h.AddScriptToExecuteOnDocumentCreated(webview, ipcScript, stopped); err != nil {
		return err
	}
	return webview.AddWebMessageReceived(func(args WebMessageReceivedEventArgs) error {
		if args == nil {
			return nil
		}
		defer Retain(args).Release()
		url, err := args.Source()
		if err != nil {
			return err
		}
		if url == "" {
			return nil
		}
		js, err := args.TryGetWebMessageAsString()
		if err != nil {
			return err
		}
		if strings.HasPrefix(js, "PROBE371:") {
			_, _ = fmt.Fprintf(os.Stderr, "[%s] WMR %s\n", time.Now().Format("15:04:05.000"), js)
			return nil
		}
		if request, err := porthttp.BuildRequest(porthttp.NewRequestBuilder().URI(url), js); err == nil {
			request.Extensions.Insert(wry.RequestSender{URL: url, ThisWebView: true, MainFrame: true})
			handler(request)
		}
		return nil
	})
}

// --- Custom protocols (1045) ---

// protocolRequest is a web resource request that waits for its answer. The upstream
// responder owns these objects. Here the dispatcher does, as the responder may be
// used, or forgotten, on any thread.
type protocolRequest struct {
	env      Owned[Environment]
	args     Owned[WebResourceRequestedEventArgs]
	deferral Owned[Deferral] // empty if GetDeferral failed
}

func (r *protocolRequest) release() {
	r.args.Release()
	r.deferral.Release()
	r.env.Release()
}

// AttachCustomProtocolHandler is attach_custom_protocol_handler.
//
// Upstream quirk: the order in which protocols are looked at is random, which only
// matters if one is another with a dot and more after it.
func (h handlers) AttachCustomProtocolHandler(webview WebView2, env Environment, hwnd HWND, webviewID, httpOrHTTPS string, attributes *wry.WebViewAttributes) error {
	dispatcher := dispatcherOf(h.sys, hwnd)
	if dispatcher == nil {
		return ErrWebViewClosed
	}
	filters := make([]string, 0, len(attributes.CustomProtocols))
	schemes := attributes.Extension.Schemes
	for name := range attributes.CustomProtocols {
		// WebView2 supports non-standard protocols only on Windows 10+, so we have to use this workaround
		// See https://github.com/MicrosoftEdge/WebView2Feedback/issues/73
		filters = append(filters, wry.WorkAroundURIPrefix(httpOrHTTPS, name)+"*")
		if slices.Contains(schemes, name) {
			filters = append(filters, wry.OriginalURIPrefix(name)+"*")
		}
	}
	for _, filter := range filters {
		// If WebView2 version is high enough, use the new API to add the filter to allow Shared Workers and
		// iframes to work with custom protocols
		// See https://github.com/MicrosoftEdge/WebView2Feedback/issues/1114
		var err error
		if webview22, ok := webview.AsWebView22(); ok {
			err = webview22.AddWebResourceRequestedFilterWithRequestSourceKinds(filter,
				COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL, COREWEBVIEW2_WEB_RESOURCE_REQUEST_SOURCE_KINDS_ALL)
			webview22.Release()
		} else {
			// Fallback to the old API
			err = webview.AddWebResourceRequestedFilter(filter, COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)
		}
		if err != nil {
			return err
		}
	}

	protocols := attributes.CustomProtocols
	attributes.CustomProtocols = nil
	mainThread := h.sys.GetCurrentThreadId()
	owned := Retain(env)
	if err := webview.AddWebResourceRequested(func(args WebResourceRequestedEventArgs) error {
		if args == nil {
			return nil
		}
		defer Retain(args).Release()
		env := owned.Clone()
		defer env.Release()
		return h.webResourceRequested(args, env.Get(), dispatcher, mainThread, webviewID, httpOrHTTPS, protocols, schemes)
	}, owned.Release); err != nil {
		return err
	}
	dispatcher.attach(nil)
	return nil
}

func (h handlers) webResourceRequested(args WebResourceRequestedEventArgs, env Environment, dispatcher *dispatcher, mainThread uint32,
	webviewID, httpOrHTTPS string, protocols map[string]wry.CustomProtocolHandler, schemes []string) error {
	webviewRequest, err := args.Request()
	if err != nil {
		return err
	}
	defer webviewRequest.Release()
	uri, err := webviewRequest.Uri()
	if err != nil {
		return err
	}
	if strings.Contains(uri, "gate4_obs") {
		_, _ = fmt.Fprintf(os.Stderr, "[%s] WRR-enter %s\n", time.Now().Format("15:04:05.000"), uri)
	}
	for protocol, handler := range protocols {
		own := slices.Contains(schemes, protocol) && strings.HasPrefix(uri, wry.OriginalURIPrefix(protocol))
		if !own && !wry.IsWorkAroundURI(uri, httpOrHTTPS, protocol) {
			continue
		}
		request, err := prepareRequest(httpOrHTTPS, protocol, webviewRequest, uri)
		if err != nil {
			response, err := prepareWebRequestErr(env, err)
			if err != nil {
				return err
			}
			defer response.Release()
			return args.SetResponse(response)
		}

		pending := &protocolRequest{env: Retain(env), args: Retain(args)}
		if deferral, err := args.GetDeferral(); err == nil {
			pending.deferral = Own(deferral)
		}
		if dispatcher.life.gone { // the calls above can let the window end
			pending.release()
			return nil
		}
		dispatcher.requests[pending] = struct{}{}
		handler(webviewID, request, wry.NewRequestAsyncResponder(func(response wry.Response[[]byte]) {
			if h.sys.GetCurrentThreadId() == mainThread {
				dispatcher.answer(pending, response)
			} else {
				dispatcher.post(func() { dispatcher.answer(pending, response) }, nil)
			}
		}))
		return nil
	}
	return nil
}

// answer is the closure handler of async_responder (1124).
func (d *dispatcher) answer(request *protocolRequest, response wry.Response[[]byte]) {
	if _, ok := d.requests[request]; !ok {
		return // the window has ended
	}
	delete(d.requests, request)
	defer request.release()
	native, err := prepareWebRequestResponse(request.env.Get(), response)
	if err != nil {
		native, err = prepareWebRequestErr(request.env.Get(), err)
	}
	if err == nil {
		_ = request.args.Get().SetResponse(native)
		native.Release()
	}
	if !request.deferral.IsEmpty() {
		_ = request.deferral.Get().Complete()
	}
	_, _ = fmt.Fprintf(os.Stderr, "[%s] WRR-done\n", time.Now().Format("15:04:05.000"))
}

// prepareRequest is prepare_request (1172).
func prepareRequest(httpOrHTTPS, protocol string, webviewRequest WebResourceRequest, uri string) (wry.Request[[]byte], error) {
	var none wry.Request[[]byte]
	request := porthttp.NewRequestBuilder()

	// Request method (GET, POST, PUT etc..)
	method, err := webviewRequest.Method()
	if err != nil {
		return none, intoError(err)
	}
	request.Method(method)

	// Get all headers from the request
	if err := readHeaders(webviewRequest, request); err != nil {
		return none, intoError(err)
	}

	// Get the body if available
	body := []byte{}
	if content, err := webviewRequest.Content(); err == nil {
		defer content.Release()
		var buffer [1024]byte
		for {
			read, err := content.Read(buffer[:])
			if err != nil {
				return none, intoError(err)
			}
			if read == 0 {
				break
			}
			body = append(body, buffer[:read]...)
		}
	}

	// Undo the protocol workaround when giving path to resolver
	path := uri
	if wry.IsWorkAroundURI(uri, httpOrHTTPS, protocol) { // not one of wry.Extension.Schemes
		path = wry.RevertURIWorkAround(uri, httpOrHTTPS, protocol)
	}

	result, err := porthttp.BuildRequest(request.URI(path), body)
	if err != nil {
		return none, wry.HTTPError{Err: err}
	}
	return result, nil
}

func readHeaders(webviewRequest WebResourceRequest, request *porthttp.RequestBuilder) error {
	headers, err := webviewRequest.Headers()
	if err != nil {
		return err
	}
	defer headers.Release()
	iterator, err := headers.GetIterator()
	if err != nil {
		return err
	}
	defer iterator.Release()
	current, err := iterator.HasCurrentHeader()
	for err == nil && current {
		var name, value string
		if name, value, err = iterator.GetCurrentHeader(); err != nil {
			break
		}
		request.Header(name, value)
		current, err = iterator.MoveNext()
	}
	return err
}

// headersText is headers_map (1251, 2004): the values that are not visible ASCII are left
// out.
func headersText(headers *wry.HeaderMap) string {
	var text strings.Builder
	for _, header := range headers.Iter() {
		if value, err := header.Value.ToStr(); err == nil {
			text.WriteString(header.Name.String() + ": " + value + "\n")
		}
	}
	return text.String()
}

// prepareWebRequestResponse is prepare_web_request_response (1239).
func prepareWebRequestResponse(env Environment, response wry.Response[[]byte]) (WebResourceResponse, error) {
	status, ok := response.Status.CanonicalReason()
	if !ok {
		status = "OK"
	}
	return env.CreateWebResourceResponse(response.Body, int32(response.Status.Uint16()), status, headersText(response.Headers))
}

// prepareWebRequestErr is prepare_web_request_err (1269). The text of the error is in the
// place of the headers.
func prepareWebRequestErr(env Environment, err error) (WebResourceResponse, error) {
	return env.CreateWebResourceResponse(nil, 400, "Bad Request", err.Error())
}

// --- Permissions (555-633) ---

// AttachClipboardPermission allows the page to read the clipboard, whoever asks.
func (h handlers) AttachClipboardPermission(webview WebView2) error {
	return webview.AddPermissionRequested(func(args PermissionRequestedEventArgs) error {
		if args == nil {
			return nil
		}
		defer Retain(args).Release()
		kind, err := args.PermissionKind()
		if err != nil || kind != COREWEBVIEW2_PERMISSION_KIND_CLIPBOARD_READ {
			return err
		}
		return args.SetState(COREWEBVIEW2_PERMISSION_STATE_ALLOW)
	})
}

// AttachPermissionHandler reports the kind only. WebView2 also has the address of who asks
// and whether the user did something, which upstream does not read.
func (h handlers) AttachPermissionHandler(webview WebView2, handler func(wry.PermissionKind) wry.PermissionResponse) error {
	return webview.AddPermissionRequested(func(args PermissionRequestedEventArgs) error {
		if args == nil {
			return nil
		}
		defer Retain(args).Release()
		kind, err := args.PermissionKind()
		if err != nil {
			return err
		}
		switch handler(permissionKind(kind)) {
		case wry.PermissionResponseAllow:
			return args.SetState(COREWEBVIEW2_PERMISSION_STATE_ALLOW)
		case wry.PermissionResponseDeny:
			return args.SetState(COREWEBVIEW2_PERMISSION_STATE_DENY)
		}
		// Do nothing, let WebView2 show default prompt
		return nil
	})
}

func permissionKind(kind int32) wry.PermissionKind {
	switch kind {
	case COREWEBVIEW2_PERMISSION_KIND_MICROPHONE:
		return wry.PermissionKindMicrophone
	case COREWEBVIEW2_PERMISSION_KIND_CAMERA:
		return wry.PermissionKindCamera
	case COREWEBVIEW2_PERMISSION_KIND_GEOLOCATION:
		return wry.PermissionKindGeolocation
	case COREWEBVIEW2_PERMISSION_KIND_NOTIFICATIONS:
		return wry.PermissionKindNotifications
	case COREWEBVIEW2_PERMISSION_KIND_CLIPBOARD_READ:
		return wry.PermissionKindClipboardRead
	case COREWEBVIEW2_PERMISSION_KIND_LOCAL_FONTS:
		return wry.PermissionKindLocalFonts
	case COREWEBVIEW2_PERMISSION_KIND_OTHER_SENSORS:
		return wry.PermissionKindSensors
	case COREWEBVIEW2_PERMISSION_KIND_MIDI_SYSTEM_EXCLUSIVE_MESSAGES:
		return wry.PermissionKindMidi
	case COREWEBVIEW2_PERMISSION_KIND_MULTIPLE_AUTOMATIC_DOWNLOADS:
		return wry.PermissionKindAutomaticDownloads
	case COREWEBVIEW2_PERMISSION_KIND_FILE_READ_WRITE:
		return wry.PermissionKindFileSystemAccess
	case COREWEBVIEW2_PERMISSION_KIND_AUTOPLAY:
		return wry.PermissionKindAutoplay
	case COREWEBVIEW2_PERMISSION_KIND_WINDOW_MANAGEMENT:
		return wry.PermissionKindWindowManagement
	}
	return wry.PermissionKindOther
}

// --- Scripts, extensions, navigation ---

// AddScriptToExecuteOnDocumentCreated is the function of that name (1462).
func (h handlers) AddScriptToExecuteOnDocumentCreated(webview WebView2, js string, stopped func() bool) error {
	defer Retain(webview).Release()
	answer := &reply[struct{}]{}
	defer answer.drop()
	if err := webview.AddScriptToExecuteOnDocumentCreated(js, func(code HRESULT) HRESULT {
		return answer.invoke(func() (struct{}, error) {
			if code < 0 {
				return struct{}{}, windowsError(h.sys, code)
			}
			return struct{}{}, nil
		})
	}); err != nil {
		return err
	}
	_, err := answer.wait(h.sys, stopped)
	return err
}

// executeScript is execute_script (1477). callback runs on the thread of the web view, once,
// or never: with ExecuteScriptWithResult an error without a result is not reported.
func executeScript(webview WebView2, js string, callback func(string)) error {
	once := func(result string) {
		if function := callback; function != nil {
			callback = nil
			function(result)
		}
	}
	webview21, ok := webview.AsWebView21()
	if !ok {
		return webview.ExecuteScript(js, func(_ HRESULT, result string) HRESULT {
			once(result)
			return S_OK
		})
	}
	defer webview21.Release()
	return webview21.ExecuteScriptWithResult(js, func(code HRESULT, result ExecuteScriptResult) HRESULT {
		if result == nil {
			callback = nil
			return min(code, S_OK)
		}
		defer Retain(result).Release()
		if succeeded, err := result.Succeeded(); err == nil && succeeded {
			json, _ := result.ResultAsJson()
			once(json)
		} else {
			once("")
		}
		return S_OK
	})
}

// LoadExtensions is load_extensions (1549). The answers are ignored.
func (h handlers) LoadExtensions(webview WebView2, extensionPath string) error {
	return loadExtensions(webview, extensionPath, func(HRESULT) HRESULT { return S_OK })
}

func loadExtensions(webview WebView2, extensionPath string, completed func(HRESULT) HRESULT) error {
	webview13, err := webview.AsWebView13()
	if err != nil {
		return err
	}
	defer webview13.Release()
	base, err := webview13.Profile()
	if err != nil {
		return err
	}
	defer base.Release()
	profile, err := base.AsProfile7()
	if err != nil {
		return err
	}
	defer profile.Release()

	// Iterate over all folders in the extension path
	directory, err := os.Open(extensionPath)
	if err != nil {
		return wry.IOError{Err: err}
	}
	defer func() { _ = directory.Close() }()
	prefix := extensionPath
	if !os.IsPathSeparator(prefix[len(prefix)-1]) { // Open has refused an empty path
		prefix += string(os.PathSeparator)
	}
	for {
		entries, err := directory.ReadDir(1)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return wry.IOError{Err: err}
		}
		if err := profile.AddBrowserExtension(prefix+entries[0].Name(), completed); err != nil {
			return err
		}
	}
}

// LoadURLWithHeaders is load_url_with_headers (1998).
//
// Upstream quirk: nothing happens if the request cannot be made, for an invalid address for
// example.
func (h handlers) LoadURLWithHeaders(webview WebView2, env Environment, url string, headers *wry.HeaderMap) error {
	env9, err := env.AsEnvironment9()
	if err != nil {
		return err
	}
	defer env9.Release()
	request, err := env9.CreateWebResourceRequest(url, "GET", headersText(headers))
	if err != nil {
		return nil
	}
	defer request.Release()
	webview10, err := webview.AsWebView10()
	if err != nil {
		return err
	}
	defer webview10.Release()
	return webview10.NavigateWithWebResourceRequest(request)
}

// AttachDragDrop is the closure in new_in_hwnd (172).
func (h handlers) AttachDragDrop(hwnd HWND, controller Controller, handler func(wry.DragDropEvent) bool) *DragDropCell {
	dispatcher := dispatcherOf(h.sys, hwnd)
	if dispatcher == nil {
		return nil
	}
	// Disable file drops, so our handler can capture it
	if controller4, err := controller.AsController4(); err == nil {
		_ = controller4.SetAllowExternalDrop(false)
		controller4.Release()
	}
	return attachDragDropController(dispatcher, handler)
}
