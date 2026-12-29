package wkwebview

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

type request struct {
	id string
	wry.Request[[]byte]
	r *wry.RequestAsyncResponder
}

// asynchronous keeps the responders, for answers that come later.
func asynchronous(got *[]request) func(*options) {
	return serve("tauri", func(id string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		*got = append(*got, request{id, r, responder})
	})
}

func response(t *testing.T, status uint16, body string, headers ...string) wry.Response[[]byte] {
	t.Helper()
	b := http.NewResponseBuilder().Status(status)
	for i := 0; i < len(headers); i += 2 {
		b = b.Header(headers[i], headers[i+1])
	}
	r, err := http.BuildResponse(b, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSchemeRequest(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/a?b=c", func(o *object) {
		o.method, o.headers = "PUT", [][2]string{{"Range", "bytes=0-1"}, {"X-A", "1"}}
		o.body, o.hasBody = []byte("body"), true
	})
	defer f.drop(task)
	r := got[0]
	if r.id != "main" || r.URI.String() != "tauri://localhost/a?b=c" || r.Method.String() != "PUT" || string(r.Body) != "body" {
		t.Errorf("%+v", r)
	}
	if value, _ := r.Headers.GetStr("range"); string(value.Bytes()) != "bytes=0-1" || r.Headers.Len() != 2 {
		t.Errorf("headers %v", r.Headers.Iter())
	}
	if f.o(task).state != "" {
		t.Error("answered already")
	}
	r.r.Respond(response(t, 206, "ok", "content-type", "text/plain", "x-a", "1", "x-a", "2"))
	r.r.Respond(response(t, 500, "again"))
	o := f.o(task)
	want := map[string]string{"content-type": "text/plain", "x-a": "2", "content-length": "2"}
	if o.state != "finished" || o.status != 206 || string(o.body) != "ok" || o.version != "HTTP/1.1" || !maps.Equal(o.responseFields, want) {
		t.Errorf("%+v", o)
	}
	checkOrder(t, f.log, "TaskDidReceiveResponse", "TaskDidReceiveData", "TaskDidFinish")
	if len(schemeTasks) != 0 {
		t.Error("an answered task is still held")
	}
}

func TestSchemeRequestBody(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	for name, c := range map[string]struct {
		reads []int
		want  int
	}{
		"parts": {[]int{100, 64 << 10, 1}, 100 + 64<<10 + 1}, "empty": {nil, 0},
		"an empty read is not the end": {[]int{5, 0, 7}, 12},
	} {
		got = nil
		stream := f.object("stream")
		f.o(stream).reads = c.reads
		task := f.start(v.webview, "tauri://localhost/", func(o *object) { o.stream = stream })
		if len(got) != 1 || len(got[0].Body) != c.want {
			t.Errorf("%s: %d bytes", name, len(got[0].Body))
		}
		if f.o(stream).open {
			t.Errorf("%s: the stream stays open", name)
		}
		got[0].r.Respond(response(t, 200, ""))
		f.drop(task)
	}
}

// TestSchemeBodyError has a body that breaks off. The application must not take the part for the whole.
func TestSchemeBodyError(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	stream := f.object("stream")
	f.o(stream).reads = []int{5, -1, 7}
	task := f.start(v.webview, "tauri://localhost/", func(o *object) { o.stream = stream })
	if o := f.o(task); len(got) != 0 || o.state != "finished" || o.status != 404 || f.o(stream).open {
		t.Errorf("%d requests, %+v", len(got), o)
	}
	if len(schemeTasks) != 0 {
		t.Error("the task is still held")
	}
	f.drop(task)
}

