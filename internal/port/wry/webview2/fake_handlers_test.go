// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"fmt"
	"sync"
	"testing"
)

// The second half of the fake: events, web resources, cookies and drops. Like the first, it
// panics on an object without references, and every call is a place where a test can
// close the window or make the call fail.

// fakePosts is the message queue as other threads see it.
type fakePosts struct {
	mu       sync.Mutex
	alive    map[HWND]bool
	messages []fakePost
	fail     bool // PostMessageW fails
	wrong    []string
}

type fakePost struct {
	hwnd           HWND
	msg            uint32
	wparam, lparam uintptr
}

func (p *fakePosts) open(hwnd HWND) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.alive == nil {
		p.alive = map[HWND]bool{}
	}
	p.alive[hwnd] = true
}

// end drops the messages of the window, as Windows does.
func (p *fakePosts) end(hwnd HWND) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.alive, hwnd)
	var rest []fakePost
	for _, m := range p.messages {
		if m.hwnd != hwnd {
			rest = append(rest, m)
		}
	}
	p.messages = rest
}

func (p *fakePosts) take(s *fakeSys) (out []func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.messages {
		out = append(out, func() { s.send(m.hwnd, m.msg, m.wparam, m.lparam) })
	}
	p.messages = nil
	return out
}

func (p *fakePosts) bad() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.wrong
}

func (s *fakeSys) PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) error {
	s.posts.mu.Lock()
	defer s.posts.mu.Unlock()
	if !s.posts.alive[hwnd] {
		s.posts.wrong = append(s.posts.wrong, fmt.Sprintf("message for window %d, which is gone", hwnd))
	}
	if s.posts.fail {
		return WindowsError{Code: -2147023080} // ERROR_NOT_ENOUGH_QUOTA
	}
	s.posts.messages = append(s.posts.messages, fakePost{hwnd, msg, wparam, lparam})
	return nil
}

// pump delivers every message.
func (s *fakeSys) pump() {
	for {
		s.queue = append(s.queue, s.posts.take(s)...)
		if len(s.queue) == 0 {
			return
		}
		message := s.queue[0]
		s.queue = s.queue[1:]
		if message != nil {
			message()
		}
	}
}

func (s *fakeSys) GetCurrentThreadId() uint32 { return uint32(threadID()) }

const fakeExecMessage = 0xC123

func (s *fakeSys) RegisterWindowMessageA(name string) uint32 {
	if name != "Wry::ExecMsg" {
		panic("RegisterWindowMessageA: " + name)
	}
	return fakeExecMessage
}

func (s *fakeSys) RedrawWindow(hwnd HWND, flags uint32) bool {
	_ = s.at("RedrawWindow", hwnd)
	_ = s.call(fmt.Sprintf("RedrawWindow(%d)", flags))
	return true
}

// --- Drops ---

func (s *fakeSys) EnumChildWindows(hwnd HWND, function func(HWND)) {
	_ = s.at("EnumChildWindows", hwnd)
	_ = s.call("EnumChildWindows")
	for _, child := range s.children(hwnd) {
		if s.windows[child.hwnd] != nil {
			function(child.hwnd)
		}
	}
}

func (s *fakeSys) ScreenToClient(_ HWND, pt *POINT) bool {
	pt.X, pt.Y = pt.X-100, pt.Y-200
	return true
}

type fakeDropTarget struct {
	*fakeObject
	DropTarget
}

func (s *fakeSys) NewDropTarget(target DropTarget) COMObject {
	return &fakeDropTarget{newObject(s, "DropTarget"), target}
}

func (s *fakeSys) RegisterDragDrop(hwnd HWND, target COMObject) error {
	window := s.at("RegisterDragDrop", hwnd)
	if err := s.call("RegisterDragDrop"); err != nil {
		return err
	}
	w, err := window()
	if err != nil {
		return err
	}
	if w.drop != nil {
		return WindowsError{Code: -2147221247} // DRAGDROP_E_ALREADYREGISTERED
	}
	target.AddRef()
	w.drop = target
	return nil
}

