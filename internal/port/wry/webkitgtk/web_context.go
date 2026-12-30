// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webkitgtk/web_context.rs. As Tauri has it, with the feature linux-body.

package webkitgtk

import (
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/rustpath"
	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/wry"
)

// paths are those of Linux, also where the tests run on another system.
const paths = rustpath.Unix

// The version of the crate, which the automation session reports.
const pkgName, versionMajor, versionMinor, versionPatch = "wry", 0, 57, 4

// Factory makes the contexts of this package, for wry.SetWebContextFactory.
type Factory struct{}

var _ wry.WebContextFactory = Factory{}

// WebContextImpl is WebContextImpl. It is made on the thread of GTK. If that failed, every web view that is to
// use it gets the error.
//
// Copies of the value are the same context: what it owns is behind one pointer, so it is given back once. Rust
// forbids the copy. The zero value is a closed context.
type WebContextImpl struct{ *webContextImpl }

type webContextImpl struct {
	context      ID // owned
	automation   bool
	ownDownloads bool
	appInfo      ID // owned; Option<ApplicationInfo>, until it is registered

	// What the closures of register_automation own upstream. They live here, because the web view in them holds
	// the context, which holds the closures.
	automationInfo, automationView ID // owned

	err error
}

// New is WebContextImpl::new.
func (Factory) New(dataDirectory *string) wry.WebContextImpl {
	if err := ready(); err != nil {
		return &WebContextImpl{&webContextImpl{err: err}}
	}
	var dataManager ID
	if dataDirectory != nil {
		directory := lossy(*dataDirectory)
		dataManager = sys.NewWebsiteDataManager(directory)
		defer sys.Unref(dataManager)
		if cookieManager := sys.DataManagerCookieManager(dataManager); cookieManager != 0 {
			sys.CookieManagerSetTextStorage(cookieManager, lossy(paths.Join(*dataDirectory, "cookies")))
		}
	}
	return createContext(sys.NewWebContext(dataManager))
}

// NewEphemeral is WebContextImpl::new_ephemeral.
func (Factory) NewEphemeral() wry.WebContextImpl {
	if err := ready(); err != nil {
		return &WebContextImpl{&webContextImpl{err: err}}
	}
	return createContext(sys.NewEphemeralWebContext())
}

// createContext is create_context. It takes the context over.
func createContext(context ID) *WebContextImpl {
	sys.ContextSetAutomationAllowed(context, false)
	return &WebContextImpl{&webContextImpl{
		context: context,
		// e.g. wry 0.9.4
		appInfo: sys.NewApplicationInfo(pkgName, versionMajor, versionMinor, versionPatch),
	}}
}

// SetAllowsAutomation is set_allows_automation.
func (c *WebContextImpl) SetAllowsAutomation(flag bool) {
	if c.usable() != nil {
		return
	}
	c.automation = flag
	sys.ContextSetAutomationAllowed(c.context, flag)
}

// SwapsProcesses reports whether WebKit starts another web process for a page of another site. Not part of wry,
// which never sets this, so it is the default of WebKitGTK 4.1: no. It is read from the context, and cannot be
// changed once that is made.
func (c *WebContextImpl) SwapsProcesses() (bool, error) {
	if err := c.usable(); err != nil {
		return false, err
	}
	return sys.ContextSwapsProcesses(c.context), nil
}

func (c *WebContextImpl) setWebExtensionsDirectory(path string) {
	sys.ContextSetWebExtensionsDirectory(c.context, lossy(path))
}

func (c *WebContextImpl) usable() error {
	if err := ready(); err != nil {
		return err
	}
	if c.webContextImpl == nil {
		return ErrContextClosed
	}
	if c.err != nil {
		return c.err
	}
	if c.context == 0 {
		return ErrContextClosed
	}
	return nil
}