// TestStoppedWhileStarting stops the task, or closes the web view, from inside each call that reads the
// request. The answer of the application comes too late.
func TestStoppedWhileStarting(t *testing.T) {
	for _, shut := range []bool{false, true} {
		for _, invalid := range []bool{false, true} {
			n, reached := 1, true
			for ; reached; n++ {
				reached = false
				f := startFake(t)
				f.loose = true
				w := f.window()
				var got []request
				v, err := f.make(w, false, asynchronous(&got))
				if err != nil {
					t.Fatal(err)
				}
				stream := f.object("stream")
				f.o(stream).reads = []int{5}
				calls, in := 0, ""
				f.onCall = func(_ int, name string) {
					if calls++; calls == n && len(got) == 0 && !strings.HasPrefix(name, "TaskDid") {
						reached, in = true, name
						if shut {
							v.Close()
						} else {
							f.stop(f.o(v.webview).tasks[0])
						}
					}
				}
				task := f.start(v.webview, "tauri://localhost/", func(o *object) {
					o.stream = stream
					if invalid {
						o.method = "A B"
					}
				})
				f.onCall = nil
				if reached && (len(schemeTasks) != 0 || f.o(task).state != "stopped") {
					t.Errorf("stopped in %s: %d tasks are held, the state is %q", in, len(schemeTasks), f.o(task).state)
				}
				for _, r := range got {
					r.r.Respond(response(t, 200, "late")) // the fake refuses a message to a stopped task
				}
				v.Close()
				w.close()
				for _, e := range f.end() {
					t.Errorf("close %v, stopped in %s: %s", shut, in, e)
				}
			}
			if n < 5 {
				t.Errorf("only %d calls", n)
			}
		}
	}
}

// TestTheAnswerIsUsedUp has answers that end in an error. Nothing can answer the task again, so nothing may be held
// for it, before the web view is closed.
func TestTheAnswerIsUsedUp(t *testing.T) {
	opaque, _ := wry.ParseHeaderValueBytes([]byte{0xe9})
	for _, thread := range []string{"main", "other"} {
		for _, fail := range []string{"NewHTTPURLResponse", "TaskDidReceiveResponse", "TaskDidReceiveData", "TaskDidFinish", "content-type", "ExecAsync"} {
			if fail == "ExecAsync" && thread == "main" {
				continue
			}
			t.Run(fail+" "+thread, func(t *testing.T) {
				f := newFake(t)
				var got []request
				v, _ := f.webview(asynchronous(&got))
				task := f.start(v.webview, "tauri://localhost/")
				url := schemeTasks[task].url
				f.fail[fail] = true
				r := response(t, 200, "x")
				if fail == "content-type" {
					r.Headers.Insert(wry.MustParseHeaderName(fail), opaque)
				}
				answer(f, thread, got[0], r)
				if fail == "ExecAsync" {
					// The other thread may not release anything. The next call on the main thread does.
					if len(schemeTasks) != 1 {
						t.Error("released on another thread")
					}
					f.drop(f.start(v.webview, "tauri://localhost/next"))
					if schemeTasks[task] != nil {
						t.Error("still held after the next task")
					}
					got[1].r.Respond(response(t, 200, "x"))
				}
				wantRefs := 2 // the page's and ours
				if fail == "ExecAsync" {
					wantRefs = 1 // WebKit received didFinish before the cleanup was queued.
				}
				if len(schemeTasks) != 0 || f.o(url).refs != 0 || f.o(task).refs != wantRefs {
					t.Errorf("%d tasks are held, the URL has %d references and the task %d", len(schemeTasks), f.o(url).refs, f.o(task).refs)
				}
				f.stop(task) // later the page gives up
				f.drop(task)
			})
		}
	}
}

// TestSchemeInvalidRequest has requests that the http crate refuses.
func TestSchemeInvalidRequest(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	for name, change := range map[string]func(*object){
		"method": func(o *object) { o.method = "A B" },
		"header": func(o *object) { o.headers = [][2]string{{"a b", "c"}} },
		"value":  func(o *object) { o.headers = [][2]string{{"a", "b\n"}} },
	} {
		task := f.start(v.webview, "tauri://localhost/", change)
		if o := f.o(task); o.state != "finished" || o.status != 404 || len(o.body) != 0 || o.responseFields != nil || len(got) != 0 {
			t.Errorf("%s: %+v", name, o)
		}
		f.drop(task)
	}
	f.fail["NewHTTPURLResponse"] = true
	task := f.start(v.webview, "tauri://localhost/", func(o *object) { o.method = "" })
	if f.o(task).state != "" {
		t.Error("answered without a response")
	}
	f.drop(task)
}

func TestSchemeInvalidResponse(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	opaque, _ := wry.ParseHeaderValueBytes([]byte{0xe9})
	for _, name := range []string{"content-type", "x-opaque"} {
		task := f.start(v.webview, "tauri://localhost/")
		r := response(t, 200, "")
		r.Headers.Insert(wry.MustParseHeaderName(name), opaque)
		got[len(got)-1].r.Respond(r)
		o := f.o(task)
		if finished := o.state == "finished"; finished != (name == "x-opaque") {
			t.Errorf("%s: %q", name, o.state)
		}
		if _, sent := o.responseFields[name]; sent {
			t.Errorf("%s is sent", name)
		}
		f.drop(task)
	}
	f.fail["NewHTTPURLResponse"] = true
	task := f.start(v.webview, "tauri://localhost/")
	got[len(got)-1].r.Respond(response(t, 200, ""))
	if f.o(task).state != "" {
		t.Error("answered without a response")
	}
	f.drop(task)
}