func (s *fakeSys) RevokeDragDrop(hwnd HWND) error {
	window := s.at("RevokeDragDrop", hwnd)
	if err := s.call("RevokeDragDrop"); err != nil {
		return err
	}
	w, err := window()
	if err != nil {
		return WindowsError{Code: DRAGDROP_E_INVALIDHWND}
	}
	if w.drop == nil {
		return WindowsError{Code: -2147221248} // DRAGDROP_E_NOTREGISTERED
	}
	w.drop.Release()
	w.drop = nil
	return nil
}

// fakeData is what is dragged.
type fakeData struct {
	*fakeObject
	files    []string // CF_HDROP
	items    []string // shell items, "" has no path
	finished int
}

func (d *fakeData) GetHDrop() (HDROP, error) {
	if err := d.method("GetHDrop"); err != nil {
		return 0, err
	}
	if d.files == nil {
		return 0, WindowsError{Code: -2147221404} // DV_E_FORMATETC
	}
	d.sys.drop = d
	return 77, nil
}

func (s *fakeSys) DragQueryFileCount(drop HDROP) uint32 { return uint32(len(s.drop.files)) }
func (s *fakeSys) DragQueryFile(drop HDROP, index uint32) string {
	return s.drop.files[index]
}
func (s *fakeSys) DragFinish(drop HDROP) { s.drop.finished++ }

func (s *fakeSys) SHCreateShellItemArrayFromDataObject(data DataObject) (ShellItemArray, error) {
	d := data.(*fakeData)
	if err := d.method("SHCreateShellItemArrayFromDataObject"); err != nil {
		return nil, err
	}
	return &fakeItems{newObject(s, "ShellItemArray"), d.items}, nil
}

type fakeItems struct {
	*fakeObject
	items []string
}

func (i *fakeItems) GetCount() (uint32, error) { return uint32(len(i.items)), i.method("GetCount") }
func (i *fakeItems) GetItemAt(index uint32) (ShellItem, error) {
	if err := i.method("GetItemAt"); err != nil {
		return nil, err
	}
	return &fakeItem{newObject(i.sys, "ShellItem"), i.items[index]}, nil
}

type fakeItem struct {
	*fakeObject
	path string
}

func (i *fakeItem) FileSystemPath() (string, error) {
	if i.path == "" {
		return "", WindowsError{Code: -2147467259}
	}
	return i.path, i.method("FileSystemPath")
}

// --- Events of the web view ---

type fakeEvents struct {
	close      []func() error
	title      []func(WebView2) error
	loading    []func(WebView2, ContentLoadingEventArgs) error
	completed  []func(WebView2, NavigationCompletedEventArgs) error
	failed     []func(ProcessFailedEventArgs) error
	navigation []func(NavigationStartingEventArgs) error
	newWindow  []func(WebView2, NewWindowRequestedEventArgs) error
	permission []func(PermissionRequestedEventArgs) error
	message    []func(WebMessageReceivedEventArgs) error
	resource   []func(WebResourceRequestedEventArgs) error
	download   []func(DownloadStartingEventArgs) error
	dropped    []func()

	filters   []string
	scripts   []string
	titleText string
	result    *fakeScript // of a script, nil for none
	cookies   []*fakeCookie
	noCookies bool // GetCookies answers without a list
	changed   []string
	asyncHR   HRESULT
	reloads   int
	extension []string
	cleared   int
	zoom      float64
	request   *fakeRequest
}

func (w *fakeWebView) dropHandlers() {
	dropped := w.dropped
	w.fakeEvents = fakeEvents{filters: w.filters, scripts: w.scripts, changed: w.changed, extension: w.extension}
	for _, f := range dropped {
		f()
	}
}

// live is a method that fails once the web view is closed.
func (w *fakeWebView) live(name string) error {
	if err := w.method(name); err != nil {
		return err
	}
	if w.controller.closed > 0 {
		return WindowsError{Code: errClosed}
	}
	return nil
}

// add is an Add call. dropped may be nil.
func add[F any](w *fakeWebView, name string, list *[]F, handler F, dropped func()) error {
	if err := w.live(name); err != nil {
		if dropped != nil {
			dropped()
		}
		return err
	}
	*list = append(*list, handler)
	if dropped != nil {
		w.dropped = append(w.dropped, dropped)
	}
	return nil
}

