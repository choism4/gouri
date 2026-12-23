// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

// recorded reads what the unmodified wry did with a real WebKitGTK: the lines of one channel in one step. The
// comparison with a real one on this side runs in CI, see testdata/webview/README.md. The tests here put the
// same events through the fake, so that they notice a change on every system.
func recorded(t *testing.T, scenario, step, channel string) (lines []string) {
	t.Helper()
	b, err := os.ReadFile("testdata/webview/recordings/" + scenario + ".txt")
	ok(t, err)
	in := false
	for line := range strings.Lines(string(b)) {
		line = strings.TrimRight(line, "\r\n")
		if name, isStep := strings.CutPrefix(line, "# "); isStep {
			in = name == step
		} else if text, found := strings.CutPrefix(line, channel+": "); found && in {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 {
		t.Fatalf("nothing recorded in %s, %s, %s", scenario, step, channel)
	}
	return lines
}

func TestRecordedMouse(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	const all = native.Button1Mask | native.Button2Mask | native.Button3Mask | native.ControlMask | native.ShiftMask | native.Mod1Mask | native.SuperMask
	var got []string
	for _, e := range []struct {
		zoom    float64
		pressed bool
		event   native.ButtonEvent
	}{
		{1, true, native.ButtonEvent{Button: 8, X: 10, Y: 20}},
		{1, true, native.ButtonEvent{Button: 9, X: 10.5, Y: 20.25, State: all}},
		{1, false, native.ButtonEvent{Button: 8, X: 10, Y: 20}},
		{1, false, native.ButtonEvent{Button: 9, X: 10, Y: 20}},
		{2, true, native.ButtonEvent{Button: 8, X: 10, Y: 21}},
		{2, false, native.ButtonEvent{Button: 8, X: 1e-7, Y: 21}},
	} {
		ok(t, w.Zoom(e.zoom))
		emit(f, w.webview, fmt.Sprint("button ", e.pressed), func(h func(native.ButtonEvent) bool) bool { return h(e.event) })
		scripts := f.objects[w.webview].scripts
		field := func(name string) string {
			return regexp.MustCompile(name + `([^',]*)`).FindStringSubmatch(scripts[len(scripts)-1])[1]
		}
		whole := func(name string) string { // the page rounds down
			v, err := strconv.ParseFloat(field(name), 64)
			ok(t, err)
			return strconv.Itoa(int(v))
		}
		got = append(got, fmt.Sprintf("app://localhost/two %q", strings.Join([]string{
			capturedButtonAction(t, scripts[len(scripts)-1]), field(" button: "), field("buttons: "), whole("clientX: "), whole("clientY: "), field("detail: "),
			field("ctrlKey: "), field("shiftKey: "), field("altKey: "), field("metaKey: "), "false",
		}, " ")))
	}
	eq(t, "events of the page", got, recorded(t, "mouse", "prevented", "ipc"))
}

func TestRecordedDrags(t *testing.T) {
	f := newFake(t)
	var got []string
	over := false
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.DragDropHandler = func(e wry.DragDropEvent) bool {
			quoted := func(paths []string, at [2]int32) string {
				for i := range paths {
					paths[i] = `"` + paths[i] + `"`
				}
				return fmt.Sprintf("[%s] (%d, %d)", strings.Join(paths, ", "), at[0], at[1])
			}
			switch e := e.(type) {
			case wry.DragDropEnter:
				got = append(got, "enter "+quoted(e.Paths, e.Position))
			case wry.DragDropOver:
				if !over {
					got = append(got, "over inside=true")
				}
				over = true
				return true
			case wry.DragDropDrop:
				got = append(got, "drop "+quoted(e.Paths, e.Position))
			case wry.DragDropLeave:
				got = append(got, "leave")
			}
			over = false
			return true
		}
	})
	v := w.webview
	in := func() {
		f.motion(v, 50, 60)
		f.data(v, 2, "file:///tmp/a%20b.txt", "file:///tmp/%ff%C3%A9", "https://example.com/x")
		f.motion(v, 70, 80)
		f.motion(v, 100, 90)
	}
	in()
	f.leave(v)
	f.loop()
	eq(t, "in and out", got, recorded(t, "drag", "in and out", "drag"))
	got = nil
	in()
	f.leave(v) // GTK sends it before the drop too
	c := f.make("drag")
	emit(f, v, "drag-drop", func(h func(ID, int32, int32, uint32) bool) bool { return h(c, 100, 90, 1) })
	f.Unref(c)
	f.loop()
	eq(t, "drop", got, recorded(t, "drag", "drop", "drag"))
}