// TestQuirkContentLength: the application has the last word.
func TestQuirkContentLength(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(serve("tauri", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		r.Respond(response(t, 200, "four", "content-length", "99"))
	}))
	task := f.start(v.webview, "tauri://localhost/")
	if n := f.o(task).responseFields["content-length"]; n != "99" {
		t.Errorf("content-length %s", n)
	}
	f.drop(task)
}

// TestLateAnswers answers when it is too late, on the main thread and on another one. The fake
// fails for any message to a stopped task, and for a reference given back elsewhere.
func TestLateAnswers(t *testing.T) {
	for _, thread := range []string{"main", "other"} {
		for name, end := range map[string]func(f *fake, v *InnerWebView, task ID){
			"stopped":            func(f *fake, _ *InnerWebView, task ID) { f.stop(task) },
			"closed":             func(_ *fake, v *InnerWebView, _ ID) { v.Close() },
			"stopped and closed": func(f *fake, v *InnerWebView, task ID) { f.stop(task); v.Close() },
		} {
			t.Run(name+" "+thread, func(t *testing.T) {
				f := newFake(t)
				var got []request
				v, _ := f.webview(asynchronous(&got))
				task := f.start(v.webview, "tauri://localhost/")
				end(f, v, task)
				if len(schemeTasks) != 0 {
					t.Error("the task is still kept")
				}
				answer(f, thread, got[0], response(t, 200, "late"))
				if position(f.log, "TaskDid") >= 0 || f.o(task).state != "stopped" {
					t.Errorf("the task is %q: %v", f.o(task).state, f.log)
				}
				f.drop(task)
			})
		}
	}
}

func answer(f *fake, thread string, r request, response wry.Response[[]byte]) {
	if thread == "main" {
		r.r.Respond(response)
		return
	}
	respondOffMain(f, func() { r.r.Respond(response) })
	f.drain()
}

// workerWebKit models WebKit's synchronous hand-off of each scheme task message.
// The fake keeps its object table on the test thread. Only response objects may be
// released by the worker.
type workerWebKit struct {
	*fake
	calls chan func()
}

func (w *workerWebKit) onMain(fn func()) {
	if w.isMain() {
		fn()
		return
	}
	done := make(chan struct{})
	w.calls <- func() { defer close(done); fn() }
	<-done
}

func (w *workerWebKit) AutoreleasePool(fn func()) {
	if w.isMain() {
		w.fake.AutoreleasePool(fn)
	} else {
		fn()
	}
}

func (w *workerWebKit) Release(id ID) {
	main := w.isMain()
	w.onMain(func() {
		if !main && w.o(id).kind != "response" {
			w.errorf("released %s away from main", w.o(id).kind)
		}
		w.fake.Release(id)
	})
}

func (w *workerWebKit) NewHTTPURLResponse(url ID, status int, version string, headers map[string]string) (id ID) {
	w.onMain(func() { id = w.fake.NewHTTPURLResponse(url, status, version, headers) })
	return
}

func (w *workerWebKit) TaskDidReceiveResponse(task, response ID) (ok bool) {
	w.onMain(func() { ok = w.fake.TaskDidReceiveResponse(task, response) })
	return
}

func (w *workerWebKit) TaskDidReceiveData(task ID, data []byte) (ok bool) {
	w.onMain(func() { ok = w.fake.TaskDidReceiveData(task, data) })
	return
}

func (w *workerWebKit) TaskDidFinish(task ID) (ok bool) {
	w.onMain(func() { ok = w.fake.TaskDidFinish(task) })
	return
}

func respondOffMain(f *fake, responses ...func()) {
	w := &workerWebKit{f, make(chan func())}
	sys, f.threads = w, true
	defer func() { sys, f.threads = f, false }()
	var wait sync.WaitGroup
	for _, send := range responses {
		wait.Go(send)
	}
	go func() { wait.Wait(); close(w.calls) }()
	for call := range w.calls {
		call()
	}
}