func (w *fakeWebView) AddWindowCloseRequested(h func() error) error {
	return add(w, "AddWindowCloseRequested", &w.close, h, nil)
}
func (w *fakeWebView) AddDocumentTitleChanged(h func(WebView2) error) error {
	return add(w, "AddDocumentTitleChanged", &w.title, h, nil)
}
func (w *fakeWebView) AddContentLoading(h func(WebView2, ContentLoadingEventArgs) error) error {
	return add(w, "AddContentLoading", &w.loading, h, nil)
}
func (w *fakeWebView) AddNavigationCompleted(h func(WebView2, NavigationCompletedEventArgs) error) error {
	return add(w, "AddNavigationCompleted", &w.completed, h, nil)
}
func (w *fakeWebView) AddProcessFailed(h func(ProcessFailedEventArgs) error) error {
	return add(w, "AddProcessFailed", &w.failed, h, nil)
}
func (w *fakeWebView) AddNavigationStarting(h func(NavigationStartingEventArgs) error) error {
	return add(w, "AddNavigationStarting", &w.navigation, h, nil)
}
func (w *fakeWebView) AddNewWindowRequested(h func(WebView2, NewWindowRequestedEventArgs) error, dropped func()) error {
	return add(w, "AddNewWindowRequested", &w.newWindow, h, dropped)
}
func (w *fakeWebView) AddPermissionRequested(h func(PermissionRequestedEventArgs) error) error {
	return add(w, "AddPermissionRequested", &w.permission, h, nil)
}
func (w *fakeWebView) AddWebMessageReceived(h func(WebMessageReceivedEventArgs) error) error {
	return add(w, "AddWebMessageReceived", &w.message, h, nil)
}
func (w *fakeWebView) AddWebResourceRequested(h func(WebResourceRequestedEventArgs) error, dropped func()) error {
	return add(w, "AddWebResourceRequested", &w.resource, h, dropped)
}
func (w *fakeWebView) AddDownloadStarting(h func(DownloadStartingEventArgs) error) error {
	return add(w, "AddDownloadStarting", &w.download, h, nil)
}
func (w *fakeWebView) AddWebResourceRequestedFilter(uri string, context int32) error {
	w.filters = append(w.filters, fmt.Sprintf("%s %d", uri, context))
	return w.live("AddFilter")
}
func (w *fakeWebView) AddWebResourceRequestedFilterWithRequestSourceKinds(uri string, context int32, kinds uint32) error {
	w.filters = append(w.filters, fmt.Sprintf("%s %d %#x", uri, context, kinds))
	return w.live("AddFilter")
}

func (w *fakeWebView) Source() (string, error)        { return w.url, w.live("Source") }
func (w *fakeWebView) DocumentTitle() (string, error) { return w.titleText, w.live("DocumentTitle") }
func (w *fakeWebView) Reload() error                  { w.reloads++; return w.live("Reload") }
func (w *fakeWebView) GoBack() error                  { return w.live("GoBack") }
func (w *fakeWebView) GoForward() error               { return w.live("GoForward") }
func (w *fakeWebView) CanGoBack() (bool, error)       { return true, w.live("CanGoBack") }
func (w *fakeWebView) CanGoForward() (bool, error)    { return true, w.live("CanGoForward") }

func (w *fakeWebView) AddScriptToExecuteOnDocumentCreated(js string, completed func(HRESULT) HRESULT) error {
	w.scripts = append(w.scripts, js)
	return w.async("AddScript", func() HRESULT { return completed(w.asyncHR) })
}

// async is a method with a completion handler. The answer never comes after Close.
func (w *fakeWebView) async(name string, deliver func() HRESULT) error {
	w.alive(name)
	if w.controller.closed > 0 {
		return WindowsError{Code: errClosed}
	}
	err := w.sys.request(name, deliver)
	w.alive(name + " (while it runs)")
	return err
}

type fakeScript struct {
	*fakeObject
	succeeded bool
	json      string
}

func (r *fakeScript) Succeeded() (bool, error)      { return r.succeeded, r.method("Succeeded") }
func (r *fakeScript) ResultAsJson() (string, error) { return r.json, r.method("ResultAsJson") }