// Close is the drop of the context. The web views that use it go on: they hold the WebKit context, and with it
// the schemes and the download handlers. wry.WebContext has no Close of its own; it is reached through OS.
func (c *WebContextImpl) Close() error {
	if err := ready(); err != nil {
		return err
	}
	if c.webContextImpl == nil {
		return nil
	}
	if c.appInfo != 0 {
		sys.ApplicationInfoUnref(take(&c.appInfo))
	}
	if c.automationInfo != 0 {
		sys.ApplicationInfoUnref(take(&c.automationInfo))
	}
	sys.Unref(take(&c.automationView))
	sys.Unref(take(&c.context))
	return nil
}

func take(field *ID) ID {
	id := *field
	*field = 0
	return id
}

// osOf returns the half of the context that belongs to this package.
func osOf(c *wry.WebContext) (*WebContextImpl, error) {
	impl, ok := c.OS().(*WebContextImpl)
	if !ok || impl == nil {
		return nil, ErrContextClosed
	}
	return impl, impl.usable()
}

// webviewIDs is what upstream puts under "webview_id" into the data of the GObject. An entry goes with Close,
// before the address can be used again.
var webviewIDs = map[ID]string{}

// schemeRequest is a request that has not been answered: MainThreadRequest, which the responder owns upstream.
type schemeRequest struct {
	request ID // owned
	view    ID // only to compare; 0 if there was none
}

// schemeRequests are the requests that have not been answered. Go does not see that an application has
// dropped a responder, so they are held here, and given back when the web view is closed. For the thread of
// GTK only.
//
// A web view that was destroyed with its parent, but not closed, keeps its requests. An answer then goes to
// WebKit, as upstream: the reference held here keeps the request alive, and WebKit drops an answer that no page
// waits for.
var schemeRequests = map[*schemeRequest]struct{}{}

// claim transfers the registry's reference to the caller, like the move of
// MainThreadRequest into the FnOnce upstream. Finish can reenter Close or
// another answer. Neither may take the request while WebKit is using it.
func (r *schemeRequest) claim() bool {
	if _, ok := schemeRequests[r]; !ok {
		return false
	}
	delete(schemeRequests, r)
	return true
}

func forgetSchemeRequests(view ID) {
	for r := range schemeRequests {
		if r.view == view && r.claim() {
			sys.Unref(r.request)
		}
	}
}

// registerURIScheme is register_uri_scheme. The handler belongs to the WebKit context: it serves every web view of
// it, those that come later too, and goes on after the web view that brought it was closed.
func registerURIScheme(c *wry.WebContext, name string, handler wry.CustomProtocolHandler) error {
	impl, err := osOf(c)
	if err != nil {
		return err
	}
	if err := c.RegisterCustomProtocol(name); err != nil {
		return err
	}
	// Enable secure context
	security := sys.ContextSecurityManager(impl.context)
	if security == 0 {
		return wry.MissingManagerError{}
	}
	sys.SecurityRegisterSecure(security, name)
	sys.ContextRegisterURIScheme(impl.context, name, func(request ID) { serve(request, handler) })
	return nil
}

// serve is the closure of register_uri_scheme.
func serve(request ID, handler wry.CustomProtocolHandler) {
	uri, ok := sys.SchemeRequestURI(request)
	if !ok {
		sys.SchemeRequestFinishFileError(request, "Could not get uri.")
		return
	}
	view := sys.SchemeRequestWebView(request)
	httpRequest, err := readRequest(request, view, uri)
	if err != nil {
		sys.SchemeRequestFinishURIError(request, "Internal server error: could not create request.")
		return
	}

	r := &schemeRequest{request: sys.Ref(request), view: view}
	schemeRequests[r] = struct{}{}
	defer func() {
		if p := recover(); p != nil {
			// Upstream aborts. The page gets an error instead of waiting for ever.
			slog.Error("wry: panic in a custom protocol handler", "panic", p)
			if r.claim() {
				defer sys.Unref(r.request)
				sys.SchemeRequestFinishURIError(request, "Internal server error: the handler panicked.")
			}
		}
	}()
	handler(webviewIDs[r.view], httpRequest, wry.NewRequestAsyncResponder(r.respond))
}