// Stop one of two concurrent responses before the first task message. Only cleanup
// should be queued when Respond returns.
func TestStoppedWhileRespondingOffMain(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	stopped, kept := f.start(v.webview, "tauri://localhost/1"), f.start(v.webview, "tauri://localhost/2")
	f.onCall = func(_ int, name string) {
		if name == "NewHTTPURLResponse" {
			f.onCall = nil
			f.stop(stopped)
		}
	}
	r := response(t, 200, "x")
	respondOffMain(f, func() { got[0].r.Respond(r) }, func() { got[1].r.Respond(r) })
	if f.o(stopped).state != "stopped" || f.o(kept).state != "finished" {
		t.Errorf("before cleanup: %q and %q", f.o(stopped).state, f.o(kept).state)
	}
	f.drain()
	if len(schemeTasks) != 0 {
		t.Errorf("%d tasks are held", len(schemeTasks))
	}
	f.drop(stopped)
	f.drop(kept)
}

func TestTheMainLoopGoesOnDuringAnAnswer(t *testing.T) {
	for _, step := range []string{"NewHTTPURLResponse", "TaskDidReceiveResponse", "TaskDidReceiveData", "TaskDidFinish"} {
		for _, closeView := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s close %v", step, closeView), func(t *testing.T) {
				f := newFake(t)
				var got []request
				v, _ := f.webview(asynchronous(&got))
				task := f.start(v.webview, "tauri://localhost/")
				url := schemeTasks[task].url
				f.onCall = func(_ int, name string) {
					if name != step {
						return
					}
					f.onCall = nil
					if closeView {
						v.Close()
					} else {
						f.stop(task)
					}
					if f.o(url).refs == 0 {
						t.Error("released the URL during the call")
					}
				}
				r := response(t, 200, "x")
				respondOffMain(f, func() { got[0].r.Respond(r) })
				want := "stopped"
				if step == "TaskDidFinish" {
					want = "finished"
				}
				if f.onCall != nil || f.o(task).state != want {
					t.Errorf("when Respond returned: %q, want %q", f.o(task).state, want)
				}
				f.drain()
				if len(schemeTasks) != 0 || f.o(url).refs != 0 || f.o(task).refs != 1 {
					t.Errorf("cleanup left %d tasks, %d URL and %d task references", len(schemeTasks), f.o(url).refs, f.o(task).refs)
				}
				f.drop(task)
			})
		}
	}
}

func TestWorkerCleanupAfterAddressReuse(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/old")
	r := response(t, 200, "old")
	respondOffMain(f, func() { got[0].r.Respond(r) })
	o := f.o(task)
	o.state, o.body = "", nil
	f.o(v.webview).tasks = append(f.o(v.webview).tasks, f.keep(task))
	startTask(o.handler, v.webview, task)
	f.drain()
	got[1].r.Respond(response(t, 200, "new"))
	if o.state != "finished" || string(o.body) != "new" {
		t.Errorf("cleanup affected successor: %q %q", o.state, o.body)
	}
	f.drop(task)
}

// TestAddressUsedAgain gives a new task the address of a stopped one. The old responder must not
// answer the new task.
func TestAddressUsedAgain(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/old")
	f.stop(task)
	o := f.o(task)
	o.state = "" // the same object is a new task now
	f.o(v.webview).tasks = append(f.o(v.webview).tasks, f.keep(task))
	startTask(o.handler, v.webview, task)

	got[0].r.Respond(response(t, 200, "old"))
	if o.state != "" {
		t.Errorf("the old answer reached the new task: %q", o.body)
	}
	got[1].r.Respond(response(t, 200, "new"))
	if o.state != "finished" || string(o.body) != "new" {
		t.Errorf("%q, %q", o.state, o.body)
	}
	f.drop(task)
}

// TestStartedTwice has WebKit start a task that it has not stopped. The first request is over then.
func TestStartedTwice(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/")
	startTask(f.o(task).handler, v.webview, task)
	got[0].r.Respond(response(t, 200, "first"))
	if f.o(task).state != "" {
		t.Error("the first request is answered")
	}
	got[1].r.Respond(response(t, 200, "second"))
	if string(f.o(task).body) != "second" {
		t.Errorf("%q", f.o(task).body)
	}
	f.drop(task)
}

