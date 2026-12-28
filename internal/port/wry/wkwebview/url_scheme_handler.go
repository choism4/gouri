// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/url_scheme_handler.rs, and from
// class/wry_web_view.rs the map of the running tasks.

package wkwebview

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"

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

const (
	taskPending uint32 = iota
	taskResponding
	taskStopped
)

// schemeTask is a task that has not been answered or stopped. Its address is what the UUID is
// upstream: a later task can be the same native object, but not the same schemeTask.
type schemeTask struct {
	state     atomic.Uint32
	task      ID // retained
	url       ID // retained; 0 while the request is read
	webview   ID // only to compare
	webviewID string
	cancel    context.CancelFunc
}

// schemeTasks are the running tasks: custom_protocol_task_ids of all web views. Main thread
// only.
var schemeTasks = map[ID]*schemeTask{}

// strandedTasks holds completed responses whose cleanup could not be queued. The next
// protocol callback on the main thread removes them and releases the task and URL.
var strandedTasks struct {
	sync.Mutex
	all []*schemeTask
}

func forgetStrandedTasks() {
	strandedTasks.Lock()
	stranded := strandedTasks.all
	strandedTasks.all = nil
	strandedTasks.Unlock()
	for _, t := range stranded {
		t.finish()
	}
}

// addSchemeTask is add_custom_task_key.
func addSchemeTask(task, webview ID, webviewID string) *schemeTask {
	t := &schemeTask{task: sys.Retain(task), webview: webview, webviewID: webviewID}
	if old := schemeTasks[task]; old != nil {
		old.forget() // WebKit has not said that it stopped it
	}
	schemeTasks[task] = t
	return t
}

// A worker checks the state of this particular task, never the main-thread map.
// Reusing the native address stops the previous task before registering its successor.
func (t *schemeTask) running() bool { return t.state.Load() != taskStopped }

// forget runs on the main thread. An in-flight response keeps both references until
// its last call returns, even when WebKit stops the task from inside that call.
func (t *schemeTask) forget() {
	previous := t.state.Swap(taskStopped)
	if previous == taskStopped {
		return
	}
	delete(schemeTasks, t.task)
	if t.cancel != nil {
		t.cancel()
	}
	if previous == taskPending {
		t.release()
	}
}

// finish runs once on the main thread for each successful transition to taskResponding.
func (t *schemeTask) finish() {
	t.forget()
	t.release()
}

func (t *schemeTask) release() {
	sys.Release(take(&t.url))
	sys.Release(t.task)
}

// forgetSchemeTasks makes the answers to all tasks of a web view that is being closed come too
// late. A web view made by WebKit for a popup uses the handlers of its opener, so its tasks carry the
// id of the opener and end with it, as upstream.
func forgetSchemeTasks(webview ID, webviewID string) {
	forgetStrandedTasks()
	for _, t := range schemeTasks {
		if t.webview == webview || t.webviewID == webviewID {
			t.forget()
		}
	}
}

// startTask is webView:startURLSchemeTask:. webview need not be a WryWebView. The task is known before anything
// is asked of it, so that a stop is noticed at any time; the application then still gets the request, as
// upstream, and its answer comes too late.
//
// Upstream quirks: a request with a URL, method or header that the http crate refuses is
// answered with an empty 404 and does not reach the application. If the web view of the handler
// has been closed, the request is not answered at all.
//
// A body that cannot be read gets the 404 too. Upstream panics.
func startTask(self, webview, task ID) {
	enterObject(schemeHandlers, self, "startURLSchemeTask", func(h *urlSchemeHandlerIvars) {
		forgetStrandedTasks()
		sys.Retain(task)
		defer sys.Release(task)
		// Scheme handlers are shared too. The actual WKWebView and the
		// registered handler identify the route, never a header or URL.
		id := h.webviewID
		var function wry.CustomProtocolHandler
		var unregistered bool
		if v := webviews[webview]; v != nil && v.shared != nil {
			id = v.shared.id
			function = v.shared.protocols[self]
			unregistered = function == nil && v.shared.controller != 0
		} else if state := webviewStates[id]; state != nil && h.protocolIndex < len(state.protocols) {
			function = state.protocols[h.protocolIndex]
		}
		t := addSchemeTask(task, webview, id)
		if function == nil && !unregistered {
			t.forget()
			slog.Warn("wry: Either WebView or WebContext instance is dropped! This handler shouldn't be called.")
			return
		}

		request := sys.TaskRequest(task)
		defer sys.Release(request)
		url := sys.RequestURL(request)
		if url == 0 {
			t.forget()
			slog.Error("wry: custom protocol request without a URL")
			return
		}
		defer sys.Release(url)
		if t.running() {
			t.url = sys.Retain(url)
		}

		if unregistered {
			// A live popup has no handler for this inherited scheme.
			t.respondWith404()
			return
		}
		httpRequest, err := readRequest(request, url)
		if err != nil {
			slog.Warn("wry: custom protocol request refused", "err", err)
			t.respondWith404()
			return
		}
		// The desktop handler may still be waiting for the application when WebKit stops the task.
		ctx, cancel := context.WithCancel(context.Background())
		t.cancel = cancel
		if !t.running() {
			cancel() // stopped while reading the request
		}
		httpRequest.Extensions.Insert(func(stop context.CancelFunc) func() bool {
			return context.AfterFunc(ctx, stop)
		})
		function(id, httpRequest, wry.NewRequestAsyncResponder(t.respond))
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
			var err error
			if body, err = readStream(stream); err != nil {
				return wry.Request[[]byte]{}, err
			}
		}
	}
	for _, header := range sys.RequestHeaders(request) {
		builder = builder.Header(header[0], header[1])
	}
	return http.BuildRequest(builder, body)
}

