//go:build darwin || windows

package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// nativeWindow is one window as the OS reports it, not as either runtime does.
type nativeWindow struct {
	handle   uintptr
	kind     string
	class    string
	title    string
	visible  bool
	children []string
	webviews []string
}

// report is a message from a page. It is taken from the page's own HTTP request,
// so the label is the one Go gave the webview, not something Rust claims.
type report struct {
	label string
	step  string
	data  json.RawMessage
}

func (h *host) interceptReport(task schemeTask) bool {
	if h.reports == nil {
		return false
	}
	u, err := url.Parse(task.URL())
	if err != nil || u.Path != "/__report" {
		return false
	}
	q := u.Query()
	h.reports <- report{task.WindowLabel(), q.Get("step"), json.RawMessage(q.Get("data"))}
	_ = task.Respond(200, map[string]string{"Content-Type": "text/plain"}, []byte("ok"))
	return true
}

type verifier struct {
	h    *host
	seen []report
}

func newVerifier(h *host) *verifier { return &verifier{h: h} }

func (v *verifier) check(ok bool, format string, args ...any) {
	if !ok {
		fmt.Printf("FAIL  "+format+"\n", args...)
		dumpWindows(nativeWindows())
		os.Exit(1)
	}
	fmt.Printf("PASS  "+format+"\n", args...)
}

// wait returns the first unread report for step sent by window label.
func (v *verifier) wait(label, step string) json.RawMessage {
	timeout := time.After(30 * time.Second)
	for {
		for i, r := range v.seen {
			if r.step == step && r.label == label {
				v.seen = slices.Delete(v.seen, i, i+1)
				return r.data
			}
		}
		select {
		case r := <-v.h.reports:
			fmt.Printf("      page %s: %s %s\n", r.label, r.step, r.data)
			v.seen = append(v.seen, r)
		case <-timeout:
			v.check(false, "timed out waiting for %q from window %q; have %v", step, label, v.seen)
		}
	}
}

// invoke has the page call a Tauri command and returns its result.
func (v *verifier) invoke(label, command string, args any, out any) {
	w, ok := v.h.app.window(label)
	v.check(ok, "Go owns window %q", label)
	raw, _ := json.Marshal(args)
	if err := w.Eval(fmt.Sprintf("window.step(%q, %s)", command, raw)); err != nil {
		v.check(false, "eval in %q: %v", label, err)
	}
	var result struct {
		OK    json.RawMessage `json:"ok"`
		Error string          `json:"error"`
	}
	if err := json.Unmarshal(v.wait(label, command), &result); err != nil || result.Error != "" {
		v.check(false, "command %s from %q: %v %s", command, label, err, result.Error)
	}
	if out != nil {
		if err := json.Unmarshal(result.OK, out); err != nil {
			v.check(false, "command %s result %s: %v", command, result.OK, err)
		}
	}
}

func eventually(ok func() bool) bool {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return false
}

func (v *verifier) labels() string {
	labels := v.h.app.ListWindows()
	slices.Sort(labels)
	return strings.Join(labels, " ")
}