// TestStoppedWhileAnswering stops the task, or closes the web view, from inside each message.
func TestStoppedWhileAnswering(t *testing.T) {
	for _, name := range []string{"NewHTTPURLResponse", "TaskDidReceiveResponse", "TaskDidReceiveData", "TaskDidFinish"} {
		for _, shut := range []bool{false, true} {
			for _, invalid := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s close %v invalid %v", name, shut, invalid), func(t *testing.T) {
					f := newFake(t)
					f.loose = true
					var got []request
					v, _ := f.webview(asynchronous(&got))
					var task ID
					hook := func(_ int, call string) {
						if call != name {
							return
						}
						f.onCall = nil
						if shut {
							v.Close()
						} else {
							for t := range schemeTasks {
								f.stop(t)
							}
						}
					}
					if invalid {
						f.onCall = hook
						task = f.start(v.webview, "tauri://localhost/", func(o *object) { o.method = "" })
					} else {
						task = f.start(v.webview, "tauri://localhost/")
						f.onCall = hook
						got[0].r.Respond(response(t, 200, "x"))
					}
					f.onCall = nil
					state := f.o(task).state
					if state != "stopped" && !(name == "TaskDidFinish" && state == "finished") && !(invalid && name == "TaskDidReceiveData") {
						t.Errorf("the task is %q", state)
					}
				})
			}
		}
	}
}

// TestForgottenResponder has an application that never answers. Nothing may be left when the web view is closed.
func TestForgottenResponder(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(serve("tauri", func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {}))
	task := f.start(v.webview, "tauri://localhost/")
	webview := v.webview
	v.Close()
	if f.o(webview).refs != 0 {
		t.Error("the task keeps the web view alive")
	}
	f.drop(task)
}

func TestSchemeAfterTheLoop(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/")
	f.fail["ExecAsync"] = true
	answer(f, "other", got[0], response(t, 200, ""))
	if f.o(task).state != "finished" || position(f.log, "log: wry: custom protocol cleanup deferred") < 0 {
		t.Error("no error is logged")
	}
	f.drop(task)
}

// TestPopupWithoutAWryWebView is a window that WebKit opens on its own. Its web view is a plain one, and has
// the scheme handlers of the opener.
func TestPopupWithoutAWryWebView(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	plain := f.object("plain web view")
	f.o(plain).config = f.keep(f.o(v.webview).config)
	one := f.start(plain, "tauri://localhost/1")
	got[0].r.Respond(response(t, 200, "1"))
	two := f.start(plain, "tauri://localhost/2")
	v.Close()
	got[1].r.Respond(response(t, 200, "2"))
	three := f.start(plain, "tauri://localhost/3")
	if f.o(one).state != "finished" || f.o(two).state != "" || f.o(three).state != "" || got[0].id != "main" || len(got) != 2 {
		t.Errorf("%q %q %q, %d requests", f.o(one).state, f.o(two).state, f.o(three).state, len(got))
	}
	for _, task := range []ID{one, two, three} {
		f.endTask(task)
		f.drop(task)
	}
	f.drop(plain)
}

func TestHandlerPanics(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(serve("tauri", func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) { panic("on purpose") }))
	task := f.start(v.webview, "tauri://localhost/")
	if f.o(task).state != "" || !slices.ContainsFunc(f.log, func(s string) bool { return strings.Contains(s, "on purpose") }) {
		t.Error("the panic is not logged")
	}
	f.drop(task)
}

func TestNoURL(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	task := f.start(v.webview, "tauri://localhost/", func(o *object) { o.url = "" })
	if len(got) != 0 || len(schemeTasks) != 0 {
		t.Error("a request without a URL is passed on")
	}
	f.drop(task)
}

func TestStopCancelsOnlyItsRequest(t *testing.T) {
	f := newFake(t)
	var got []request
	v, _ := f.webview(asynchronous(&got))
	var contexts []context.Context
	var tasks []ID
	for i := 0; i < 2; i++ {
		task := f.start(v.webview, "tauri://localhost/")
		defer f.drop(task)
		tasks = append(tasks, task)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		contexts = append(contexts, ctx)
		if onStop, ok := http.GetExtension[func(context.CancelFunc) func() bool](got[i].Extensions); ok {
			onStop(cancel)
		}
	}
	f.stop(tasks[0])
	select {
	case <-contexts[0].Done():
	case <-time.After(time.Second):
		t.Error("stopped request still active")
	}
	if contexts[1].Err() != nil {
		t.Error("other request stopped")
	}
	got[1].r.Respond(response(t, 200, "ok"))
}
