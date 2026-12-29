//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"io"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Version is the version of the library that is loaded.
func (a *API) Version() (major, minor, micro uint32) { return a.major(), a.minor(), a.micro() }

// The context.

// NewWebsiteDataManager keeps everything below directory.
func (a *API) NewWebsiteDataManager(directory string) ID {
	set := func(v *gValue) { a.valueString(v, directory) }
	return a.construct(a.dataManagerType(),
		property{"base-cache-directory", typeString, set}, property{"base-data-directory", typeString, set})
}

// NewWebContext makes a context. manager may be 0.
func (a *API) NewWebContext(manager ID) ID {
	if manager == 0 {
		return a.construct(a.contextType())
	}
	return a.construct(a.contextType(), a.object("website-data-manager", a.dataManagerType(), manager))
}

func (a *API) NewEphemeralWebContext() ID { return a.contextEphemeral() }

// ContextSwapsProcesses is the construct property process-swap-on-cross-site-navigation-enabled.
func (a *API) ContextSwapsProcesses(ctx ID) bool {
	var v gValue
	a.valueInit(&v, typeBoolean)
	defer a.valueUnset(&v)
	a.getProperty(ctx, "process-swap-on-cross-site-navigation-enabled", &v)
	return a.valueGetBool(&v) != 0
}

func (a *API) ContextSetAutomationAllowed(ctx ID, on bool) { a.contextAutomation(ctx, gboolean(on)) }

func (a *API) ContextSetWebExtensionsDirectory(ctx ID, path string) { a.contextExtensions(ctx, path) }

func (a *API) ContextSetSystemScrollbars(ctx ID, on bool) { a.contextScrollbars(ctx, gboolean(on)) }

func (a *API) ContextWebsiteDataManager(ctx ID) ID { return a.contextDataManager(ctx) }

func (a *API) ContextSecurityManager(ctx ID) ID { return a.contextSecurity(ctx) }

func (a *API) SecurityRegisterSecure(manager ID, scheme string) { a.securityRegister(manager, scheme) }

// ContextRegisterURIScheme calls fn for every request of the scheme, as long as the context lives.
func (a *API) ContextRegisterURIScheme(ctx ID, scheme string, fn func(request ID)) {
	a.contextRegister(ctx, scheme, a.trampolines.scheme, slots.add(schemeFunc(fn)), a.trampolines.dropped)
}

// DataManagerSetProxy uses one proxy for everything.
func (a *API) DataManagerSetProxy(manager ID, uri string) {
	settings := a.proxyNew(uri, nil)
	a.dataManagerProxy(manager, 2, settings) // WEBKIT_NETWORK_PROXY_MODE_CUSTOM
	a.proxyFree(settings)
}

// DataManagerClearAll starts to delete all data of all time.
func (a *API) DataManagerClearAll(manager ID) {
	a.dataManagerClear(manager, 16383, 0, 0, 0, 0) // WEBKIT_WEBSITE_DATA_ALL
}

func (a *API) DataManagerCookieManager(manager ID) ID { return a.dataManagerCookies(manager) }

// CookieManagerSetTextStorage keeps the cookies in a text file.
func (a *API) CookieManagerSetTextStorage(manager ID, path string) {
	a.cookiesPersistent(manager, path, 0) // WEBKIT_COOKIE_PERSISTENT_STORAGE_TEXT
}

// Automation.

// NewApplicationInfo makes a WebKitApplicationInfo, which ApplicationInfoUnref gives back.
func (a *API) NewApplicationInfo(name string, major, minor, micro uint64) ID {
	info := a.appInfoNew()
	a.appInfoName(info, name)
	a.appInfoVersion(info, major, minor, micro)
	return info
}

func (a *API) ApplicationInfoUnref(info ID) { a.appInfoUnref(info) }

func (a *API) OnAutomationStarted(ctx ID, fn func(session ID)) {
	a.g.ConnectPointer(ctx, "automation-started", func(_ uintptr, session unsafe.Pointer) { fn(uintptr(session)) })
}

func (a *API) SessionSetApplicationInfo(session, info ID) { a.sessionInfo(session, info) }

// OnCreateWebView takes over the reference that fn returns.
func (a *API) OnCreateWebView(session ID, fn func() ID) {
	a.connect(session, "create-web-view", a.trampolines.createWebView, createViewFunc(fn))
}

// Downloads.