func (w *fakeWebView) ExecuteScript(js string, completed func(HRESULT, string) HRESULT) error {
	w.scripts = append(w.scripts, "old "+js)
	return w.async("ExecuteScript", func() HRESULT { return completed(w.asyncHR, "old result") })
}
func (w *fakeWebView) ExecuteScriptWithResult(js string, completed func(HRESULT, ExecuteScriptResult) HRESULT) error {
	w.scripts = append(w.scripts, js)
	return w.async("ExecuteScriptWithResult", func() HRESULT {
		if w.result == nil {
			return completed(w.asyncHR, nil)
		}
		result := *w.result
		result.fakeObject = newObject(w.sys, "ExecuteScriptResult")
		defer result.Release()
		return completed(w.asyncHR, &result)
	})
}

func (w *fakeWebView) AsWebView2_2() (WebView2_2, error) { return w, w.castResult("WebView2_2") }
func (w *fakeWebView) AsWebView4() (WebView4, error)     { return w, w.castResult("WebView4") }
func (w *fakeWebView) AsWebView10() (WebView10, error)   { return w, w.castResult("WebView10") }
func (w *fakeWebView) AsWebView21() (WebView21, bool)    { return w, w.cast("WebView21") }
func (w *fakeWebView) AsWebView22() (WebView22, bool)    { return w, w.cast("WebView22") }

func (w *fakeWebView) NavigateWithWebResourceRequest(request WebResourceRequest) error {
	w.request = request.(*fakeRequest)
	w.request.alive("navigation")
	return w.live("NavigateWithWebResourceRequest")
}

func (c *fakeController) SetZoomFactor(factor float64) error {
	c.webview.zoom = factor
	return c.method("SetZoomFactor")
}
func (c *fakeController) AsController4() (Controller4, error) { return c, c.castResult("Controller4") }
func (c *fakeController) SetAllowExternalDrop(allow bool) error {
	return c.method(fmt.Sprintf("SetAllowExternalDrop(%v)", allow))
}

func (p *fakeProfile) AsProfile2() (Profile2, error) { return p, p.castResult("Profile2") }
func (p *fakeProfile) AsProfile7() (Profile7, error) { return p, p.castResult("Profile7") }
func (p *fakeProfile) ClearBrowsingDataAll(completed func(HRESULT) HRESULT) error {
	p.webview.cleared++
	return p.webview.async("ClearBrowsingDataAll", func() HRESULT { return completed(S_OK) })
}
func (p *fakeProfile) AddBrowserExtension(path string, completed func(HRESULT) HRESULT) error {
	p.webview.extension = append(p.webview.extension, path)
	return p.webview.async("AddBrowserExtension", func() HRESULT { return completed(-1) })
}

// --- Environment ---

type fakeResponse struct {
	*fakeObject
	content         []byte
	status          int32
	reason, headers string
}

func (e *fakeEnvironment) CreateWebResourceResponse(content []byte, status int32, reason, headers string) (WebResourceResponse, error) {
	if err := e.method("CreateWebResourceResponse"); err != nil {
		return nil, err
	}
	return &fakeResponse{newObject(e.sys, "WebResourceResponse"), content, status, reason, headers}, nil
}
func (e *fakeEnvironment) AsEnvironment9() (Environment9, error) {
	return e, e.castResult("Environment9")
}
func (e *fakeEnvironment) CreateWebResourceRequest(uri, method, headers string) (WebResourceRequest, error) {
	if err := e.method("CreateWebResourceRequest"); err != nil {
		return nil, err
	}
	return &fakeRequest{fakeObject: newObject(e.sys, "WebResourceRequest"), uri: uri, verb: method, text: headers}, nil
}

// --- Requests ---

type fakeRequest struct {
	*fakeObject
	uri, verb, text string
	headers         [][2]string
	body            []byte // nil for none
}