// readRequest makes the request for the application.
//
// Upstream quirk: a name that comes more than once keeps its last value only.
func readRequest(request, view ID, uri string) (wry.Request[[]byte], error) {
	builder := withPage(http.NewRequestBuilder().URI(uri).Method("GET"), view)
	if method, ok := sys.SchemeRequestMethod(request); ok {
		builder = builder.Method(method)
	}
	req, err := http.BuildRequest(builder, sys.SchemeRequestBody(request))
	if err != nil {
		return req, err
	}
	// BuildRequest isolates the finished request from earlier HeadersMut
	// references. Populate its own table directly so the WebKit headers
	// are parsed once and need no intermediate copy.
	headers := req.Headers
	sys.SchemeRequestHeaders(request, func(key, text string) {
		name, err := http.ParseHeaderName(key)
		if err != nil {
			return
		}
		if value, err := http.ParseHeaderValue(text); err == nil {
			// The native iterator has no size hint. Reserve the common
			// fetch header set once, only for nonempty requests.
			if headers.KeysLen() == 0 {
				headers.ReserveKeys(8)
			}
			_, _, _ = headers.TryInsert(name, value)
		}
	})
	return req, nil
}

// respond is the responder: MainContext::invoke. On the thread of GTK the answer goes out at once, from another
// one with the next idle turn of the loop.
func (r *schemeRequest) respond(response wry.Response[[]byte]) {
	if sys.IsMainThread() {
		r.finish(response)
		return
	}
	if err := sys.Idle(func() {
		defer recoverCallback("custom protocol response")
		r.finish(response)
	}); err != nil {
		slog.Error("wry: custom protocol response not sent", "err", err)
	}
}

func (r *schemeRequest) finish(response wry.Response[[]byte]) {
	if !r.claim() {
		return
	}
	defer sys.Unref(r.request)
	var contentType *string
	var headers [][2]string
	if response.Headers != nil {
		if value, ok := response.Headers.GetStr("content-type"); ok {
			if s, err := value.ToStr(); err == nil {
				contentType = &s
			}
		}
		headers = headerPairs(response.Headers)
	}
	sys.SchemeRequestFinish(r.request, response.Body, uint32(response.Status.Uint16()), contentType, headers)
}

// headerPairs is how load_uri and load_url_with_headers read a HeaderMap.
func headerPairs(headers *wry.HeaderMap) (pairs [][2]string) {
	if n := headers.Len(); n > 0 {
		pairs = make([][2]string, 0, n)
	}
	for name, h := range headers.All() {
		value, _ := h.ToStr() // "" if it is not ASCII
		pairs = append(pairs, [2]string{name.String(), value})
	}
	return pairs
}

// loadURI is load_uri.
func loadURI(webview ID, uri string, headers *wry.HeaderMap) {
	if headers != nil {
		sys.ViewLoadRequest(webview, uri, headerPairs(headers))
	} else {
		sys.ViewLoadURI(webview, uri)
	}
}

// registerAutomation is register_automation: only the first web view of the context is ever used.
//
// The session takes over a reference to the web view. The webkit2gtk crate passes none, so WebKit gives back
// one that nobody added.
func (c *WebContextImpl) registerAutomation(webview ID) {
	if !c.automation || c.appInfo == 0 {
		return
	}
	c.automationInfo, c.automationView = take(&c.appInfo), sys.Ref(webview)
	sys.OnAutomationStarted(c.context, func(session ID) {
		defer recoverCallback("automation-started")
		if c.automationInfo == 0 {
			return
		}
		sys.SessionSetApplicationInfo(session, c.automationInfo)

		// We do **NOT** support arbitrarily creating new webviews.
		// To support this in the future, we would need a way to specify the
		// default WindowBuilder to use to create the window it will use, and
		// possibly "default" webview attributes. Difficulty comes in for controlling
		// the owned Window that would need to be used.
		//
		// Instead, we just pass the first created webview.
		sys.OnCreateWebView(session, func() ID { return sys.Ref(c.automationView) })
	})
}