func (a *API) OnDownloadStarted(ctx ID, fn func(download ID)) {
	a.g.ConnectPointer(ctx, "download-started", func(_ uintptr, download unsafe.Pointer) { fn(uintptr(download)) })
}

// OnDecideDestination says with the result of fn whether the question is answered.
func (a *API) OnDecideDestination(download ID, fn func(suggested string) bool) {
	a.g.ConnectEvent(download, "decide-destination", func(_ uintptr, p unsafe.Pointer) int32 {
		suggested, _ := str((*byte)(p))
		return gboolean(fn(suggested))
	})
}

func (a *API) OnDownloadFailed(download ID, fn func(*Error)) {
	a.g.ConnectPointer(download, "failed", func(_ uintptr, e unsafe.Pointer) { fn(readError((*gError)(e))) })
}

// DownloadWebView is the web view that a download comes from, or 0.
func (a *API) DownloadWebView(download ID) ID { return a.downloadView(download) }

func (a *API) OnDownloadFinished(download ID, fn func()) {
	a.g.Connect(download, "finished", func(uintptr) { fn() })
}

// requestAddress is the address of a WebKitURIRequest, which may be missing.
func (a *API) requestAddress(request ID) (string, bool) {
	if request == 0 {
		return "", false
	}
	return str(a.uriRequestURI(request))
}

func (a *API) DownloadURI(download ID) (string, bool) {
	return a.requestAddress(a.downloadRequest(download))
}

func (a *API) DownloadCancel(download ID) { a.downloadCancel(download) }

func (a *API) DownloadSetDestination(download ID, path string) { a.downloadSetPath(download, path) }

func (a *API) DownloadDestination(download ID) (string, bool) {
	return str(a.downloadDestination(download))
}

// Requests of a custom scheme.

func (a *API) SchemeRequestURI(request ID) (string, bool) { return str(a.schemeURI(request)) }

func (a *API) SchemeRequestMethod(request ID) (string, bool) { return str(a.schemeMethod(request)) }

// SchemeRequestWebView is 0 if there is no web view, or it has gone.
func (a *API) SchemeRequestWebView(request ID) ID { return a.schemeView(request) }

// SchemeRequestHeaders visits the headers in their order. A name can come
// more than once. Both strings are owned by Go when passed to visit.
func (a *API) SchemeRequestHeaders(request ID, visit func(name, value string)) {
	h := a.schemeHeaders(request)
	if h == 0 {
		return
	}
	var c struct {
		iter        soupIter
		name, value *byte
	}
	a.iterInit(&c.iter, h)
	for {
		// soup_message_headers_iter_next returns a 32-bit gboolean and
		// borrows all three pointers for this call. Avoid reflection per
		// header while copying both native strings before advancing.
		more, _, _ := purego.SyscallN(uintptr(a.iterNext),
			uintptr(unsafe.Pointer(&c.iter)),
			uintptr(unsafe.Pointer(&c.name)),
			uintptr(unsafe.Pointer(&c.value)),
		)
		if int32(more) == 0 {
			return
		}
		n, _ := str(c.name)
		v, _ := str(c.value)
		visit(n, v)
	}
}

// SchemeRequestBody reads the body up to its end, or to the first error.
func (a *API) SchemeRequestBody(request ID) (body []byte) {
	stream := a.schemeBody(request)
	if stream == 0 {
		return nil
	}
	defer a.Unref(stream)
	body = readSchemeBody(schemeBodyReader{a, stream})
	if len(body) == 0 {
		return nil
	}
	return body
}

type schemeBlock [64 << 10]byte

var schemeBlocks = sync.Pool{New: func() any { return new(schemeBlock) }}

// WebKitFormDataInputStream need not supply a length. Return small reads
// directly. For large bodies, reuse fixed-size scratch blocks and assemble
// an independent slice once the size is known. No request retains a block.
func readSchemeBody(r io.Reader) []byte {
	first := make([]byte, 512)
	if n, err := io.ReadFull(r, first); err != nil {
		return first[:n]
	}
	var chunks []*schemeBlock
	total := len(first)
	for {
		part := schemeBlocks.Get().(*schemeBlock)
		n, err := io.ReadFull(r, part[:])
		total += n
		if err == nil {
			chunks = append(chunks, part)
			continue
		}
		out := make([]byte, total)
		at := copy(out, first)
		for _, chunk := range chunks {
			at += copy(out[at:], chunk[:])
			schemeBlocks.Put(chunk)
		}
		copy(out[at:], part[:n])
		schemeBlocks.Put(part)
		return out
	}
}