func (r *fakeRequest) Uri() (string, error)    { return r.uri, r.method("Request.Uri") }
func (r *fakeRequest) Method() (string, error) { return r.verb, r.method("Request.Method") }
func (r *fakeRequest) Content() (Stream, error) {
	if err := r.method("Content"); err != nil {
		return nil, err
	}
	if r.body == nil {
		return nil, WindowsError{}
	}
	return &fakeStream{newObject(r.sys, "Stream"), r.body}, nil
}
func (r *fakeRequest) Headers() (HttpRequestHeaders, error) {
	if err := r.method("Headers"); err != nil {
		return nil, err
	}
	return &fakeHeaders{newObject(r.sys, "Headers"), r.headers}, nil
}

type fakeStream struct {
	*fakeObject
	rest []byte
}

func (s *fakeStream) Read(buffer []byte) (uint32, error) {
	if err := s.method("Read"); err != nil {
		return 0, err
	}
	n := copy(buffer, s.rest)
	s.rest = s.rest[n:]
	return uint32(n), nil
}

type fakeHeaders struct {
	*fakeObject
	rest [][2]string
}

func (h *fakeHeaders) GetIterator() (HttpHeadersIterator, error) {
	if err := h.method("GetIterator"); err != nil {
		return nil, err
	}
	return &fakeHeaders{newObject(h.sys, "Iterator"), h.rest}, nil
}
func (h *fakeHeaders) GetCurrentHeader() (string, string, error) {
	return h.rest[0][0], h.rest[0][1], h.method("GetCurrentHeader")
}
func (h *fakeHeaders) HasCurrentHeader() (bool, error) {
	return len(h.rest) > 0, h.method("HasCurrentHeader")
}
func (h *fakeHeaders) MoveNext() (bool, error) {
	h.rest = h.rest[1:]
	return len(h.rest) > 0, h.method("MoveNext")
}

// --- Arguments ---

// fakeArgs is the argument object of every event.
type fakeArgs struct {
	*fakeObject
	uri         string
	id          uint64
	kind        int32
	isErrorPage bool
	features    *fakeFeatures
	message   string
	request   *fakeRequest
	operation *fakeOperation
	path      string

	did       []string // what was set, in order
	response  *fakeResponse
	newWindow WebView2
	deferral  int // times taken
	complete  int // times completed
}

// set records a setter. A failure is recorded too.
func (a *fakeArgs) set(format string, v ...any) error {
	did := fmt.Sprintf(format, v...)
	a.did = append(a.did, did)
	return a.method(did)
}

func (a *fakeArgs) Uri() (string, error)                { return a.uri, a.method("Args.Uri") }
func (a *fakeArgs) IsErrorPage() (bool, error)          { return a.isErrorPage, a.method("IsErrorPage") }
func (a *fakeArgs) NavigationId() (uint64, error)       { return a.id, a.method("NavigationId") }
func (a *fakeArgs) IsSuccess() (bool, error)            { return a.kind < 0, a.method("IsSuccess") }
func (a *fakeArgs) WebErrorStatus() (int32, error)      { return a.kind, a.method("WebErrorStatus") }
func (a *fakeArgs) ProcessFailedKind() (int32, error)   { return a.kind, a.method("ProcessFailedKind") }
func (a *fakeArgs) SetCancel(cancel bool) error         { return a.set("SetCancel(%v)", cancel) }
func (a *fakeArgs) SetHandled(handled bool) error       { return a.set("SetHandled(%v)", handled) }
func (a *fakeArgs) PermissionKind() (int32, error)      { return a.kind, a.method("PermissionKind") }
func (a *fakeArgs) SetState(state int32) error          { return a.set("SetState(%d)", state) }
func (a *fakeArgs) Source() (string, error)             { return a.uri, a.method("Args.Source") }
func (a *fakeArgs) ResultFilePath() (string, error)     { return a.path, a.method("Args.ResultFilePath") }
func (a *fakeArgs) SetResultFilePath(path string) error { return a.set("SetResultFilePath(%s)", path) }
func (a *fakeArgs) TryGetWebMessageAsString() (string, error) {
	return a.message, a.method("TryGetWebMessageAsString")
}
func (a *fakeArgs) SetNewWindow(webview WebView2) error {
	webview.(*fakeWebView).alive("SetNewWindow")
	a.newWindow = webview
	return a.set("SetNewWindow")
}
func (a *fakeArgs) GetDeferral() (Deferral, error) {
	if err := a.method("GetDeferral"); err != nil {
		return nil, err
	}
	a.deferral++
	return &fakeDeferral{newObject(a.sys, "Deferral"), a}, nil
}
func (a *fakeArgs) WindowFeatures() (WindowFeatures, error) {
	if err := a.method("WindowFeatures"); err != nil {
		return nil, err
	}
	features := *a.features
	features.fakeObject = newObject(a.sys, "WindowFeatures")
	return &features, nil
}
func (a *fakeArgs) DownloadOperation() (DownloadOperation, error) {
	if err := a.method("DownloadOperation"); err != nil {
		return nil, err
	}
	a.operation.AddRef()
	return a.operation, nil
}
func (a *fakeArgs) Request() (WebResourceRequest, error) {
	if err := a.method("Args.Request"); err != nil {
		return nil, err
	}
	a.request.AddRef()
	return a.request, nil
}
func (a *fakeArgs) SetResponse(response WebResourceResponse) error {
	r := response.(*fakeResponse)
	r.alive("SetResponse")
	if a.response != nil {
		panic("a second response")
	}
	a.response = r
	return a.set("SetResponse")
}