func TestRecordedDownloads(t *testing.T) {
	config, directory := t.TempDir(), t.TempDir()
	if !paths.IsAbsolute(directory) {
		t.Skip("the paths of this system are not those of Linux")
	}
	t.Setenv("XDG_CONFIG_HOME", config)
	ok(t, os.WriteFile(path.Join(config, "user-dirs.dirs"), []byte(`XDG_DOWNLOAD_DIR="`+directory+`"`), 0o600))
	f := newFake(t)
	var got []string
	short := func(p string) string { return strings.ReplaceAll(p, directory, "DOWNLOADS") }
	context := f.context()
	downloads := func(context *wry.WebContext, id string, allow bool) *InnerWebView {
		return f.view("GtkBox", func(a *wry.WebViewAttributes) {
			a.Context = context
			a.DownloadStartedHandler = func(url string, p *string) bool {
				got = append(got, fmt.Sprintf("%s started %s %s", id, url, short(*p)))
				if allow {
					ok(t, os.WriteFile(*p, nil, 0o600))
				}
				return allow
			}
			a.DownloadCompletedHandler = func(url string, p *string, success bool) {
				where := "None"
				if p != nil {
					where = fmt.Sprintf("Some(%q)", short(*p))
				}
				got = append(got, fmt.Sprintf("%s completed %s %s %t", id, url, where, success))
			}
		})
	}
	first := downloads(context, "a", true)
	for _, d := range [][2]string{
		{"data:text/plain,hello", "note.txt"}, {"data:text/plain,hello", "note.txt"}, {"data:text/plain,hello", "a.tar.gz"},
		{"data:text/plain,hello", "a.tar.gz"}, {"data:text/plain,hello", "noext"}, {"data:attachment/text,sometext", "text,sometext"},
	} {
		f.Unref(f.download(first.webview, d[0], d[1], false))
	}
	want := recorded(t, "download", "one web view", "download")
	// The last one failed before WebKit asked where it should go.
	eq(t, "one web view", got, slices.DeleteFunc(want, func(l string) bool { return strings.Contains(l, "appa://") }))

	got = nil
	second := downloads(context, "b", false)
	f.Unref(f.download(second.webview, "data:text/plain,two", "second.txt", false))
	eq(t, "two web views", got, recorded(t, "download", "two web views", "download"))
	got = nil
	ok(t, first.Close())
	f.Unref(f.download(second.webview, "data:text/plain,two", "third.txt", false))
	eq(t, "the first has gone", got, recorded(t, "download", "the first has gone", "download"))
	got = nil
	f.Unref(f.download(downloads(f.context(), "c", false).webview, "data:text/plain,no", "no.txt", false))
	eq(t, "refused", got, recorded(t, "download", "refused", "download"))
}

func TestRecordedWindows(t *testing.T) {
	f := newFake(t)
	window := f.own("GtkApplicationWindow")
	f.objects[window].named["app"] = f.own("app")
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	attributes.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }
	w, err := NewGTK(window, &attributes, &platform)
	ok(t, err)
	f.kept = append([]func(){func() { ok(t, w.Close()) }}, f.kept...)
	open := map[string]ID{}
	windows := func() []string {
		all := []string{`"":1`}
		for _, title := range slices.Sorted(func(yield func(string) bool) {
			for title := range open {
				if !yield(title) {
					return
				}
			}
		}) {
			all = append(all, fmt.Sprintf("%q:%d", title, len(f.objects[f.objects[open[title]].children[0]].children)))
		}
		return []string{strings.Join(all, " ")}
	}
	request := func(name string) {
		title := "app://localhost/" + name
		view := f.open(w.webview, title)
		open[title] = f.WidgetToplevel(view)
		f.Unref(view)
	}
	request("allow1")
	eq(t, "one", windows(), recorded(t, "window", "allow", "windows"))
	request("allow2")
	eq(t, "two", windows(), recorded(t, "window", "a second one", "windows"))
	f.dispose(open["app://localhost/allow1"])
	delete(open, "app://localhost/allow1")
	eq(t, "the first is closed", windows(), recorded(t, "window", "the first is closed", "windows"))
	f.dispose(open["app://localhost/allow2"])
}

func TestRecordedIDs(t *testing.T) {
	f := newFake(t)
	context := f.context()
	var got []string
	first := f.schemeView(context, "first", func(id string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		got = append(got, "id="+id+" "+r.Method.String()+" "+r.URI.String())
		responder.Respond(response(""))
	})
	second := f.schemeView(context, "second", nil)
	page := func(w *InnerWebView, name string) { f.Unref(f.request(w.webview, "app", "app://localhost/"+name, nil)) }
	for _, step := range []struct {
		name string
		do   func()
	}{
		{"two web views", func() { page(first, "one"); page(second, "two") }},
		{"the first has gone", func() { ok(t, first.Close()); page(second, "three"); page(second, "get") }},
		{"the context has gone", func() { ok(t, context.OS().(*WebContextImpl).Close()); page(second, "get"); page(second, "four") }},
	} {
		got = nil
		step.do()
		want := recorded(t, "shared", step.name, "scheme")
		for i := range want {
			want[i], _, _ = strings.Cut(want[i], " origin=")
		}
		eq(t, step.name, got, want)
	}
}