type schemeBodyReader struct {
	api    *API
	stream ID
}

func (r schemeBodyReader) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	// g_input_stream_read_all fills the block or reports a short read at
	// EOF or the first error. GIO always sets bytes_read, including on
	// failure. As in wry, retain that prefix and discard the native error.
	var n uintptr
	purego.SyscallN(uintptr(r.api.streamReadAll), r.stream,
		uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&n)), 0, 0)
	runtime.KeepAlive(b)
	if n < uintptr(len(b)) {
		return int(n), io.EOF
	}
	return len(b), nil
}

// SchemeRequestFinishURIError answers with G_URI_ERROR_FAILED.
func (a *API) SchemeRequestFinishURIError(request ID, message string) {
	a.finishError(request, a.uriQuark(), message)
}

// SchemeRequestFinishFileError answers with G_FILE_ERROR_EXIST.
func (a *API) SchemeRequestFinishFileError(request ID, message string) {
	a.finishError(request, a.fileQuark(), message)
}

func (a *API) finishError(request ID, domain uint32, message string) {
	e := a.errorNew(domain, 0, message)
	a.schemeError(request, e)
	a.errorFree(e)
}

// SchemeRequestFinish answers. contentType may be nil.
func (a *API) SchemeRequestFinish(request ID, body []byte, status uint32, contentType *string, headers [][2]string) {
	var first unsafe.Pointer
	if len(body) > 0 {
		first = unsafe.Pointer(&body[0])
	}
	bytes := a.bytesNew(first, uintptr(len(body))) // a copy
	runtime.KeepAlive(body)
	stream := a.memoryStream(bytes)
	a.bytesUnref(bytes)
	response := a.responseNew(stream, int64(len(body)))
	a.Unref(stream)
	a.responseStatus(response, status, 0)
	if contentType != nil {
		a.responseType(response, *contentType)
	}
	h := a.headersNew(1) // SOUP_MESSAGE_HEADERS_RESPONSE
	a.appendHeaders(h, headers)
	a.responseHeaders(response, h) // takes h over
	a.schemeFinish(request, response)
	a.Unref(response)
}

// soup_message_headers_append copies both C strings before returning.
// Reuse one buffer for the largest pair, retaining repeated fields in order.
func (a *API) appendHeaders(h ID, headers [][2]string) {
	var size int
	for _, kv := range headers {
		size = max(size, len(kv[0])+len(kv[1])+2)
	}
	buf := make([]byte, 0, size)
	for _, kv := range headers {
		buf = append(buf[:0], kv[0]...)
		buf = append(buf, 0)
		offset := len(buf)
		buf = append(buf, kv[1]...)
		buf = append(buf, 0)
		purego.SyscallN(uintptr(a.headersAppend), h,
			uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&buf[offset])))
	}
}

// The web view.

// NewWebView makes a web view with a user content manager of its own.
func (a *API) NewWebView(o ViewOptions) ID {
	manager := a.contentManagerNew()
	defer a.Unref(manager)
	properties := []property{
		a.objectOf("user-content-manager", manager),
		{"is-controlled-by-automation", typeBoolean, func(v *gValue) { a.valueBool(v, gboolean(o.Automation)) }},
	}
	if o.AllowAutoplay {
		policies := a.construct(a.policiesType(), property{"autoplay", a.autoplayType(),
			func(v *gValue) { a.valueEnum(v, 0) }}) // WEBKIT_AUTOPLAY_ALLOW
		defer a.Unref(policies)
		properties = append(properties, a.objectOf("website-policies", policies))
	}
	if o.Related != 0 {
		properties = append(properties, a.objectOf("related-view", o.Related))
	} else {
		properties = append(properties, a.objectOf("web-context", o.Context))
	}
	return a.g.RefSink(a.construct(a.viewType(), properties...))
}

const typeObject = 20 << 2 // G_TYPE_OBJECT

// objectOf is object for a value whose exact class GObject checks itself when it sets the property.
func (a *API) objectOf(name string, obj ID) property { return a.object(name, typeObject, obj) }

func (a *API) ViewContext(view ID) ID            { return a.viewContext(view) }
func (a *API) ViewWebsiteDataManager(view ID) ID { return a.viewDataManager(view) }

// ViewDisablePreedit turns the preedit of the input method off, if the view has one.
func (a *API) ViewDisablePreedit(view ID) {
	if context := a.viewInputContext(view); context != 0 {
		a.inputPreedit(context, 0)
	}
}