func (v *verifier) run() {
	app := v.h.app
	time.AfterFunc(3*time.Minute, func() {
		fmt.Println("FAIL  the whole run took longer than 3 minutes")
		os.Exit(1)
	})

	v.wait("main", "ready")
	v.check(v.labels() == "main", "the window from tauri.conf.json is a Go window: [%s]", v.labels())
	fmt.Println("     ", osSummary())

	var greeting string
	v.invoke("main", "greet", map[string]string{"name": "Go"}, &greeting)
	v.check(greeting == "Hello, Go, from Rust!", "AppHandle command answered the page: %q", greeting)
	var greeted struct{ Message string }
	_ = json.Unmarshal(v.wait("main", "event:greeted"), &greeted)
	v.check(greeted.Message == greeting, "AppHandle::emit reached the page: %q", greeted.Message)

	var threads struct{ Caller, Main uint64 }
	v.invoke("main", "main_thread_probe", nil, &threads)
	v.check(threads.Main == v.h.mainTID && threads.Main == v.h.loopTID.Load(),
		"run_on_main_thread ran on Go's main loop thread %d (loop %d)", threads.Main, v.h.loopTID.Load())
	v.check(threads.Caller != threads.Main, "it was requested from another thread, %d", threads.Caller)

	var label string
	v.invoke("main", "open_second", nil, &label)
	v.wait("second", "ready")
	v.check(label == "second" && v.labels() == "main second", "WebviewWindowBuilder made a Go window: [%s]", v.labels())
	title, _ := app.WindowTitle("second")
	v.check(title == "Second, built in Rust", "its native title is %q", title)
	for _, l := range []string{"main", "second"} {
		var who string
		v.invoke(l, "whoami", nil, &who)
		v.check(who == l, "a command invoked in Go window %q gets WebviewWindow %q", l, who)
	}

	v.invoke("main", "update_second", nil, nil)
	ok := eventually(func() bool {
		title, _ := app.WindowTitle("second")
		w, h, _ := app.WindowInnerSize("second")
		return title == "Renamed by Rust" && w == 520 && h == 360
	})
	w, h, _ := app.WindowInnerSize("second")
	v.check(ok, "set_title and set_size from Rust changed the Go window: %dx%d", w, h)

	var windows []struct {
		Label, Title, Window, Webview string
		Width, Height                 int
		Resizes                       int
	}
	v.invoke("main", "windows", nil, &windows)
	v.check(len(windows) == 2, "Rust sees %d windows", len(windows))
	for _, w := range windows {
		webview, _ := app.nativeWebview(w.Label)
		native := toplevel(app, w.Label)
		v.check(w.Window == strconv.FormatUint(uint64(native), 10) && native != 0,
			"%s: Rust's native window handle %s is Go's %d", w.Label, w.Window, native)
		v.check(w.Webview == strconv.FormatUint(uint64(webview), 10) && webview != 0,
			"%s: with_webview %s is Go's webview %d", w.Label, w.Webview, webview)
		gw, gh, _ := app.WindowInnerSize(w.Label)
		title, _ := app.WindowTitle(w.Label)
		v.check(w.Width == gw && w.Height == gh && w.Title == title,
			"%s: Rust getters match the native window: %q %dx%d", w.Label, w.Title, w.Width, w.Height)
	}
	v.check(windows[0].Resizes > 0, "on_window_event delivered %d resize events", windows[0].Resizes)

	v.invoke("main", "notify_second", nil, nil)
	v.wait("second", "event:private")
	time.Sleep(300 * time.Millisecond)
	v.invoke("main", "whoami", nil, nil) // flushes main's earlier reports
	v.check(!slices.ContainsFunc(v.seen, func(r report) bool { return r.step == "event:private" }),
		"emit_to(second) reached only window second")

	v.checkOwner("main", "second")

	v.invoke("main", "close_second", nil, nil)
	v.check(eventually(func() bool { return v.labels() == "main" }), "WebviewWindow::close closed the Go window: [%s]", v.labels())
	v.checkOwner("main")

	v.invoke("main", "set_close_guard", map[string]bool{"on": true}, nil)
	clickClose(app, "main")
	time.Sleep(time.Second)
	v.check(v.labels() == "main", "api.prevent_close kept the window after a native close")
	v.invoke("main", "set_close_guard", map[string]bool{"on": false}, nil)

	fmt.Println("ALL CHECKS PASSED; closing the last window, the process must now exit by itself")
	clickClose(app, "main")
	time.Sleep(20 * time.Second)
	fmt.Println("FAIL  the process is still alive 20s after its last window closed")
	os.Exit(1)
}

// checkOwner compares the OS's own list of windows with Go's.
func (v *verifier) checkOwner(labels ...string) {
	want := map[uintptr]string{}
	for _, l := range labels {
		want[toplevel(v.h.app, l)] = l
	}
	var windows []nativeWindow
	ok := eventually(func() bool {
		windows = nativeWindows()
		withWebview := 0
		for _, w := range windows {
			_, ours := want[w.handle]
			if !ours && (w.visible || len(w.webviews) > 0) {
				return false
			}
			if ours && len(w.webviews) == 1 {
				withWebview++
			}
		}
		return withWebview == len(want)
	})
	dumpWindows(windows)
	v.check(ok, "every visible window and every webview in the process belongs to Go windows %v", labels)
	foreign := foreignWindows(windows)
	v.check(len(foreign) == 0, "no tao, wry or tauri window exists, hidden ones included: %v", foreign)
}

func foreignWindows(windows []nativeWindow) []string {
	found := secondRuntime()
	for _, w := range windows {
		for _, class := range append(append([]string{w.class}, w.children...), w.webviews...) {
			if isForeign(class) {
				found = append(found, w.kind+" "+class)
			}
		}
	}
	return found
}

func dumpWindows(windows []nativeWindow) {
	for _, w := range windows {
		fmt.Printf("      %s %#x class=%q title=%q visible=%t webviews=%q children=%q\n",
			w.kind, w.handle, w.class, w.title, w.visible, w.webviews, w.children)
	}
}

// checkStock proves the enumeration above can see a second runtime: with the
// stock tauri-runtime-wry the same sample must be caught.
func checkStock() {
	var windows []nativeWindow
	ok := eventually(func() bool {
		time.Sleep(time.Second)
		windows = nativeWindows()
		return slices.ContainsFunc(windows, func(w nativeWindow) bool { return w.visible }) &&
			len(foreignWindows(windows)) > 0
	})
	dumpWindows(windows)
	if !ok {
		fmt.Println("FAIL  the stock runtime's windows were not detected")
		os.Exit(1)
	}
	fmt.Println("PASS  negative control: detected", foreignWindows(windows))
	os.Exit(0)
}
