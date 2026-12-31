// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

// schemeView has the scheme app, served by handler.
func (f *fake) schemeView(c *wry.WebContext, id string, handler wry.CustomProtocolHandler) *InnerWebView {
	return f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.Context, a.ID = c, &id
		if handler != nil {
			a.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": handler}
		}
	})
}

func (f *fake) answers() (all []string) {
	for _, c := range f.calls {
		if strings.HasPrefix(c, "answer ") {
			all = append(all, strings.TrimPrefix(c, "answer "))
		}
	}
	f.calls = nil
	return all
}

func response(body string, headers ...string) wry.Response[[]byte] {
	r := wry.DefaultResponse([]byte(body))
	for i := 0; i < len(headers); i += 2 {
		value, _ := wry.ParseHeaderValueBytes([]byte(headers[i+1]))
		r.Headers.Append(wry.MustParseHeaderName(headers[i]), value)
	}
	return r
}

func TestSchemeRequest(t *testing.T) {
	f := newFake(t)
	var got []string
	w := f.schemeView(f.context(), "main", func(id string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		line := fmt.Sprint(id, " ", r.Method, " ", r.URI, " ", string(r.Body))
		for _, h := range r.Headers.Iter() {
			line += " " + h.Name.String() + "=" + string(h.Value.Bytes())
		}
		got = append(got, line)
		responder.Respond(response("body", "content-type", "text/plain", "x-a", "1", "x-a", "2", "x-b", "\xff"))
		responder.Respond(response("again"))
	})
	eq(t, "secure", f.count("secure app"), 1)
	v := w.webview
	f.calls = nil
	f.Unref(f.request(v, "app", "app://localhost/a?b", func(o *object) {
		o.props["method"] = "POST"
		o.headers = [][2]string{{"X-A", "1"}, {"x-a", "2"}, {"bad name", "x"}, {"x-b", "a\nb"}, {"Origin", "null"}}
		o.body = []byte("in")
	}))
	eq(t, "request", got, []string{"main POST app://localhost/a?b in x-a=2 origin=null"})
	eq(t, "answer, once", f.answers(), []string{"200 text/plain [[content-type text/plain] [x-a 1] [x-a 2] [x-b ]] body"})

	// Requests that never reach the application.
	f.Unref(f.request(v, "app", "", func(o *object) { delete(o.props, "uri") }))
	f.Unref(f.request(v, "app", "app://local host/", nil))
	f.Unref(f.request(v, "app", "app://localhost/", func(o *object) { o.props["method"] = "A B" }))
	eq(t, "errors", f.answers(), []string{"error Could not get uri.",
		"error Internal server error: could not create request.", "error Internal server error: could not create request."})
	eq(t, "requests", len(got), 1)
	// A request of no web view that is known, and without a method.
	f.Unref(f.request(v, "app", "app://localhost/", func(o *object) { delete(o.props, "method"); o.named["view"] = 0 }))
	eq(t, "unknown", got[1], " GET app://localhost/ ")
}

func TestSchemeAnswers(t *testing.T) {
	f := newFake(t)
	var responders []*wry.RequestAsyncResponder
	w := f.schemeView(f.context(), "main", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		responders = append(responders, r)
	})
	ask := func() { f.Unref(f.request(w.webview, "app", "app://localhost/", nil)) }
	other := func(i int) {
		done := make(chan struct{})
		go func() { defer close(done); responders[i].Respond(response("other thread")) }()
		<-done
	}
	f.calls = nil
	ask()
	other(0)
	eq(t, "not before the loop runs", f.answers(), []string(nil))
	f.loop()
	eq(t, "from another thread", f.answers(), []string{"200 - [] other thread"})
	ask()
	responders[1].Respond(wry.Response[[]byte]{Status: http.StatusOK})
	eq(t, "late", f.answers(), []string{"200 - []"})
	ask() // never
	ask() // answered elsewhere, and closed before the loop runs
	other(3)
	ok(t, w.Close())
	f.loop()
	responders[2].Respond(response("too late"))
	eq(t, "after close", f.answers(), []string(nil))

	// Closing one web view leaves the requests of the others.
	two := f.context()
	open := f.schemeView(two, "open", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		responders = append(responders, r)
	})
	closed := f.schemeView(two, "closed", nil)
	f.Unref(f.request(open.webview, "app", "app://localhost/", nil))
	ok(t, closed.Close())
	f.calls = nil
	responders[len(responders)-1].Respond(response("still there"))
	eq(t, "the other web view", f.answers(), []string{"200 - [] still there"})

	f.idleErr = errFake
	other(2)
}