func (a *API) ViewSetBackgroundColor(view ID, red, green, blue, alpha float64) {
	a.viewBackground(view, &gdkRGBA{red, green, blue, alpha})
}

func (a *API) ViewURI(view ID) (string, bool)    { return str(a.viewURI(view)) }
func (a *API) ViewTitle(view ID) (string, bool)  { return str(a.viewTitle(view)) }
func (a *API) ViewLoadURI(view ID, uri string)   { a.viewLoadURI(view, uri) }
func (a *API) ViewLoadHTML(view ID, html string) { a.viewLoadHTML(view, html, nil) }

// ViewLoadHTMLAt gives the document an address. wry has no use for it.
func (a *API) ViewLoadHTMLAt(view ID, html, base string) {
	a.viewLoadHTML(view, html, &append([]byte(base), 0)[0])
}
func (a *API) ViewReload(view ID)                  { a.viewReload(view) }
func (a *API) ViewGoBack(view ID)                  { a.viewBack(view) }
func (a *API) ViewGoForward(view ID)               { a.viewForward(view) }
func (a *API) ViewCanGoBack(view ID) bool          { return a.viewCanBack(view) != 0 }
func (a *API) ViewCanGoForward(view ID) bool       { return a.viewCanForward(view) != 0 }
func (a *API) ViewSetZoomLevel(view ID, l float64) { a.viewSetZoom(view, l) }
func (a *API) ViewZoomLevel(view ID) float64       { return a.viewZoom(view) }

// ViewLoadRequest loads uri with more headers.
func (a *API) ViewLoadRequest(view ID, uri string, headers [][2]string) {
	request := a.uriRequestNew(uri)
	defer a.Unref(request)
	if h := a.uriRequestHeaders(request); h != 0 {
		a.appendHeaders(h, headers)
	}
	a.viewLoadRequest(view, request)
}

// ViewRunJavaScript calls done once, from the loop. result is "" if the script failed, or if its value has
// no form in JSON.
func (a *API) ViewRunJavaScript(view ID, script string, done func(result string)) {
	a.viewRun(view, script, 0, a.trampolines.async, slots.add(asyncFunc(func(source, result ID) {
		var e *gError
		r := a.viewRunFinish(source, result, &e)
		if e != nil {
			a.errorFree(e)
		}
		var json string
		if r != 0 {
			if value := a.resultValue(r); value != 0 {
				json, _ = a.owned(a.jsToJSON(value, 0))
			}
			a.resultUnref(r)
		}
		if done != nil {
			done(json)
		}
	})))
}

// ViewPrint shows the dialog and runs the loop until it is closed.
func (a *API) ViewPrint(view ID) {
	operation := a.printNew(view)
	a.printRun(operation, 0)
	a.Unref(operation)
}

func (a *API) OnClose(view ID, fn func()) { a.g.Connect(view, "close", func(uintptr) { fn() }) }

func (a *API) OnTitle(view ID, fn func()) {
	a.g.ConnectPointer(view, "notify::title", func(uintptr, unsafe.Pointer) { fn() })
}

func (a *API) OnLoadChanged(view ID, fn func(event int)) {
	a.connect(view, "load-changed", a.trampolines.loadChanged, loadChangedFunc(fn))
}

// OnLoadFailed does not count as an answer to the signal.
func (a *API) OnLoadFailed(view ID, fn func(uri string, e *Error)) {
	a.connect(view, "load-failed", a.trampolines.loadFailed, loadFailedFunc(fn))
}

// OnWebProcessTerminated has the WebKitWebProcessTerminationReason.
func (a *API) OnWebProcessTerminated(view ID, fn func(reason int)) {
	a.connect(view, "web-process-terminated", a.trampolines.loadChanged, loadChangedFunc(fn)) // the same signature
}

// OnCreate takes over the reference that fn returns.
func (a *API) OnCreate(view ID, fn func(action ID) ID) {
	a.connect(view, "create", a.trampolines.create, createFunc(fn))
}

func (a *API) ActionURI(action ID) (string, bool) {
	return a.requestAddress(a.navigationRequest(action))
}

// ActionType is the WebKitNavigationType.
func (a *API) ActionType(action ID) int { return int(a.navigationType(action)) }

func (a *API) OnDecidePolicy(view ID, fn func(decision ID, kind int) bool) {
	a.connect(view, "decide-policy", a.trampolines.decidePolicy, decidePolicyFunc(fn))
}

