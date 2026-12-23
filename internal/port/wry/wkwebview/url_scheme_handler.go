// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/url_scheme_handler.rs, and from
// class/wry_web_view.rs the map of the running tasks.

package wkwebview

import (
	"log/slog"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

// urlSchemeHandlerIvars says which function serves the scheme. Upstream makes one class per
// scheme with these two as ivars; here one class does, as the state is not in the object.
type urlSchemeHandlerIvars struct {
	webviewID     string
	protocolIndex int
}

// createURLSchemeHandler is create and what new_ns_view does with the class. It returns an
// owned object, or 0.
func createURLSchemeHandler(webviewID string, protocolIndex int) ID {
	return newObject(schemeHandlers, &urlSchemeHandlerIvars{webviewID, protocolIndex},
		sys.AllocURLSchemeHandler, sys.InitObject, func() {})
}

// checkURLScheme tells whether setURLSchemeHandler:forURLScheme: would raise an exception,
// which upstream catches.
func checkURLScheme(config ID, scheme string) error {
	valid := scheme != ""
	for i, c := range []byte(scheme) {
		letter := c|0x20 >= 'a' && c|0x20 <= 'z'
		valid = valid && (letter || i > 0 && (c >= '0' && c <= '9' || strings.IndexByte("+-.", c) >= 0))
	}
	if !valid || sys.HandlesURLScheme(scheme) {
		return wry.URLSchemeRegisterError{Scheme: scheme}
	}
	if taken := sys.ConfigurationURLSchemeHandler(config, scheme); taken != 0 {
		sys.Release(taken)
		return wry.URLSchemeRegisterError{Scheme: scheme}
	}
	return nil
}

// schemeTask is a task that has not been answered or stopped. Its address is what the UUID is
// upstream: a later task can be the same native object, but not the same schemeTask.
type schemeTask struct {
	task      ID // retained
	url       ID // retained
	webview   ID // only to compare
	webviewID string
}

// schemeTasks are the running tasks: custom_protocol_task_ids of all web views. Main thread
// only.
var schemeTasks = map[ID]*schemeTask{}

// running is check_webview_id_valid and check_task_is_valid. forget removes the task when
// its web view is closed, so there is one thing to look at.
func (t *schemeTask) running() bool { return schemeTasks[t.task] == t }

// forget is remove_custom_task_key, and gives back what the responder holds upstream.
func (t *schemeTask) forget() {
	if !t.running() {
		return
	}
	delete(schemeTasks, t.task)
	sys.Release(t.url)
	sys.Release(t.task)
}

// forgetSchemeTasks makes the answers to all tasks of a web view that is being closed come too
// late. A web view made by WebKit for a popup uses the handlers of its opener, so its tasks carry the
// id of the opener and end with it, as upstream.
func forgetSchemeTasks(webview ID, webviewID string) {
	for _, t := range schemeTasks {
		if t.webview == webview || t.webviewID == webviewID {
			t.forget()
		}
	}
}

// startTask is webView:startURLSchemeTask:. webview need not be a WryWebView.
//
// Upstream quirks: a request with a URL, method or header that the http crate refuses is
// answered with an empty 404 and does not reach the application. If the web view of the handler
// has been closed, the request is not answered at all.
func startTask(self, webview, task ID) {
	enterObject(schemeHandlers, self, "startURLSchemeTask", func(h *urlSchemeHandlerIvars) {
		state, ok := webviewStates[h.webviewID]
		if !ok || h.protocolIndex >= len(state.protocols) {
			slog.Warn("wry: Either WebView or WebContext instance is dropped! This handler shouldn't be called.")
			return
		}
		function := state.protocols[h.protocolIndex]

		request := sys.TaskRequest(task)
		defer sys.Release(request)
		url := sys.RequestURL(request)
		if url == 0 {
			slog.Error("wry: custom protocol request without a URL")
			return
		}
		t := &schemeTask{task: sys.Retain(task), url: url, webview: webview, webviewID: h.webviewID}
		if old := schemeTasks[task]; old != nil {
			old.forget() // WebKit has not said that it stopped it
		}
		schemeTasks[task] = t

		httpRequest, err := readRequest(request, url)
		if !t.running() {
			return // reading a body can run the loop
		}
		if err != nil {
			t.respondWith404()
			return
		}
		function(h.webviewID, httpRequest, wry.NewRequestAsyncResponder(t.respond))
	})
}

func readRequest(request, url ID) (wry.Request[[]byte], error) {
	uri, _ := sys.URLAbsoluteString(url)
	method, _ := sys.RequestHTTPMethod(request)
	builder := http.NewRequestBuilder().URI(uri).Method(method)

	body, ok := sys.RequestHTTPBody(request)
	if !ok {
		if stream := sys.RequestHTTPBodyStream(request); stream != 0 {
			defer sys.Release(stream)
			body = readStream(stream)
		}
	}
	for _, header := range sys.RequestHeaders(request) {
		builder = builder.Header(header[0], header[1])
	}
	return http.BuildRequest(builder, body)
}

// readStream reads until the end or an error, for which upstream panics. The buffer is larger
// than upstream's 128 bytes, which the application cannot see.
func readStream(stream ID) (body []byte) {
	sys.StreamOpen(stream)
	defer sys.StreamClose(stream)
	buf := make([]byte, 64<<10)
	for sys.StreamHasBytesAvailable(stream) {
		n := sys.StreamRead(stream, buf)
		if n < 0 {
			slog.Error("wry: the body of a custom protocol request cannot be read")
		}
		if n <= 0 {
			break
		}
		body = append(body, buf[:n]...)
	}
	return body
}

func (t *schemeTask) respondWith404() {
	defer t.forget()
	response := sys.NewHTTPURLResponse(t.url, 404, http.HTTP11.String(), nil)
	if response == 0 {
		return
	}
	defer sys.Release(response)
	if t.running() {
		sys.TaskDidReceiveResponse(t.task, response)
	}
	if t.running() {
		sys.TaskDidFinish(t.task)
	}
}

// respond is the responder. It works on every thread, but the answer is sent on the main one:
// see OWNERSHIP.md.
func (t *schemeTask) respond(response wry.Response[[]byte]) {
	if sys.IsMainThread() {
		sys.AutoreleasePool(func() { t.send(response) })
		return
	}
	if err := sys.ExecAsync(func() {
		defer recoverCallback("custom protocol response")
		t.send(response)
	}); err != nil {
		slog.Error("wry: custom protocol response not sent", "err", err)
	}
}

// send is fn response. A task that is no longer running gets nothing more: its answer came too
// late, or it was stopped by what an earlier message set off.
//
// Upstream quirks: of several headers with one name only the last is sent. The application can
// overwrite content-length.
func (t *schemeTask) send(sent wry.Response[[]byte]) {
	if !t.running() {
		return
	}
	headers := map[string]string{"content-length": strconv.Itoa(len(sent.Body))}
	if mime, ok := sent.Headers.GetStr("content-type"); ok {
		if _, err := mime.ToStr(); err != nil { // upstream panics
			slog.Error("wry: custom protocol response with an invalid content-type", "err", err)
			return
		}
	}
	for _, h := range sent.Headers.Iter() {
		if value, err := h.Value.ToStr(); err == nil {
			headers[h.Name.String()] = value
		}
	}
	response := sys.NewHTTPURLResponse(t.url, int(sent.Status.Uint16()), sent.Version.String(), headers)
	if response == 0 {
		slog.Error("wry: custom protocol response cannot be made", "status", sent.Status)
		return
	}
	defer sys.Release(response)

	if !t.running() {
		return
	}
	sys.TaskDidReceiveResponse(t.task, response)
	if !t.running() {
		return
	}
	sys.TaskDidReceiveData(t.task, sent.Body)
	if !t.running() {
		return
	}
	sys.TaskDidFinish(t.task)
	t.forget()
}

// stopTask is webView:stopURLSchemeTask:.
func stopTask(self, task ID) {
	enterObject(schemeHandlers, self, "stopURLSchemeTask", func(*urlSchemeHandlerIvars) {
		if t := schemeTasks[task]; t != nil {
			t.forget()
		}
	})
}