func TestSchemeHandlerPanics(t *testing.T) {
	f := newFake(t)
	answer := false
	w := f.schemeView(f.context(), "main", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		if answer {
			r.Respond(response("answered"))
		}
		panic("handler")
	})
	f.calls = nil
	f.Unref(f.request(w.webview, "app", "app://localhost/", nil))
	answer = true
	f.Unref(f.request(w.webview, "app", "app://localhost/", nil))
	eq(t, "answers", f.answers(), []string{"error Internal server error: the handler panicked.", "200 - [] answered"})
}

func TestSharedContext(t *testing.T) {
	f := newFake(t)
	context := f.context()
	var ids []string
	first := f.schemeView(context, "first", func(id string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		ids = append(ids, id)
		r.Respond(response(""))
	})
	second := f.schemeView(context, "second", nil)
	for _, w := range []*InnerWebView{first, second} {
		f.Unref(f.request(w.webview, "app", "app://localhost/", nil))
	}
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	attributes.Context, attributes.CustomProtocols = context, map[string]wry.CustomProtocolHandler{"app": nil}
	if _, err := NewGTK(f.own("GtkBox"), &attributes, &platform); err == nil {
		t.Error("a scheme was registered twice")
	}
	ok(t, first.Close())
	ok(t, context.OS().(*WebContextImpl).Close())
	f.Unref(f.request(second.webview, "app", "app://localhost/", nil))
	eq(t, "ids", ids, []string{"first", "second", "second"})
	context.OS().SetAllowsAutomation(true) // closed: nothing
	eq(t, "closed", context.OS().(*WebContextImpl).automation, false)
}

// Copies of a context own its objects together. The fake reports a reference that is given back twice.
func TestCopiedContext(t *testing.T) {
	for _, automation := range []bool{false, true} {
		for _, copyFirst := range []bool{false, true} {
			t.Run(fmt.Sprint(automation, copyFirst), func(t *testing.T) {
				f := newFake(t)
				context := f.context()
				impl := context.OS().(*WebContextImpl)
				copied := *impl
				copied.SetAllowsAutomation(automation)
				w := f.schemeView(context, "main", nil) // hands the application info over, with automation
				first, second := impl, &copied
				if copyFirst {
					first, second = second, first
				}
				ok(t, first.Close())
				if _, err := second.SwapsProcesses(); err != ErrContextClosed {
					t.Error(err)
				}
				ok(t, second.Close())
				ok(t, first.Close())
				ok(t, w.Close())
			})
		}
	}

	f := newFake(t)
	var zero WebContextImpl
	ok(t, zero.Close())
	zero.SetAllowsAutomation(true)
	if _, err := zero.SwapsProcesses(); err != ErrContextClosed {
		t.Error(err)
	}
	eq(t, "calls", len(f.calls), 0)
}

// The parent of a web view was destroyed, but nobody has closed the web view. An answer still goes to WebKit, as
// upstream. The request is alive until then, and until Close if there is no answer.
func TestAnswerAfterTheWidgetHasGone(t *testing.T) {
	f := newFake(t)
	var responders []*wry.RequestAsyncResponder
	w := f.schemeView(f.context(), "main", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		responders = append(responders, r)
	})
	answered := f.request(w.webview, "app", "app://localhost/a", nil)
	open := f.request(w.webview, "app", "app://localhost/b", nil)
	f.dispose(w.webview)
	f.Unref(answered) // WebKit has forgotten both
	f.Unref(open)
	eq(t, "held", []int{f.objects[answered].refs, f.objects[open].refs}, []int{1, 1})
	f.calls = nil
	responders[0].Respond(wry.DefaultResponse([]byte("late")))
	eq(t, "answered", []int{f.count("answer 200"), f.objects[answered].answers, f.objects[answered].refs}, []int{1, 1, 0})
	ok(t, w.Close())
	eq(t, "given back without an answer", []int{f.objects[open].answers, f.objects[open].refs}, []int{0, 0})
	responders[1].Respond(wry.DefaultResponse([]byte("too late")))
	eq(t, "answers", f.count("answer"), 1)
}

func TestContextDirectory(t *testing.T) {
	f := newFake(t)
	c := Factory{}.New(ptr("/data/\xff")).(*WebContextImpl)
	eq(t, "cookies", f.count("cookie file /data/\uFFFD/cookies"), 1)
	manager := f.ContextWebsiteDataManager(c.context)
	eq(t, "directory", f.objects[manager].props["directory"], "/data/\uFFFD")
	c.setWebExtensionsDirectory("/ext")
	eq(t, "extensions", f.count("extensions /ext"), 1)
	ok(t, c.Close())
	ok(t, c.Close())

	path := "/ext2"
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	platform.ExtensionPath = &path
	w, err := NewGTK(f.own("GtkBox"), &attributes, &platform)
	ok(t, err)
	eq(t, "extensions", f.count("extensions /ext2"), 1)
	ok(t, w.Close())
}