// NavigationDecisionURI is false if this is not a decision about a navigation, or it has no address.
func (a *API) NavigationDecisionURI(decision ID) (string, bool) {
	if a.isA(decision, a.navigationDecisionType()) == 0 {
		return "", false
	}
	action := a.decisionAction(decision)
	if action == 0 {
		return "", false
	}
	return a.ActionURI(action)
}

// NavigationDecisionType is the ActionType of a decision for which NavigationDecisionURI was true.
func (a *API) NavigationDecisionType(decision ID) int {
	return a.ActionType(a.decisionAction(decision))
}

// ResponseDecisionSupported is true if the web view can show the response, or this is not a decision about one.
func (a *API) ResponseDecisionSupported(decision ID) bool {
	return a.isA(decision, a.responseDecisionType()) == 0 || a.responseSupported(decision) != 0
}

func (a *API) DecisionUse(decision ID)      { a.decisionUse(decision) }
func (a *API) DecisionIgnore(decision ID)   { a.decisionIgnore(decision) }
func (a *API) DecisionDownload(decision ID) { a.decisionDownload(decision) }

func (a *API) OnPermissionRequest(view ID, fn func(request ID) bool) {
	a.g.ConnectEvent(view, "permission-request", func(_ uintptr, request unsafe.Pointer) int32 {
		return gboolean(fn(uintptr(request)))
	})
}

// PermissionKind is the class of a request.
func (a *API) PermissionKind(request ID) PermissionRequest {
	switch {
	case a.isA(request, a.mediaType()) != 0:
		return RequestUserMedia
	case a.isA(request, a.geolocationType()) != 0:
		return RequestGeolocation
	case a.isA(request, a.notificationType()) != 0:
		return RequestNotification
	case a.isA(request, a.pointerLockType()) != 0:
		return RequestPointerLock
	}
	return RequestOther
}

// PermissionMedia says which devices a RequestUserMedia is about.
func (a *API) PermissionMedia(request ID) (audio, video bool) {
	return a.mediaAudio(request) != 0, a.mediaVideo(request) != 0
}

func (a *API) PermissionAllow(request ID) { a.permissionAllow(request) }
func (a *API) PermissionDeny(request ID)  { a.permissionDeny(request) }

// Scripts and messages.

func (a *API) ViewUserContentManager(view ID) ID { return a.viewContentManager(view) }

// ContentManagerAddScript adds a script that runs at the start of every document.
func (a *API) ContentManagerAddScript(manager ID, source string, topFrameOnly bool) {
	script := a.scriptNew(source, gboolean(topFrameOnly), 0, nil, nil)
	a.addScript(manager, script)
	a.scriptUnref(script)
}

// OnScriptMessage calls fn with the message as a string. ok is false if there is no value.
func (a *API) OnScriptMessage(manager ID, fn func(message string, ok bool)) {
	a.g.ConnectPointer(manager, "script-message-received", func(_ uintptr, p unsafe.Pointer) {
		value := a.resultValue(uintptr(p))
		if value == 0 {
			fn("", false)
			return
		}
		fn(a.owned(a.jsToString(value)))
	})
}

func (a *API) ContentManagerRegisterHandler(manager ID, name string) {
	a.registerHandler(manager, name)
}

// Settings.

// ViewSettings is 0 if the view has none.
func (a *API) ViewSettings(view ID) ID { return a.viewSettings(view) }

// SettingsSetUserAgent sets the default for nil.
func (a *API) SettingsSetUserAgent(settings ID, agent *string) {
	if agent == nil {
		a.settingsUserAgent(settings, nil)
		return
	}
	s := append([]byte(*agent), 0)
	a.settingsUserAgent(settings, &s[0])
}

func (a *API) SettingsZoomTextOnly(settings ID) bool     { return a.settingsTextOnly(settings) != 0 }
func (a *API) SettingsSetWebGL(settings ID, on bool)     { a.settingsWebGL(settings, gboolean(on)) }
func (a *API) SettingsSetWebAudio(settings ID, on bool)  { a.settingsWebAudio(settings, gboolean(on)) }
func (a *API) SettingsSetGestures(settings ID, on bool)  { a.settingsGestures(settings, gboolean(on)) }
func (a *API) SettingsSetClipboard(settings ID, on bool) { a.settingsClipboard(settings, gboolean(on)) }
func (a *API) SettingsSetPageCache(settings ID, on bool) { a.settingsPageCache(settings, gboolean(on)) }
func (a *API) SettingsSetDeveloper(settings ID, on bool) { a.settingsDeveloper(settings, gboolean(on)) }
func (a *API) SettingsSetJavaScript(settings ID, on bool) {
	a.settingsJavaScript(settings, gboolean(on))
}

