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

// schemeTask is a task that has not been answered or stopped. Its address is what the UUID is
// upstream: a later task can be the same native object, but not the same schemeTask.
type schemeTask struct {
	task      ID // retained
	url       ID // retained; 0 while the request is read
	webview   ID // only to compare
	webviewID string
	cancel    context.CancelFunc
}

// schemeTasks are the running tasks: custom_protocol_task_ids of all web views. Main thread
// only.
var schemeTasks = map[ID]*schemeTask{}

// strandedTasks are tasks whose answer came on another thread and could not be handed to the main
// one. Only the main thread may release what they hold, so the next call there does.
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
		t.forget()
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

// running is check_webview_id_valid and check_task_is_valid. forget removes the task when
// its web view is closed, so there is one thing to look at.
func (t *schemeTask) running() bool { return schemeTasks[t.task] == t }

// forget is remove_custom_task_key, and gives back what the responder holds upstream.
func (t *schemeTask) forget() {
	if !t.running() {
		return
	}
	delete(schemeTasks, t.task)
	if t.cancel != nil {
		t.cancel()
	}
	sys.Release(take(&t.url))
	sys.Release(t.task)
}

// hold keeps the task and its URL alive for a call, in which it can be stopped, and says whether
// it is running. The caller calls release in every case.
func (t *schemeTask) hold() (task, url ID, release func(), running bool) {
	if !t.running() {
		return 0, 0, func() {}, false
	}
	task, url = sys.Retain(t.task), sys.Retain(t.url)
	return task, url, func() { sys.Release(url); sys.Release(task) }, true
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
		t := addSchemeTask(task, webview, h.webviewID)

		state, ok := webviewStates[h.webviewID]
		if !ok || h.protocolIndex >= len(state.protocols) {
			t.forget()
			slog.Warn("wry: Either WebView or WebContext instance is dropped! This handler shouldn't be called.")
			return
		}
		function := state.protocols[h.protocolIndex]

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
	defer t.forget()
	task, url, release, running := t.hold()
	defer release()
	if !running {
		return
	}
	response := sys.NewHTTPURLResponse(url, 404, http.HTTP11.String(), nil)
	if response == 0 {
		return
	}
	defer sys.Release(response)
	if t.running() && sys.TaskDidReceiveResponse(task, response) && t.running() {
		sys.TaskDidFinish(task)
	}
}

// respond is the responder. It works on every thread, but the answer is sent on the main one:
// see OWNERSHIP.md.
//
// Upstream calls WebKit on the thread of the application, and WebKit waits for the main one with each of the
// three messages. So the main loop goes on between them, and what it had to tell the page, like the focus after
// a dialog, comes before the end of the answer. The three are queued one after the other here for that.
func (t *schemeTask) respond(response wry.Response[[]byte]) {
	if sys.IsMainThread() {
		defer recoverCallback("custom protocol response")
		sys.AutoreleasePool(func() { t.answer(t.messages(response), func(next func()) { next() }) })
		return
	}
	t.queue(func() { t.answer(t.messages(response), t.queue) })
}

// queue runs f on the main thread, later.
func (t *schemeTask) queue(f func()) {
	err := sys.ExecAsync(func() {
		defer recoverCallback("custom protocol response")
		f()
	})
	if err == nil {
		return
	}
	slog.Error("wry: custom protocol response not sent", "err", err)
	if sys.IsMainThread() {
		t.forget()
		return
	}
	strandedTasks.Lock()
	defer strandedTasks.Unlock()
	strandedTasks.all = append(strandedTasks.all, t)
}

// answer sends the first message and gives the rest to then. It uses the one answer of the task up. Nothing can
// answer it again, so what it holds is given back also if the answer could not be sent; WebKit has the task until
// it stops it.
func (t *schemeTask) answer(messages []func(task, url ID) error, then func(func())) {
	more := false
	defer func() {
		if !more {
			t.forget()
		}
	}()
	task, url, release, running := t.hold()
	defer release()
	if !running {
		return // upstream returns early too, without an error
	}
	if err := messages[0](task, url); err != nil {
		slog.Error("wry: Error responding to task", "err", err)
		return
	}
	if more = len(messages) > 1; more {
		then(func() { t.answer(messages[1:], then) })
	}
}

// errTaskInvalid is CustomProtocolTaskInvalid: WebKit raised an exception, or the task was stopped by the message.
var errTaskInvalid = errors.New("the custom protocol task is not running any more")

// messages is fn response.
//
// Upstream quirks: of several headers with one name only the last is sent. The application can
// overwrite content-length.
func (t *schemeTask) messages(sent wry.Response[[]byte]) []func(task, url ID) error {
	valid := func(ok bool) error {
		if !ok || !t.running() {
			return errTaskInvalid
		}
		return nil
	}
	return []func(task, url ID) error{
		func(task, url ID) error {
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
			response := sys.NewHTTPURLResponse(url, int(sent.Status.Uint16()), sent.Version.String(), headers)
			if response == 0 { // upstream panics
				return fmt.Errorf("%w: NSHTTPURLResponse with the status %v", ErrNativeObject, sent.Status)
			}
			defer sys.Release(response)
			if !t.running() {
				return errTaskInvalid
			}
			return valid(sys.TaskDidReceiveResponse(task, response))
		},
		func(task, _ ID) error { return valid(sys.TaskDidReceiveData(task, sent.Body)) },
		func(task, _ ID) error {
			if !sys.TaskDidFinish(task) {
				return errTaskInvalid
			}
			return nil
		},
	}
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