func TestAutomation(t *testing.T) {
	f := newFake(t)
	context := f.context()
	context.OS().SetAllowsAutomation(true)
	first := f.schemeView(context, "first", nil)
	f.schemeView(context, "second", nil)
	eq(t, "automation", f.count("new true"), 2)
	session := f.own("session")
	started := func() {
		emit(f, context.OS().(*WebContextImpl).context, "automation-started", func(h func(ID)) bool { h(session); return false })
	}
	started()
	eq(t, "info", f.count("session info info wry 0.57.4"), 1)
	for range 2 { // each time WebKit takes a reference over
		emit(f, session, "create-web-view", func(h func() ID) bool {
			v := h()
			eq(t, "the first web view", v, first.webview)
			f.Unref(v)
			return true
		})
	}
	ctx := f.Ref(context.OS().(*WebContextImpl).context)
	ok(t, context.OS().(*WebContextImpl).Close())
	emit(f, ctx, "automation-started", func(h func(ID)) bool { h(session); return false })
	f.Unref(ctx)
	eq(t, "nothing after close", f.count("session info"), 1)
}

func (f *fake) download(v ID, uri, suggested string, fail bool) ID {
	d := f.make("download")
	f.objects[d].props["uri"], f.objects[d].named["view"] = uri, v
	emit(f, f.ViewContext(v), "download-started", func(h func(ID)) bool { h(d); return false })
	emit(f, d, "decide-destination", func(h func(string) bool) bool { return h(suggested) })
	if fail || f.count("cancel") > 0 {
		emit(f, d, "failed", func(h func(*native.Error)) bool { h(&native.Error{Message: "no more"}); return false })
	}
	emit(f, d, "finished", func(h func()) bool { h(); return false })
	return d
}

func TestDownloads(t *testing.T) {
	f := newFake(t)
	t.Setenv("XDG_CONFIG_HOME", "/nowhere")
	context := f.context()
	var seen []string
	make := func(id string, allow bool) *InnerWebView {
		return f.view("GtkBox", func(a *wry.WebViewAttributes) {
			a.Context = context
			a.DownloadStartedHandler = func(uri string, path *string) bool {
				seen = append(seen, id+" started "+uri)
				*path = "/given/" + id
				return allow
			}
			a.DownloadCompletedHandler = func(uri string, path *string, success bool) {
				p := "-"
				if path != nil {
					p = *path
				}
				seen = append(seen, fmt.Sprint(id, " completed ", p, " ", success))
			}
		})
	}
	first := make("a", true)
	second := make("b", false)
	f.calls = nil
	f.Unref(f.download(second.webview, "u", "n", false))
	ok(t, first.Close())
	f.Unref(f.download(second.webview, "u", "n", true))
	eq(t, "upstream quirk: the first decides for all, also after its close", seen, []string{
		"a started u", "a completed /given/a true", "b completed /given/a true",
		"a started u", "a completed - false", "b completed - false",
	})
	eq(t, "calls", []int{f.count("destination /given/a"), f.count("cancel")}, []int{2, 0})

	refusing := func(handler func(string, *string) bool) {
		f.calls = nil
		w := f.view("GtkBox", func(a *wry.WebViewAttributes) { a.DownloadStartedHandler = handler })
		f.Unref(f.download(w.webview, "u", "n", false))
		eq(t, "cancelled", []int{f.count("cancel"), f.count("destination")}, []int{1, 0})
	}
	refusing(func(string, *string) bool { return false })
	refusing(func(string, *string) bool { panic("handler") })
}

func TestDownloadDestination(t *testing.T) {
	directory, config := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.ToSlash(config))
	t.Setenv("HOME", filepath.ToSlash(config))
	if !paths.IsAbsolute(filepath.ToSlash(directory)) {
		t.Skip("the paths of this system are not those of Linux")
	}
	ok(t, os.WriteFile(filepath.Join(config, "user-dirs.dirs"), []byte("XDG_DOWNLOAD_DIR=\""+directory+"\"\n"), 0o600))
	for _, c := range [][3]string{
		{"https://a/b", "note.txt", "note.txt"},
		{"https://a/b", "note.txt", "note (1).txt"},
		{"https://a/b", "note.txt", "note (2).txt"},
		{"https://a/b", "a.tar.gz", "a.tar.gz"},
		{"https://a/b", "a.tar.gz", "a (1).tar.gz"},
		{"https://a/b", "v1.2.txt", "v1.2.txt"},
		{"https://a/b", "v1.2.txt", "v1 (1).2.txt"},
		{"https://a/b", "noext", "noext"},
		{"https://a/b", "noext", "noext (1)"},
		{"data:attachment/text,sometext", "text,sometext", "Unknown"},
		{"data:attachment/text,sometext", "text,sometext", "Unknown (1)"},
		{"data:attachment/text,sometext", "named.txt", "named.txt"},
		{"data:,x", "x", "x"},
	} {
		got := downloadDestination(c[0], c[1])
		eq(t, c[0]+" "+c[1], got, directory+"/"+c[2])
		ok(t, os.WriteFile(got, nil, 0o600))
	}
}