// The inspector.

// ViewInspector is 0 if the view has none.
func (a *API) ViewInspector(view ID) ID    { return a.viewInspector(view) }
func (a *API) InspectorShow(inspector ID)  { a.inspectorShow(inspector) }
func (a *API) InspectorClose(inspector ID) { a.inspectorClose(inspector) }

func (a *API) OnInspectorBringToFront(inspector ID, fn func() bool) {
	a.connect(inspector, "bring-to-front", a.trampolines.bringToFront, inspectorFunc(fn))
}

func (a *API) OnInspectorClosed(inspector ID, fn func()) {
	a.g.Connect(inspector, "closed", func(uintptr) { fn() })
}

// Cookies. Each function calls done once, from the loop.

func (a *API) CookiesForURL(manager ID, uri string, done func([]Cookie, error)) {
	a.cookiesGet(manager, uri, 0, a.trampolines.async, a.cookieList(a.cookiesGetFinish, done))
}

func (a *API) AllCookies(manager ID, done func([]Cookie, error)) {
	a.cookiesAll(manager, 0, a.trampolines.async, a.cookieList(a.cookiesAllFinish, done))
}

func (a *API) cookieList(finish func(manager, result ID, e **gError) *gList, done func([]Cookie, error)) uintptr {
	return slots.add(asyncFunc(func(source, result ID) {
		var e *gError
		list := finish(source, result, &e)
		if e != nil {
			done(nil, a.takeError(e))
			return
		}
		cookies := []Cookie{}
		for l := list; l != nil; l = l.next {
			cookies = append(cookies, a.readCookie(l.data))
			a.cookieFree(l.data)
		}
		a.listFree(list)
		done(cookies, nil)
	}))
}

func (a *API) AddCookie(manager ID, cookie Cookie, done func(error)) {
	c := a.newCookie(cookie)
	a.cookiesAdd(manager, c, 0, a.trampolines.async, a.cookieDone(a.cookiesAddFinish, done))
	a.cookieFree(c)
}

func (a *API) DeleteCookie(manager ID, cookie Cookie, done func(error)) {
	c := a.newCookie(cookie)
	a.cookiesDelete(manager, c, 0, a.trampolines.async, a.cookieDone(a.cookiesDeleteFinish, done))
	a.cookieFree(c)
}

func (a *API) cookieDone(finish func(manager, result ID, e **gError) int32, done func(error)) uintptr {
	return slots.add(asyncFunc(func(source, result ID) {
		var e *gError
		finish(source, result, &e)
		if e != nil {
			done(a.takeError(e))
			return
		}
		done(nil)
	}))
}

func (a *API) takeError(e *gError) error {
	defer a.errorFree(e)
	return readError(e)
}

func (a *API) readCookie(c ID) Cookie {
	name, _ := str(a.cookieName(c))
	value, _ := str(a.cookieValue(c))
	httpOnly, secure := a.cookieHTTPOnly(c) != 0, a.cookieSecure(c) != 0
	sameSite := int(a.cookieSameSite(c))
	cookie := Cookie{
		Name: name, Value: value, Domain: strPtr(a.cookieDomain(c)), Path: strPtr(a.cookiePath(c)),
		HTTPOnly: &httpOnly, Secure: &secure, SameSite: &sameSite,
	}
	if date := a.cookieExpires(c); date != 0 {
		expires := a.dateTimeUnix(date)
		cookie.Expires = &expires
	}
	return cookie
}

func (a *API) newCookie(cookie Cookie) ID {
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	c := a.cookieNew(cookie.Name, cookie.Value, text(cookie.Domain), text(cookie.Path), cookie.MaxAge)
	if cookie.Expires != nil {
		if date := a.dateTimeUTC(*cookie.Expires); date != 0 {
			a.setExpires(c, date)
			a.dateTimeUnref(date)
		}
	}
	if cookie.HTTPOnly != nil {
		a.setHTTPOnly(c, gboolean(*cookie.HTTPOnly))
	}
	if cookie.SameSite != nil {
		a.setSameSite(c, int32(*cookie.SameSite))
	}
	if cookie.Secure != nil {
		a.setSecure(c, gboolean(*cookie.Secure))
	}
	return c
}