// registerDownloadHandler is register_download_handler.
//
// Upstream quirks: the handlers belong to the context, so they get the downloads of every web view of it, also
// after their own web view was closed. The first web view decides where a file goes, all are told that it is
// done. Gouri can ask for downloads of the originating view only.
func (c *WebContextImpl) registerDownloadHandler(started func(string, *string) bool, completed func(string, *string, bool), view ID, own bool, reason func(uri, message string)) {
	handle := func(download ID) {
		defer recoverCallback("download-started")
		// Failure belongs to this download, not every download in the context.
		failed := false
		sys.OnDecideDestination(download, func(suggested string) (handled bool) {
			defer func() {
				if !handled { // the handler panicked, which aborts upstream; without an answer WebKit would save the file
					sys.DownloadCancel(download)
					handled = true
				}
			}()
			defer recoverCallback("decide-destination")
			if uri, ok := sys.DownloadURI(download); ok && started != nil {
				destination := downloadDestination(uri, suggested)
				if started(uri, &destination) {
					sys.DownloadSetDestination(download, lossy(destination))
				} else {
					sys.DownloadCancel(download)
				}
			}
			// TODO: check if we may also need `false`
			return true
		})
		sys.OnDownloadFailed(download, func(e *native.Error) {
			defer recoverCallback("failed")
			failed = true
			if uri, ok := sys.DownloadURI(download); ok && reason != nil {
				reason(uri, e.Message)
			}
		})
		if completed != nil {
			sys.OnDownloadFinished(download, func() {
				defer recoverCallback("finished")
				uri, ok := sys.DownloadURI(download)
				if !ok {
					return
				}
				var path *string
				if !failed {
					if destination, ok := sys.DownloadDestination(download); ok {
						path = &destination
					}
				}
				completed(uri, path, !failed)
			})
		}
	}
	if own {
		handle = c.ownDownloadHandler(view, handle)
	}
	if handle != nil {
		sys.OnDownloadStarted(c.context, handle)
	}
}

// downloadDestination is what upstream proposes to the handler.
//
// Upstream quirk: the number of a second file comes before the first dot of the name, so archive.tar.gz
// becomes "archive (1).tar.gz", and v1.2.txt becomes "v1 (1).2.txt".
func downloadDestination(uri, suggested string) string {
	resolver := path.NewPathResolver("", "")
	resolver.Env.GOOS = "linux" // also where the tests run on another system
	destination, err := resolver.DownloadDir()
	if err != nil {
		destination, _ = os.Getwd()
	}
	name, ext := suggested, ""
	if i := strings.IndexByte(suggested, '.'); i >= 0 {
		name, ext = suggested[:i], suggested[i:]
	}

	// For `data:` downloads, webkitgtk will suggest to use the raw data as the filename if the dev provided no name,
	// for example `"data:attachment/text,sometext"` will result in `text,sometext` but longer data URLs will
	// result in a cut-off filename, which makes it hard to predict reliably.
	// TODO: If this keeps causing problems, just remove it and use whatever file name webkitgtk suggests.
	if strings.HasPrefix(uri, "data:") {
		if _, stripped, ok := strings.Cut(uri, "/"); ok {
			if stripped, _, ok := strings.Cut(stripped, ","); ok && strings.HasPrefix(name, stripped+",") {
				name = "Unknown"
			}
		}
	}

	paths.Push(&destination, name+ext)

	// WebView2 does not overwrite files but appends numbers
	for counter := 1; exists(destination); counter++ {
		paths.SetFileName(&destination, name+" ("+strconv.Itoa(counter)+")"+ext)
	}
	return destination
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