type fakeDeferral struct {
	*fakeObject
	args *fakeArgs
}

func (d *fakeDeferral) Complete() error {
	d.args.complete++
	d.args.did = append(d.args.did, "Complete")
	return d.method("Complete")
}

type fakeFeatures struct {
	*fakeObject
	hasPosition, hasSize     bool
	left, top, width, height uint32
}

func (f *fakeFeatures) HasPosition() (bool, error) { return f.hasPosition, f.method("HasPosition") }
func (f *fakeFeatures) HasSize() (bool, error)     { return f.hasSize, f.method("HasSize") }
func (f *fakeFeatures) Left() (uint32, error)      { return f.left, f.method("Left") }
func (f *fakeFeatures) Top() (uint32, error)       { return f.top, f.method("Top") }
func (f *fakeFeatures) Width() (uint32, error)     { return f.width, f.method("Width") }
func (f *fakeFeatures) Height() (uint32, error)    { return f.height, f.method("Height") }

type fakeOperation struct {
	*fakeObject
	uri, path string
	state     int32
	reason    int32
	changed   []func(DownloadOperation) error
}

func (o *fakeOperation) AddStateChanged(handler func(DownloadOperation) error) error {
	if err := o.method("AddStateChanged"); err != nil {
		return err
	}
	o.changed = append(o.changed, handler)
	return nil
}
func (o *fakeOperation) Uri() (string, error)            { return o.uri, o.method("Operation.Uri") }
func (o *fakeOperation) ResultFilePath() (string, error) { return o.path, o.method("Operation.Path") }
func (o *fakeOperation) State() (int32, error)           { return o.state, o.method("State") }
func (o *fakeOperation) InterruptReason() (int32, error) {
	return o.reason, o.method("InterruptReason")
}

// --- Cookies ---

type fakeCookie struct {
	*fakeObject
	name, value, domain, path string
	expires                   float64
	httpOnly, secure, session bool
	sameSite                  int32
	set                       []string
	broken                    bool // Path fails
}

func (w *fakeWebView) CookieManager() (CookieManager, error) {
	if err := w.live("CookieManager"); err != nil {
		return nil, err
	}
	return &fakeCookieManager{newObject(w.sys, "CookieManager"), w}, nil
}

type fakeCookieManager struct {
	*fakeObject
	webview *fakeWebView
}

func (m *fakeCookieManager) CreateCookie(name, value, domain, path string) (Cookie, error) {
	if err := m.method("CreateCookie"); err != nil {
		return nil, err
	}
	return &fakeCookie{fakeObject: newObject(m.sys, "Cookie"), name: name, value: value, domain: domain, path: path}, nil
}
func (m *fakeCookieManager) GetCookies(uri *string, completed func(HRESULT, CookieList) HRESULT) error {
	name := "GetCookies"
	if uri != nil {
		name += "(" + *uri + ")"
	}
	return m.webview.async(name, func() HRESULT {
		if m.webview.noCookies {
			return completed(m.webview.asyncHR, nil)
		}
		list := &fakeCookieList{newObject(m.sys, "CookieList"), m.webview.cookies}
		defer list.Release()
		return completed(m.webview.asyncHR, list)
	})
}
func (m *fakeCookieManager) change(name string, cookie Cookie) error {
	c := cookie.(*fakeCookie)
	c.alive(name)
	m.webview.changed = append(m.webview.changed, fmt.Sprint(name, " ", c.name, "=", c.value, " ", c.domain, c.path, " ", c.set))
	return m.method(name)
}
func (m *fakeCookieManager) AddOrUpdateCookie(c Cookie) error {
	return m.change("AddOrUpdateCookie", c)
}
func (m *fakeCookieManager) DeleteCookie(c Cookie) error { return m.change("DeleteCookie", c) }