func TestLossy(t *testing.T) {
	for in, want := range map[string]string{
		"a": "a", "\xff": "\uFFFD", "é\xe2\x82x": "é\uFFFDx", "\xe2\x28": "\uFFFD(", "\xf0\x9f\x98": "\uFFFD",
		"\xed\xa0\x80": "\uFFFD\uFFFD\uFFFD", "\xe0\x80": "\uFFFD\uFFFD", "\xf4\x90": "\uFFFD\uFFFD", "\xc3": "\uFFFD",
		"\xf0\x80": "\uFFFD\uFFFD", "\uFFFD": "\uFFFD",
	} {
		eq(t, fmt.Sprintf("%q", in), lossy(in), want)
	}
}

func TestSwapsProcesses(t *testing.T) {
	f := newFake(t)
	impl := f.context().OS().(*WebContextImpl)
	for _, want := range []bool{false, true} {
		f.objects[impl.context].props["process swap"] = fmt.Sprint(want)
		got, err := impl.SwapsProcesses()
		ok(t, err)
		eq(t, "swaps", got, want)
	}
	ok(t, impl.Close())
	if _, err := impl.SwapsProcesses(); err != ErrContextClosed {
		t.Error(err)
	}
}

type invokeRequestAPI struct {
	webkit
	names []string
}

func (invokeRequestAPI) SchemeRequestMethod(ID) (string, bool) { return "POST", true }
func (invokeRequestAPI) SchemeRequestBody(ID) []byte           { return nil }
func (a invokeRequestAPI) SchemeRequestHeaders(_ ID, visit func(string, string)) {
	for _, name := range a.names {
		visit(name, "value")
	}
}

// Measure the conversion above the native iterator. WebKit sends mixed-case
// names even though the Rust HeaderMap exposes lower-case keys.
func BenchmarkReadSchemeRequest(b *testing.B) {
	orig := sys
	defer func() { sys = orig }()
	names := []string{"Origin", "Content-Type", "Accept", "User-Agent", "Tauri-Callback", "Tauri-Error", "Tauri-Invoke-Key", "Content-Length", "Referer", "Accept-Language", "Accept-Encoding", "Sec-Fetch-Mode", "X-A", "X-B", "X-C", "X-D", "X-E"}
	for _, n := range []int{0, 4, 8, 12, 17} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			sys = invokeRequestAPI{names: names[:n]}
			b.ReportAllocs()
			for b.Loop() {
				r, err := readRequest(1, 0, "ipc://localhost/command")
				if err != nil || r.Headers.KeysLen() != n {
					b.Fatalf("request has %d headers: %v", r.Headers.KeysLen(), err)
				}
			}
		})
	}
}

func TestSchemeCloseDuringFinish(t *testing.T) {
	f := newFake(t)
	var responder *wry.RequestAsyncResponder
	w := f.schemeView(f.context(), "main", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		responder = r
	})
	request := f.request(w.webview, "app", "app://localhost/", nil)
	f.Unref(request) // Only the responder still owns the request.
	f.hook = func(op string) {
		if op == "answer" {
			f.hook = nil
			ok(t, w.Close())
			eq(t, "held until finish returns", f.objects[request].refs, 1)
		}
	}
	responder.Respond(response("done"))
	eq(t, "released after finish", f.objects[request].refs, 0)
	eq(t, "answers", f.objects[request].answers, 1)
}

func TestSchemeResponseDuringPanicAnswer(t *testing.T) {
	f := newFake(t)
	w := f.schemeView(f.context(), "main", func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
		f.hook = func(op string) {
			if op == "answer" {
				f.hook = nil
				r.Respond(response("too late"))
			}
		}
		panic("handler")
	})
	f.Unref(f.request(w.webview, "app", "app://localhost/", nil))
	eq(t, "answers", f.answers(), []string{"error Internal server error: the handler panicked."})
}