var errBody = errors.New("the body cannot be read")

// readStream reads as long as the stream says that it has bytes. As upstream, a read of nothing does not end
// it, and bytes that are not there yet are not waited for. The buffer is larger than upstream's 128 bytes,
// which the application cannot see.
func readStream(stream ID) (body []byte, err error) {
	sys.StreamOpen(stream)
	defer sys.StreamClose(stream)
	buf := make([]byte, 64<<10)
	for sys.StreamHasBytesAvailable(stream) {
		n := sys.StreamRead(stream, buf)
		if n < 0 {
			return nil, errBody
		}
		body = append(body, buf[:n]...)
	}
	return body, nil
}

func (t *schemeTask) respondWith404() {
	if !t.state.CompareAndSwap(taskPending, taskResponding) {
		return
	}
	defer t.finish()
	response := sys.NewHTTPURLResponse(t.url, 404, http.HTTP11.String(), nil)
	if response == 0 {
		return
	}
	defer sys.Release(response)
	if t.running() && sys.TaskDidReceiveResponse(t.task, response) && t.running() {
		sys.TaskDidFinish(t.task)
	}
}

// respond calls WKURLSchemeTask on the responding thread, as in Wry. WebKit can
// run other work on the main thread between these calls. No registry lock is held.
func (t *schemeTask) respond(response wry.Response[[]byte]) {
	if !t.state.CompareAndSwap(taskPending, taskResponding) {
		return
	}
	defer recoverCallback("custom protocol response")
	defer t.finishOnMain()
	sys.AutoreleasePool(func() {
		if err := t.answer(response); err != nil {
			slog.Error("wry: Error responding to task", "err", err)
		}
	})
}

func (t *schemeTask) finishOnMain() {
	if sys.IsMainThread() {
		t.finish()
		return
	}
	err := sys.ExecAsync(func() {
		defer recoverCallback("custom protocol cleanup")
		t.finish()
	})
	if err != nil {
		slog.Error("wry: custom protocol cleanup deferred", "err", err)
		strandedTasks.Lock()
		strandedTasks.all = append(strandedTasks.all, t)
		strandedTasks.Unlock()
	}
}

// errTaskInvalid is CustomProtocolTaskInvalid: WebKit raised an exception, or the task was stopped by the message.
var errTaskInvalid = errors.New("the custom protocol task is not running any more")

// answer is fn response. Of several headers with one name only the last is sent.
// The application can overwrite content-length.
func (t *schemeTask) answer(sent wry.Response[[]byte]) error {
	headers := map[string]string{"content-length": strconv.Itoa(len(sent.Body))}
	if mime, ok := sent.Headers.GetStr("content-type"); ok {
		if _, err := mime.ToStr(); err != nil { // upstream panics
			return fmt.Errorf("invalid content-type: %w", err)
		}
	}
	for _, h := range sent.Headers.Iter() {
		if value, err := h.Value.ToStr(); err == nil {
			headers[h.Name.String()] = value
		}
	}
	response := sys.NewHTTPURLResponse(t.url, int(sent.Status.Uint16()), sent.Version.String(), headers)
	if response == 0 { // upstream panics
		return fmt.Errorf("%w: NSHTTPURLResponse with the status %v", ErrNativeObject, sent.Status)
	}
	defer sys.Release(response)
	if !t.running() || !sys.TaskDidReceiveResponse(t.task, response) {
		return errTaskInvalid
	}
	if !t.running() || !sys.TaskDidReceiveData(t.task, sent.Body) {
		return errTaskInvalid
	}
	if !t.running() || !sys.TaskDidFinish(t.task) {
		return errTaskInvalid
	}
	return nil
}

// stopTask is webView:stopURLSchemeTask:.
func stopTask(self, task ID) {
	enterObject(schemeHandlers, self, "stopURLSchemeTask", func(*urlSchemeHandlerIvars) {
		forgetStrandedTasks()
		if t := schemeTasks[task]; t != nil {
			t.forget()
		}
	})
}