type fakeCookieList struct {
	*fakeObject
	cookies []*fakeCookie
}

func (l *fakeCookieList) Count() (uint32, error) { return uint32(len(l.cookies)), l.method("Count") }
func (l *fakeCookieList) GetValueAtIndex(index uint32) (Cookie, error) {
	if err := l.method("GetValueAtIndex"); err != nil {
		return nil, err
	}
	cookie := *l.cookies[index]
	cookie.fakeObject = newObject(l.sys, "Cookie")
	return &cookie, nil
}

func (c *fakeCookie) Name() (string, error)   { return c.name, c.method("Cookie.Name") }
func (c *fakeCookie) Value() (string, error)  { return c.value, c.method("Cookie.Value") }
func (c *fakeCookie) Domain() (string, error) { return c.domain, c.method("Cookie.Domain") }
func (c *fakeCookie) Path() (string, error) {
	if c.broken {
		return "", WindowsError{Code: -1}
	}
	return c.path, c.method("Cookie.Path")
}
func (c *fakeCookie) Expires() (float64, error)  { return c.expires, c.method("Cookie.Expires") }
func (c *fakeCookie) IsHttpOnly() (bool, error)  { return c.httpOnly, c.method("Cookie.IsHttpOnly") }
func (c *fakeCookie) SameSite() (int32, error)   { return c.sameSite, c.method("Cookie.SameSite") }
func (c *fakeCookie) IsSecure() (bool, error)    { return c.secure, c.method("Cookie.IsSecure") }
func (c *fakeCookie) IsSession() (bool, error)   { return c.session, c.method("Cookie.IsSession") }
func (c *fakeCookie) SetExpires(v float64) error { return c.put("SetExpires(%.0f)", v) }
func (c *fakeCookie) SetIsHttpOnly(v bool) error { return c.put("SetIsHttpOnly(%v)", v) }
func (c *fakeCookie) SetSameSite(v int32) error  { return c.put("SetSameSite(%d)", v) }
func (c *fakeCookie) SetIsSecure(v bool) error   { return c.put("SetIsSecure(%v)", v) }
func (c *fakeCookie) put(format string, v any) error {
	c.set = append(c.set, fmt.Sprintf(format, v))
	return c.method(fmt.Sprintf(format, v))
}

// --- Firing events ---

// event makes the arguments and calls the handlers with them, as WebView2 does: the only
// reference is its own.
func (w *fakeWebView) event(args *fakeArgs, call func(*fakeArgs) error) error {
	args.fakeObject = newObject(w.sys, "Args")
	defer args.Release()
	var own []*fakeObject
	if args.request != nil && args.request.fakeObject == nil {
		args.request.fakeObject = newObject(w.sys, "WebResourceRequest")
		own = append(own, args.request.fakeObject)
	}
	if args.operation != nil && args.operation.fakeObject == nil {
		args.operation.fakeObject = newObject(w.sys, "DownloadOperation")
		own = append(own, args.operation.fakeObject)
	}
	args.onFinal = func() {
		for _, o := range own {
			o.Release()
		}
	}
	w.AddRef()
	defer w.Release()
	return call(args)
}

func fire[A any](t *testing.T, w *fakeWebView, list []func(A) error, args *fakeArgs) error {
	t.Helper()
	if len(list) == 0 {
		t.Fatal("nobody listens")
	}
	var err error
	for _, handler := range list {
		err = w.event(args, func(args *fakeArgs) error { return handler(any(args).(A)) })
	}
	return err
}
