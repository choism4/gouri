package wkwebview

import (
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// noDownloads takes away the handler that the default attributes have.
func noDownloads(o *options) { o.DownloadStartedHandler, o.DownloadCompletedHandler = nil, nil }

// ask is a page that wants to go to url. It returns the policy.
func (f *fake) ask(v *InnerWebView, url string, change ...func(*object)) any {
	action := f.object("action")
	defer f.drop(action)
	f.objects[action].request = f.newRequest(url)
	for _, fn := range change {
		fn(f.objects[action])
	}
	delegate := f.objects[v.webview].navigation
	return f.answer(func(block ID) { navigationDecidePolicy(delegate, action, block) })
}

func TestNavigationPolicy(t *testing.T) {
	f := newFake(t)
	var asked []string
	handler := func(url string) bool { asked = append(asked, url); return url == "a:yes" }
	download := func(o *object) { o.download = true }
	noURL := func(o *object) { f.drop(o.request); o.request = 0 }
	with, _ := f.webview(func(o *options) { o.NavigationHandler = handler })
	without, _ := f.webview(noDownloads, func(o *options) { o.ID = ptr("other"); o.NavigationHandler = handler })
	none, _ := f.webview(func(o *options) { o.ID = ptr("none") })
	for name, c := range map[string]struct {
		v      *InnerWebView
		url    string
		change []func(*object)
		want   int
		asked  []string
	}{
		"allowed":              {with, "a:yes", nil, wkNavigationActionPolicyAllow, []string{"a:yes"}},
		"refused":              {with, "a:no", nil, wkNavigationActionPolicyCancel, []string{"a:no"}},
		"no handler":           {none, "a:no", nil, wkNavigationActionPolicyAllow, nil},
		"no URL":               {with, "", nil, wkNavigationActionPolicyCancel, nil},
		"no request":           {with, "", []func(*object){noURL}, wkNavigationActionPolicyCancel, nil},
		"download":             {with, "a:no", []func(*object){download}, wkNavigationActionPolicyDownload, nil},
		"download without URL": {with, "", []func(*object){download}, wkNavigationActionPolicyCancel, nil},
		"download, no handler": {without, "a:yes", []func(*object){download}, wkNavigationActionPolicyCancel, nil},
		"macOS 11.2":           {with, "a:yes", []func(*object){func(o *object) { o.noDownloads, o.download = true, true }}, wkNavigationActionPolicyAllow, []string{"a:yes"}},
	} {
		asked = nil
		if got := f.ask(c.v, c.url, c.change...); got != c.want || !slices.Equal(asked, c.asked) {
			t.Errorf("%s: %v, want %d; asked %q", name, got, c.want, asked)
		}
	}
}

// TestQuirkDownloadLinkSkipsTheNavigationHandler is the row in port/ARCHITECTURE.md.
func TestQuirkDownloadLinkSkipsTheNavigationHandler(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(func(o *options) {
		o.NavigationHandler = func(string) bool { t.Error("the navigation handler is asked"); return false }
	})
	if got := f.ask(v, "a:b", func(o *object) { o.download = true }); got != wkNavigationActionPolicyDownload {
		t.Errorf("policy %v", got)
	}
}

func TestNavigationPolicyResponse(t *testing.T) {
	f := newFake(t)
	with, _ := f.webview()
	without, _ := f.webview(noDownloads, func(o *options) { o.ID = ptr("other") })
	for _, c := range []struct {
		showable bool
		header   string // "" is none
		download bool
	}{
		{true, "", false},
		{false, "", true},
		{false, "inline", true},
		{true, "attachment", true},
		{true, " ATTachment ; filename=a.pdf", true},
		{true, "inline; filename=attachment", false},
		{true, "attachments", false},
		{true, "ATTACHMEN\u212a", false},
		{true, ";attachment", false},
	} {
		response := f.object("navigation response")
		f.o(response).showable = c.showable
		if c.header != "" {
			f.o(response).responseFields = map[string]string{"Content-Disposition": c.header}
		}
		want := wkNavigationResponsePolicyAllow
		if c.download {
			want = wkNavigationResponsePolicyDownload
		}
		decide := func(v *InnerWebView) any {
			return f.answer(func(b ID) { navigationDecidePolicyResponse(v.navigationPolicyDelegate, response, b) })
		}
		if got := decide(with); got != want {
			t.Errorf("%+v: %v", c, got)
		}
		if got := decide(without); got != wkNavigationResponsePolicyAllow {
			t.Errorf("%+v without a download handler: %v", c, got)
		}
		f.drop(response)
	}
}

func TestEqualFoldASCII(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"", "", true}, {"aZ", "Az", true}, {"a", "ab", false}, {"[", "{", false}, {"@", "`", false}, {"k", "\u212a", false}} {
		if equalFoldASCII(c.a, c.b) != c.want {
			t.Errorf("%q, %q", c.a, c.b)
		}
	}
}

func TestPageLoad(t *testing.T) {
	f := newFake(t)
	var events []string
	v, _ := f.webview(func(o *options) {
		o.URL = ptr("a:1")
		o.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) {
			events = append(events, fmt.Sprint(e == wry.PageLoadStarted, url, " ", position(f.log, "WebViewEvaluateJavaScript") >= 0))
		}
	})
	for _, js := range []string{"one", "two"} {
		if err := v.Eval(js, nil); err != nil {
			t.Fatal(err)
		}
	}
	f.log = nil
	f.AutoreleasePool(func() { navigationDidCommit(v.navigationPolicyDelegate, v.webview, 0) })
	checkOrder(t, f.log, "WebViewEvaluateJavaScript webview one", "WebViewEvaluateJavaScript webview two")
	if err := v.Eval("three", nil); err != nil || position(f.log, "WebViewEvaluateJavaScript webview three") < 0 {
		t.Errorf("a script waits after the first page, %v", err)
	}
	f.log = nil
	f.o(v.webview).url = ""
	navigationDidFinish(v.navigationPolicyDelegate)
	navigationDidCommit(v.navigationPolicyDelegate, v.webview, 0)
	if position(f.log, "WebViewEvaluateJavaScript") >= 0 {
		t.Error("the scripts run twice")
	}
	if want := []string{"truea:1 false", "false false", "true false"}; !slices.Equal(events, want) {
		t.Errorf("events %q", events)
	}

	// Without handlers nothing happens, and the web view is not retained by the delegate.
	plain, _ := f.webview(func(o *options) { o.ID = ptr("plain") })
	if d := navigationDelegates[plain.navigationPolicyDelegate]; d.webview != 0 || navigationDelegates[v.navigationPolicyDelegate].webview != v.webview {
		t.Error("who retains the web view")
	}
	navigationDidCommit(plain.navigationPolicyDelegate, plain.webview, 0)
	navigationDidFinish(plain.navigationPolicyDelegate)
	navigationProcessDidTerminate(plain.navigationPolicyDelegate)
}

func TestProcessTerminates(t *testing.T) {
	f := newFake(t)
	n := 0
	v, _ := f.webview(func(o *options) { o.OnWebContentProcessTerminateHandler = func() { n++ } })
	if navigationProcessDidTerminate(v.navigationPolicyDelegate); n != 1 {
		t.Errorf("%d calls", n)
	}
}

func TestDownloadGetsItsDelegate(t *testing.T) {
	f := newFake(t)
	with, _ := f.webview()
	without, _ := f.webview(noDownloads, func(o *options) { o.ID = ptr("other") })
	completed, _ := f.webview(noDownloads, func(o *options) {
		o.ID = ptr("completed")
		o.DownloadCompletedHandler = func(string, *string, bool) {}
	})
	for _, become := range []func(self, download ID){navigationActionDidBecomeDownload, navigationResponseDidBecomeDownload} {
		for _, v := range []*InnerWebView{with, without, completed} {
			download := f.object("download")
			become(v.navigationPolicyDelegate, download)
			if f.o(download).delegate != v.downloadDelegate || (v.downloadDelegate == 0) != (v == without) {
				t.Errorf("%s: delegate %#x, not %#x", v.ID(), f.o(download).delegate, v.downloadDelegate)
			}
			f.drop(download)
		}
	}
}

// home makes a home directory with the given downloads.
func home(t *testing.T, files ...string) string {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	dir = paths.Join(dir, "Downloads")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		file := paths.Join(dir, name)
		folder, _ := paths.Parent(file)
		if err := errors.Join(os.MkdirAll(folder, 0o700), os.WriteFile(file, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	return dir + "/"
}

func (f *fake) download(url string) ID {
	id := f.object("download")
	f.objects[id].request = f.newRequest(url)
	return id
}

func TestDownloadPolicy(t *testing.T) {
	dir := home(t, "a.txt", "b", "b (1)", "c.tar.gz", "v1.2.txt", ".rc", "d/e.txt")
	f := newFake(t)
	var got, change string
	allow := true
	v, _ := f.webview(func(o *options) {
		o.DownloadStartedHandler = func(url string, path *string) bool {
			got = url + " " + *path
			if change != "" {
				*path = change
			}
			return allow
		}
	})
	download := f.download("a:b")
	defer f.drop(download)
	decide := func(name string) any {
		return f.answer(func(b ID) { downloadDecideDestination(v.downloadDelegate, download, name, b) })
	}
	for name, want := range map[string]string{
		"new.txt": dir + "new.txt", "a.txt": dir + "a (1).txt", "b": dir + "b (2)",
		// The quirk: the number goes before the first dot.
		// With a folder in the name, the folder comes twice.
		"d/e.txt":  dir + "d/d/e (1).txt",
		"c.tar.gz": dir + "c (1).tar.gz", "v1.2.txt": dir + "v1 (1).2.txt", ".rc": dir + " (1).rc",
	} {
		if to := decide(name); to != want || got != "a:b "+want {
			t.Errorf("%s: %v, handler %q, want %q", name, to, got, want)
		}
	}
	change = "/elsewhere/x"
	if to := decide("a.txt"); to != change {
		t.Errorf("the path of the application is %v", to)
	}
	if allow = false; decide("a.txt") != nil {
		t.Error("a refused download has a destination")
	}
}

func TestDownloadPolicyRefuses(t *testing.T) {
	home(t)
	f := newFake(t)
	v, _ := f.webview(noDownloads, func(o *options) { o.DownloadCompletedHandler = func(string, *string, bool) {} })
	unknown, _ := f.webview(func(o *options) {
		o.ID = ptr("other")
		o.DownloadStartedHandler = func(string, *string) bool { t.Error("asked without a URL"); return true }
	})
	for url, v := range map[string]*InnerWebView{"a:b": v, "": unknown} {
		download := f.download(url)
		if to := f.answer(func(b ID) { downloadDecideDestination(v.downloadDelegate, download, "a", b) }); to != nil {
			t.Errorf("%q goes to %v", url, to)
		}
		f.drop(download)
	}
}

func TestDownloadDir(t *testing.T) {
	t.Setenv("HOME", "/h/")
	if d := downloadDir(); d != "/h/Downloads" {
		t.Error(d)
	}
}

// TestDownloadPathsAreThoseOfUnix also on Windows, where the tests run too: a name that begins with a slash
// replaces the folder, and a backslash or a drive is a part of the name.
func TestDownloadPathsAreThoseOfUnix(t *testing.T) {
	t.Setenv("HOME", "/no such home")
	f := newFake(t)
	v, _ := f.webview(func(o *options) { o.DownloadStartedHandler = func(string, *string) bool { return true } })
	download := f.download("a:b")
	defer f.drop(download)
	for name, want := range map[string]string{
		"b": "/no such home/Downloads/b", "/no such folder/b": "/no such folder/b",
		`\b`: `/no such home/Downloads/\b`, `c:\b`: `/no such home/Downloads/c:\b`, "..": "/no such home/Downloads/..",
	} {
		if to := f.answer(func(b ID) { downloadDecideDestination(v.downloadDelegate, download, name, b) }); to != want {
			t.Errorf("%q goes to %v, want %q", name, to, want)
		}
	}
}

func TestDownloadCompleted(t *testing.T) {
	f := newFake(t)
	var got []string
	v, _ := f.webview(func(o *options) {
		o.DownloadCompletedHandler = func(url string, path *string, ok bool) {
			got = append(got, fmt.Sprint(url, path == nil, ok)) // the quirk: no path
		}
	})
	silent, _ := f.webview(func(o *options) { o.ID = ptr("other") })
	download, lost := f.download("a:b"), f.download("")
	defer f.drop(download)
	defer f.drop(lost)
	downloadFinished(v.downloadDelegate, download)
	downloadFailed(v.downloadDelegate, download, "reason")
	downloadFailed(v.downloadDelegate, lost, "reason")
	downloadFinished(silent.downloadDelegate, download)
	if want := []string{"a:btrue true", "a:btrue false", "true false"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestPermissions(t *testing.T) {
	const allow, deny, normal = wry.PermissionResponseAllow, wry.PermissionResponseDeny, wry.PermissionResponseDefault
	const grant, refuse, prompt = wkPermissionDecisionGrant, wkPermissionDecisionDeny, wkPermissionDecisionPrompt
	f := newFake(t)
	var mic, cam, other wry.PermissionResponse
	var asked []wry.PermissionKind
	v, _ := f.webview(func(o *options) {
		o.PermissionHandler = func(k wry.PermissionKind) wry.PermissionResponse {
			asked = append(asked, k)
			return map[wry.PermissionKind]wry.PermissionResponse{wry.PermissionKindMicrophone: mic, wry.PermissionKindCamera: cam, wry.PermissionKindOther: other}[k]
		}
	})
	none, _ := f.webview(func(o *options) { o.ID = ptr("none") })
	decide := func(v *InnerWebView, kind int) any {
		return f.answer(func(b ID) { uiRequestMediaCapturePermission(v.uiDelegate, kind, b) })
	}
	both := []wry.PermissionKind{wry.PermissionKindMicrophone, wry.PermissionKindCamera}
	for _, c := range []struct {
		kind            int
		mic, cam, other wry.PermissionResponse
		want            int
		asked           []wry.PermissionKind
	}{
		{wkMediaCaptureTypeCamera, deny, allow, deny, grant, both[1:]},
		{wkMediaCaptureTypeCamera, allow, normal, allow, prompt, both[1:]},
		{wkMediaCaptureTypeMicrophone, deny, allow, allow, refuse, both[:1]},
		{wkMediaCaptureTypeMicrophone, allow, deny, deny, grant, both[:1]},
		{wkMediaCaptureTypeCameraAndMicrophone, allow, allow, deny, grant, both},
		{wkMediaCaptureTypeCameraAndMicrophone, deny, normal, allow, refuse, both},
		{wkMediaCaptureTypeCameraAndMicrophone, normal, deny, allow, refuse, both},
		{wkMediaCaptureTypeCameraAndMicrophone, allow, normal, allow, prompt, both},
		{wkMediaCaptureTypeCameraAndMicrophone, normal, allow, allow, prompt, both},
		{9, allow, allow, deny, refuse, []wry.PermissionKind{wry.PermissionKindOther}},
	} {
		mic, cam, other, asked = c.mic, c.cam, c.other, nil
		if got := decide(v, c.kind); got != c.want || !slices.Equal(asked, c.asked) {
			t.Errorf("%+v: %v, asked %v", c, got, asked)
		}
		if got := decide(none, c.kind); got != grant {
			t.Errorf("kind %d without a handler: %v", c.kind, got)
		}
	}
}

func TestOpenPanel(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview()
	f.onCall = func(_ int, name string) {
		if name != "CallBlock" || f.fail["OpenPanel"] {
			return
		}
		for _, o := range f.objects {
			if o.kind == "panel" && o.refs > 0 {
				return
			}
		}
		t.Error("released the open panel before WebKit accepted the result")
	}
	run := func(allows ...string) any {
		params := f.object("params")
		defer f.drop(params)
		f.o(params).paths = allows
		return f.answer(func(b ID) { uiRunOpenPanel(v.uiDelegate, params, b) })
	}
	f.panel.urls = "files"
	if got := run(); got != nil || !f.panel.files || f.panel.multiple || f.panel.directories {
		t.Errorf("cancelled: %v, %+v", got, f.panel)
	}
	f.panel.answer = nsModalResponseOK
	if got := run("multiple"); got != "files" || !f.panel.multiple || f.panel.directories {
		t.Errorf("multiple: %v, %+v", got, f.panel)
	}
	if got := run("directories"); got != "files" || f.panel.multiple || !f.panel.directories {
		t.Errorf("directories: %v, %+v", got, f.panel)
	}
	f.fail["OpenPanel"] = true
	if got := run(); got != nil {
		t.Errorf("without a panel: %v", got)
	}
	f.fail["OpenPanel"] = false
	f.panel.running = func() { v.Close() }
	if got := run(); got != "files" {
		t.Errorf("closed while the panel runs: %v", got)
	}
}

// TestAPanicStillAnswers lets every handler that WebKit waits for panic. Upstream aborts there.
func TestAPanicStillAnswers(t *testing.T) {
	home(t)
	f := newFake(t)
	v, _ := f.webview(func(o *options) {
		o.NavigationHandler = func(string) bool { panic("on purpose") }
		o.DownloadStartedHandler = func(string, *string) bool { panic("on purpose") }
		o.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { panic("on purpose") }
		o.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { panic("on purpose") }
		o.DragDropHandler = func(wry.DragDropEvent) bool { panic("on purpose") }
	})
	if got := f.ask(v, "a:b"); got != wkNavigationActionPolicyCancel {
		t.Errorf("navigation: %v", got)
	}
	download, info := f.download("a:b"), f.object("dragging info")
	defer f.drop(download)
	defer f.drop(info)
	if got := f.answer(func(b ID) { downloadDecideDestination(v.downloadDelegate, download, "a", b) }); got != nil {
		t.Errorf("download: %v", got)
	}
	if got := f.answer(func(b ID) { uiRequestMediaCapturePermission(v.uiDelegate, 0, b) }); got != wkPermissionDecisionDeny {
		t.Errorf("permission: %v", got)
	}
	if f.open(v, "a:b") != 0 {
		t.Error("a window")
	}
	if webviewDraggingEntered(v.webview, info) != nsDragOperationNone || webviewPerformDragOperation(v.webview, info) {
		t.Error("a drag")
	}

	// The delegate has no state any more: the answer is still given.
	gone := f.object("delegate")
	defer f.drop(gone)
	for name, c := range map[string]struct {
		call func(ID)
		want any
	}{
		"navigation": {func(b ID) { navigationDecidePolicy(gone, 0, b) }, wkNavigationActionPolicyCancel},
		"response":   {func(b ID) { navigationDecidePolicyResponse(gone, 0, b) }, wkNavigationResponsePolicyCancel},
		"download":   {func(b ID) { downloadDecideDestination(gone, 0, "a", b) }, nil},
		"permission": {func(b ID) { uiRequestMediaCapturePermission(gone, 0, b) }, wkPermissionDecisionDeny},
		"panel":      {func(b ID) { uiRunOpenPanel(gone, 0, b) }, nil},
	} {
		if got := f.answer(c.call); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// New windows.

func allowWindows(o *options) {
	o.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }
}

func TestNewWindowRequest(t *testing.T) {
	f := newFake(t)
	var url string
	var got wry.NewWindowFeatures
	var kept []Owned
	var answer wry.NewWindowResponse = wry.NewWindowResponseDeny{}
	v, w := f.webview(func(o *options) {
		o.NewWindowReqHandler = func(u string, r wry.NewWindowFeatures) wry.NewWindowResponse {
			url, got = u, r
			if r.Opener.WebView.(Owned).Get() == 0 || f.o(r.Opener.TargetConfiguration.(Owned).Get()).kind != "configuration" {
				t.Error("the opener is empty")
			}
			kept = append(kept, r.Opener.WebView.(Owned).Clone())
			return answer
		}
	})
	for name, c := range map[string]struct {
		features windowFeatures
		size     *wry.LogicalSize
		position *tao.LogicalPosition
	}{
		"nothing":  {windowFeatures{}, nil, nil},
		"half":     {windowFeatures{Width: ptr(1.0), Y: ptr(2.0)}, nil, nil},
		"size":     {windowFeatures{Width: ptr(1.0), Height: ptr(2.0), X: ptr(3.0)}, &wry.LogicalSize{Width: 1, Height: 2}, nil},
		"position": {windowFeatures{X: ptr(3.0), Y: ptr(0.0), Height: ptr(1.0)}, nil, &tao.LogicalPosition{X: 3}},
	} {
		f.features = c.features
		if f.open(v, "a:"+name) != 0 || url != "a:"+name {
			t.Errorf("%s: %q", name, url)
		}
		if !reflect.DeepEqual(got.Size, c.size) || !reflect.DeepEqual(got.Position, c.position) {
			t.Errorf("%s: %v %v", name, got.Size, got.Position)
		}
		if got.Opener.WebView.(Owned).Get() != 0 || got.Opener.TargetConfiguration.(Owned).Get() != 0 {
			t.Errorf("%s: the references are still lent", name)
		}
	}
	for _, o := range kept {
		if o.Get() != v.webview {
			t.Error("the clone is not the opener")
		}
		o.Release()
	}
	kept = nil

	// An addressless popup must reach the same deny policy as about:blank.
	url = "not called"
	if f.open(v, "") != 0 || url != "" || len(kept) != 1 {
		t.Errorf("addressless request: handler got %q, calls %d", url, len(kept))
	}
	for _, o := range kept {
		o.Release()
	}
	kept = nil
	url = ""
	f.fail["URLAbsoluteString"] = true
	if f.open(v, "a:b") != 0 || len(kept) != 0 {
		t.Error("asked with an unreadable URL")
	}
	delete(f.fail, "URLAbsoluteString")
	f.noScreen = true
	if f.open(v, "a:b") != 0 || url != "" {
		t.Error("asked without a screen")
	}
	f.noScreen = false
	w.close()
	f.ViewRemoveFromSuperview(v.webview)
	if f.open(v, "a:b") != 0 || url != "" {
		t.Error("asked without a window")
	}

	none, _ := f.webview(func(o *options) { o.ID = ptr("none") })
	if f.open(none, "a:b") != 0 || len(f.popups()) != 0 {
		t.Error("a window without a handler")
	}
}

func TestOpenWindow(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(allowWindows)
	w.o().frame = NSRect{NSPoint{10, 20}, NSSize{300, 200}}
	const all = nsWindowStyleMaskTitled | nsWindowStyleMaskClosable | nsWindowStyleMaskMiniaturizable | nsWindowStyleMaskResizable
	for name, c := range map[string]struct {
		features windowFeatures
		frame    NSRect
		mask     uint
	}{
		"as the opener": {windowFeatures{}, NSRect{NSPoint{10, 20}, NSSize{300, 200}}, all},
		// y counts from the top of the screen.
		"everything":    {windowFeatures{X: ptr(5.0), Y: ptr(100.0), Width: ptr(400.0), Height: ptr(80.0), AllowsResizing: ptr(true)}, NSRect{NSPoint{5, 900}, NSSize{400, 80}}, all},
		"fixed, only y": {windowFeatures{Y: ptr(0.0), AllowsResizing: ptr(false)}, NSRect{NSPoint{10, 880}, NSSize{300, 200}}, all &^ nsWindowStyleMaskResizable},
	} {
		f.features, f.log = c.features, nil
		created := f.open(v, "a:b")
		popups := f.popups()
		if created == 0 || len(popups) != 1 {
			t.Fatalf("%s: %#x, windows %v", name, created, popups)
		}
		p := f.o(popups[0])
		if f.o(created).ui != p.delegate {
			t.Error("the popup has no close delegate")
		}
		if p.frame != c.frame || p.mask != c.mask || p.content != created || !p.visible || f.o(created).frame != c.frame {
			t.Errorf("%s: %+v", name, p)
		}
		checkOrder(t, f.log, "Alloc window delegate", "NewWindow", "WindowSetDelegate popup window window delegate", "NewWKWebView", "WindowSetContentView popup window webview", "WindowMakeKeyAndOrderFront")
		windows := uiDelegates[f.o(v.webview).ui].newWindows
		if len(windows.all) != 1 {
			t.Errorf("%s: %d windows in the list", name, len(windows.all))
		}
		f.closePopup(popups[0])
		if len(windows.all) != 0 {
			t.Errorf("%s: a closed window is in the list", name)
		}
		checkOrder(t, f.log, "WindowMakeKeyAndOrderFront", "ViewRemoveFromSuperview webview")
		if f.o(created).refs != 0 || p.refs != 0 || f.o(p.delegate).refs != 0 {
			t.Errorf("%s: left after closing: %d, %d, %d", name, f.o(created).refs, p.refs, f.o(p.delegate).refs)
		}
	}
}

// TestQuirkPopupIgnoresTheOriginOfTheScreen is the row in port/ARCHITECTURE.md: the place is counted from
// the height of the screen alone. The native interface has the origin of the screen, and it does not matter.
func TestQuirkPopupIgnoresTheOriginOfTheScreen(t *testing.T) {
	f := newFake(t)
	f.screen = NSPoint{-1920, 300}
	v, _ := f.webview(allowWindows)
	f.features = windowFeatures{X: ptr(0.0), Y: ptr(0.0), Width: ptr(100.0), Height: ptr(80.0)}
	f.open(v, "a:b")
	popup := f.popups()[0]
	if got := f.o(popup).frame.Origin; got != (NSPoint{0, 1000}) {
		t.Errorf("the window is at %v", got)
	}
	f.closePopup(popup)
}

func TestPopupsOutliveTheirOpener(t *testing.T) {
	f := newFake(t)
	v, w := f.webview(allowWindows)
	f.open(v, "a:1")
	f.open(v, "a:2")
	v.Close()
	w.close()
	popups := f.popups()
	if len(popups) != 2 || f.o(f.o(popups[0]).content).refs == 0 {
		t.Fatalf("windows %v", popups)
	}
	f.closePopup(popups[0])
	if left := f.popups(); !slices.Equal(left, popups[1:]) {
		t.Errorf("left: %v", left)
	}
	f.closePopup(popups[1])
}

func TestOpenWindowFails(t *testing.T) {
	for _, name := range []string{"NewWindow", "NewWKWebView", "Alloc window delegate", "Init window delegate"} {
		f := startFake(t)
		w := f.window()
		v, err := f.make(w, false, allowWindows)
		if err != nil {
			t.Fatal(err)
		}
		f.fail[name] = true
		if created := f.open(v, "a:b"); created != 0 || len(f.popups()) != 0 {
			t.Errorf("%s: %#x, windows %v", name, created, f.popups())
		}
		if n := len(uiDelegates[v.uiDelegate].newWindows.all); n != 0 {
			t.Errorf("%s: %d entries", name, n)
		}
		v.Close()
		w.close()
		for _, e := range f.end() {
			t.Errorf("%s: %s", name, e)
		}
	}
}

func TestNewWindowOfTheApplication(t *testing.T) {
	f := newFake(t)
	target := f.window()
	defer target.close()
	var own *InnerWebView
	var answer func() any
	v, _ := f.webview(func(o *options) {
		o.NewWindowReqHandler = func(_ string, r wry.NewWindowFeatures) wry.NewWindowResponse {
			if own == nil {
				var err error
				if own, err = f.make(target, false, func(o *options) {
					o.ID = ptr("own")
					o.WebViewConfiguration = r.Opener.TargetConfiguration.(Owned).Clone()
				}); err != nil {
					t.Fatal(err)
				}
			}
			return wry.NewWindowResponseCreate{WebView: answer()}
		}
	})
	var given Owned
	answer = func() any { given = own.RawWebView().(Owned); return given }
	if created := f.open(v, "a:b"); created != own.webview || given.Get() != 0 {
		t.Errorf("%#x, not %#x; still owned: %#x", created, own.webview, given.Get())
	}
	own.Close()
	// Objects of this package that are not web views. The reference is used up, or the fake finds it.
	for name, object := range map[string]ID{"configuration": f.o(v.webview).config, "controller": v.manager, "store": v.dataStore} {
		answer = func() any { given = NewOwned(f.Retain(object)); return given }
		before, refs := len(f.log), f.o(object).refs
		if created := f.open(v, "a:b"); created != 0 || given.Get() != 0 || f.o(object).refs != refs {
			t.Errorf("a %s: %#x, %d references, not %d", name, created, f.o(object).refs, refs)
		}
		if position(f.log[before:], "log: wry: NewWindowResponseCreate") < 0 {
			t.Errorf("a %s is not reported", name)
		}
	}
	for _, wrong := range []any{nil, 7, Owned{}, given} {
		answer = func() any { return wrong }
		before := len(f.log)
		if created := f.open(v, "a:b"); created != 0 {
			t.Errorf("%v is a web view", wrong)
		}
		if position(f.log[before:], "log: wry: NewWindowResponseCreate") < 0 {
			t.Errorf("%v is not reported", wrong)
		}
	}
}

// Drag and drop.

func TestDragDrop(t *testing.T) {
	f := newFake(t)
	var events []wry.DragDropEvent
	take := true
	v, _ := f.webview(func(o *options) {
		o.DragDropHandler = func(e wry.DragDropEvent) bool { events = append(events, e); return take }
	})
	info := f.object("dragging info")
	defer f.drop(info)
	i := f.o(info)
	i.event.at, i.paths, i.filenames = NSPoint{10.9, 100.5}, []string{"/a", "/b"}, []string{"/old"}
	f.superDrag, f.superDrop = 8, true

	drag := func() (uint, uint, bool) {
		events = nil
		a, b, c := webviewDraggingEntered(v.webview, info), webviewDraggingUpdated(v.webview, info), webviewPerformDragOperation(v.webview, info)
		webviewDraggingExited(v.webview, info)
		return a, b, c
	}
	f.o(v.webview).frame.Size.Height = 600
	// The position is cut, not rounded.
	at := [2]int32{10, 499}
	want := []wry.DragDropEvent{wry.DragDropEnter{Paths: i.paths, Position: at}, wry.DragDropOver{Position: at}, wry.DragDropDrop{Paths: i.paths, Position: at}, wry.DragDropLeave{}}
	f.log = nil
	if a, b, c := drag(); a != nsDragOperationCopy || b != nsDragOperationCopy || !c || position(f.log, "super") >= 0 {
		t.Errorf("taken: %d %d %v", a, b, c)
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("%+v\nnot\n%+v", events, want)
	}
	take = false
	if a, b, c := drag(); a != 8 || b != 8 || !c || len(events) != 4 {
		t.Errorf("left to WebKit: %d %d %v", a, b, c)
	}
	checkOrder(t, f.log, "super draggingEntered: webview dragging info", "super draggingUpdated:", "super performDragOperation:", "super draggingExited:")
	f.superDrag, f.superDrop = nsDragOperationNone, false
	if a, b, c := drag(); a != nsDragOperationNone || b != nsDragOperationCopy || c {
		t.Errorf("refused by WebKit: %d %d %v", a, b, c)
	}
	i.paths = nil
	if drag(); !reflect.DeepEqual(events[0], wry.DragDropEnter{Paths: []string{"/old"}, Position: at}) {
		t.Errorf("the older type: %+v", events[0])
	}
	i.filenames = nil
	if drag(); events[0].(wry.DragDropEnter).Paths != nil {
		t.Errorf("no files: %+v", events[0])
	}

	// Without a handler WebKit decides.
	f.superDrag = 8
	none, _ := f.webview(func(o *options) { o.ID = ptr("none") })
	if webviewDraggingEntered(none.webview, info) != 8 {
		t.Error("a handler that is not there takes the drag")
	}
}

// TestDeparturePageDrags is the row in port/ARCHITECTURE.md.
func TestDeparturePageDrags(t *testing.T) {
	f := newFake(t)
	var events []wry.DragDropEvent
	v, _ := f.webview(func(o *options) {
		o.DragDropHandler = func(e wry.DragDropEvent) bool { events = append(events, e); return true }
		o.Extension.PageDrags = true
	})
	info := f.object("dragging info")
	defer f.drop(info)
	f.superDrag, f.superDrop = nsDragOperationNone, true
	drag := func() (uint, uint, bool) {
		events, f.log = nil, nil
		a, b, c := webviewDraggingEntered(v.webview, info), webviewDraggingUpdated(v.webview, info), webviewPerformDragOperation(v.webview, info)
		webviewDraggingExited(v.webview, info)
		return a, b, c
	}
	if a, b, c := drag(); a != nsDragOperationNone || b != nsDragOperationNone || !c || events != nil {
		t.Errorf("without files: %d %d %v %+v", a, b, c, events)
	}
	checkOrder(t, f.log, "super draggingEntered:", "super draggingUpdated:", "super performDragOperation:", "super draggingExited:")
	f.o(info).paths = []string{"/a"}
	if a, b, c := drag(); a != nsDragOperationCopy || b != nsDragOperationCopy || !c || len(events) != 4 || position(f.log, "super") >= 0 {
		t.Errorf("with a file: %d %d %v %+v", a, b, c, events)
	}
}

// TestQuirkDragPositionOfAChild is the row in port/ARCHITECTURE.md.
func TestQuirkDragPositionOfAChild(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.close()
	var at [2]int32
	v, err := f.make(w, true, func(o *options) {
		o.Bounds = &wry.Rect{Position: tao.LogicalPosition{X: 100, Y: 50}, Size: wry.LogicalSize{Width: 200, Height: 100}}
		o.DragDropHandler = func(e wry.DragDropEvent) bool { at = e.(wry.DragDropOver).Position; return true }
	})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	info := f.object("dragging info")
	defer f.drop(info)
	f.o(info).event.at = NSPoint{100, 550} // the top left corner of the child
	if webviewDraggingUpdated(v.webview, info); at != [2]int32{100, -450} {
		t.Errorf("position %v", at)
	}
}

func TestAsI32(t *testing.T) {
	for v, want := range map[float64]int32{1.9: 1, -1.9: -1, 1e10: math.MaxInt32, -1e10: math.MinInt32, math.Inf(1): math.MaxInt32, math.MaxInt32: math.MaxInt32} {
		if got := asI32(v); got != want {
			t.Errorf("%v: %d", v, got)
		}
	}
	if asI32(math.NaN()) != 0 {
		t.Error("NaN")
	}
}

// The mouse.

func TestMouseButtons(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview()
	v.pendingScripts.take()
	event := f.object("event")
	defer f.drop(event)
	e := &f.o(event).event
	for _, c := range []struct {
		fn     func(self, event ID)
		kind   uint
		button int
		want   string // the start of the call
		js     []string
	}{
		{webviewOtherMouseDown, nsEventTypeOtherMouseDown, 3, "WebViewEvaluateJavaScript webview", []string{"Event('mousedown'", "button: 3,"}},
		{webviewOtherMouseDown, nsEventTypeOtherMouseDown, 4, "WebViewEvaluateJavaScript webview", []string{"Event('mousedown'", "button: 4,"}},
		{webviewOtherMouseUp, nsEventTypeOtherMouseUp, 3, "WebViewEvaluateJavaScript webview", []string{"Event('mouseup'", "button: 3,", `"mouseup" === "mouseup"`}},
		{webviewOtherMouseUp, nsEventTypeOtherMouseUp, 4, "WebViewEvaluateJavaScript webview", []string{"Event('mouseup'", "button: 4,"}},
		{webviewOtherMouseDown, nsEventTypeOtherMouseDown, 2, "mouseDown: webview event", nil},
		{webviewOtherMouseUp, nsEventTypeOtherMouseUp, 2, "mouseUp: webview event", nil},
		{webviewOtherMouseDown, nsEventTypeOtherMouseUp, 3, "mouseDown: webview event", nil},
		{webviewOtherMouseUp, nsEventTypeOtherMouseDown, 3, "mouseUp: webview event", nil},
	} {
		f.log = nil
		e.kind, e.button = c.kind, c.button
		c.fn(v.webview, event)
		if len(f.log) != 1 || !strings.HasPrefix(f.log[0], c.want) {
			t.Errorf("%+v: %q", c, f.log)
		}
		for _, js := range c.js {
			if !strings.Contains(f.log[0], js) {
				t.Errorf("%+v: no %q in %s", c, js, f.log[0])
			}
		}
	}
}

func TestMouseEventScript(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview()
	event := f.object("event")
	defer f.drop(event)
	o := f.o(v.webview)
	o.frame, f.pressed = NSRect{NSPoint{10, 20}, NSSize{300, 200}}, 8
	f.o(event).event = fakeEvent{clicks: 2, at: NSPoint{40.5, 70}, mods: nsEventModifierFlagShift | nsEventModifierFlagCommand}
	check := func(name string, want ...string) {
		t.Helper()
		js := createJSClickScript(v.webview, event, true, true)
		if strings.Contains(js, "{x}") || strings.Contains(js, "_key}") || strings.Contains(js, "{event_name}") {
			t.Errorf("%s: something is not filled in:\n%s", name, js)
		}
		for _, w := range want {
			if !strings.Contains(js, w) {
				t.Errorf("%s: no %q in\n%s", name, w, js)
			}
		}
	}
	check("from the bottom", "elementFromPoint(30.5,150)", "clientX: 30.5,", "pageY: 150,", "screenY: window.screenY + 150,",
		"detail: 2,", "buttons: 8,", "shiftKey: true", "metaKey: true", "ctrlKey: false", "altKey: false")
	o.flipped, o.zoom = true, 2
	f.o(event).event.mods = nsEventModifierFlagControl | nsEventModifierFlagOption
	check("flipped and zoomed", "elementFromPoint(15.25,25)", "shiftKey: false", "metaKey: false", "ctrlKey: true", "altKey: true")
	o.zoom = 0
	check("no zoom", "elementFromPoint(30.5,50)")
}

// TestCloseInsideDelegateCallbacks closes the web view, or the window under it, from inside each native
// call that the delegates make, and in the handlers of the application.
func TestCloseInsideDelegateCallbacks(t *testing.T) {
	home(t)
	for name, callback := range map[string]func(*fake, *InnerWebView){
		"navigation": func(f *fake, v *InnerWebView) { f.ask(v, "a:b") },
		"commit":     func(_ *fake, v *InnerWebView) { navigationDidCommit(v.navigationPolicyDelegate, v.webview, 0) },
		"finish":     func(_ *fake, v *InnerWebView) { navigationDidFinish(v.navigationPolicyDelegate) },
		"terminate":  func(_ *fake, v *InnerWebView) { navigationProcessDidTerminate(v.navigationPolicyDelegate) },
		"become": func(f *fake, v *InnerWebView) {
			download := f.object("download")
			navigationActionDidBecomeDownload(v.navigationPolicyDelegate, download)
			f.drop(download)
		},
		"destination": func(f *fake, v *InnerWebView) {
			download := f.download("a:b")
			f.answer(func(b ID) { downloadDecideDestination(v.downloadDelegate, download, "a", b) })
			f.drop(download)
		},
		"completed": func(f *fake, v *InnerWebView) {
			download := f.download("a:b")
			downloadFinished(v.downloadDelegate, download)
			f.drop(download)
		},
		"permission": func(f *fake, v *InnerWebView) {
			f.answer(func(b ID) { uiRequestMediaCapturePermission(v.uiDelegate, wkMediaCaptureTypeCameraAndMicrophone, b) })
		},
		"panel": func(f *fake, v *InnerWebView) {
			params := f.object("params")
			f.answer(func(b ID) { uiRunOpenPanel(v.uiDelegate, params, b) })
			f.drop(params)
		},
		"window": func(f *fake, v *InnerWebView) { f.open(v, "a:b") },
		"drag": func(f *fake, v *InnerWebView) {
			info := f.object("dragging info")
			webviewPerformDragOperation(v.webview, info)
			f.drop(info)
		},
		"mouse": func(f *fake, v *InnerWebView) {
			event := f.object("event")
			f.o(event).event = fakeEvent{kind: nsEventTypeOtherMouseDown, button: 3}
			webviewOtherMouseDown(v.webview, event)
			f.drop(event)
		},
	} {
		for _, what := range []string{"web view", "window"} {
			reached := true
			for n := 1; reached; n++ {
				reached = false
				f := startFake(t)
				f.panel.answer, f.created = nsModalResponseOK, true
				w := f.window()
				var v *InnerWebView
				calls := 0
				step := func() {
					if calls++; calls == n && v != nil {
						reached = true
						if what == "window" {
							w.close()
						} else {
							v.Close()
						}
					}
				}
				var err error
				made, err := f.make(w, false, everything, func(o *options) {
					o.NavigationHandler = func(string) bool { step(); return true }
					o.OnPageLoadHandler = func(wry.PageLoadEvent, string) { step() }
					o.OnWebContentProcessTerminateHandler = step
					o.DownloadStartedHandler = func(string, *string) bool { step(); return true }
					o.DownloadCompletedHandler = func(string, *string, bool) { step() }
					o.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { step(); return wry.PermissionResponseAllow }
					o.DragDropHandler = func(wry.DragDropEvent) bool { step(); return false }
					o.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
						step()
						return wry.NewWindowResponseAllow{}
					}
				})
				if err != nil {
					t.Fatal(err)
				}
				_ = made.Eval("waits", nil)
				v = made
				f.onCall = func(int, string) { step() }
				held := f.keep(v.webview) // what WebKit has during a callback
				callback(f, v)
				f.onCall = nil
				f.drop(held)
				v.Close()
				w.close()
				for _, popup := range f.popups() {
					f.closePopup(popup)
				}
				for _, e := range f.end() {
					t.Errorf("%s, %s closed in call %d: %s", name, what, n, e)
				}
				if n > 200 {
					t.Fatalf("%s never ends", name)
				}
			}
		}
	}
}

// TestPopupClosesWhileItOpens closes the new window from inside each call that opens it, from the one that
// attaches its delegate on. No code of the application or of AppKit runs between that call and the one that makes
// the window.
func TestPopupClosesWhileItOpens(t *testing.T) {
	var inside []string
	for n, reached := 1, true; reached; n++ {
		reached = false
		f := startFake(t)
		w := f.window()
		v, err := f.make(w, false, allowWindows)
		if err != nil {
			t.Fatal(err)
		}
		calls, at := 0, 0
		f.onCall = func(_ int, name string) {
			if p := f.popups(); len(p) == 1 && f.o(p[0]).delegate != 0 {
				if calls++; calls == n {
					reached, at = true, len(f.log)
					inside = append(inside, name)
					f.closePopup(p[0])
				}
			}
		}
		created := f.open(v, "a:b")
		f.onCall = nil
		if reached {
			if created != 0 {
				t.Errorf("closed inside %s: WebKit gets %#x", inside[n-1], created)
			}
			for _, step := range []string{"NewWKWebView", "WindowSetContentView", "WindowMakeKeyAndOrderFront"} {
				if position(f.log[at:], step) >= 0 {
					t.Errorf("closed inside %s: %s after that", inside[n-1], step)
				}
			}
			if n := len(uiDelegates[v.uiDelegate].newWindows.all); n != 0 {
				t.Errorf("closed inside %s: %d entries", inside[len(inside)-1], n)
			}
		}
		for _, p := range f.popups() {
			if reached {
				t.Errorf("closed inside %s: a window is open", inside[n-1])
			}
			f.closePopup(p)
		}
		v.Close()
		w.close()
		for _, e := range f.end() {
			t.Errorf("round %d, closed inside %q: %s", n, inside, e)
		}
	}
	for _, name := range []string{"WindowSetDelegate", "NewWKWebView", "WebViewSetUIDelegate", "WindowSetContentView", "WindowMakeKeyAndOrderFront"} {
		if !slices.Contains(inside, name) {
			t.Errorf("never closed inside %s, only %q", name, inside)
		}
	}
}

// TestWindowFeatures has the order of the questions. Whether the window can be resized is asked only for
// NewWindowResponseAllow.
func TestWindowFeatures(t *testing.T) {
	for _, allow := range []bool{false, true} {
		t.Run(fmt.Sprint(allow), func(t *testing.T) {
			f := newFake(t)
			v, _ := f.webview(func(o *options) {
				o.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
					f.log = append(f.log, "asked")
					if allow {
						return wry.NewWindowResponseAllow{}
					}
					return wry.NewWindowResponseDeny{}
				}
			})
			f.log = nil
			f.open(v, "a:b")
			var got []string
			for _, entry := range f.log {
				if name, ok := strings.CutPrefix(entry, "WindowFeatures"); ok || entry == "asked" {
					got = append(got, strings.TrimSuffix(name, " features"))
				}
			}
			want := []string{"Width", "Height", "X", "Y", "asked"}
			if allow {
				want = append(want, "AllowsResizing")
			}
			if !slices.Equal(got, want) {
				t.Errorf("allow %v: %q, not %q", allow, got, want)
			}
			for _, p := range f.popups() {
				f.closePopup(p)
			}
		})
	}
}

// TestPageLoadPanics has a handler that panics when the first page starts. Scripts do not wait after that.
func TestPageLoadPanics(t *testing.T) {
	f := newFake(t)
	v, _ := f.webview(func(o *options) {
		o.OnPageLoadHandler = func(wry.PageLoadEvent, string) { panic("on purpose") }
	})
	if err := v.Eval("early", nil); err != nil {
		t.Fatal(err)
	}
	navigationDidCommit(v.navigationPolicyDelegate, v.webview, 0)
	if err := v.Eval("late", nil); err != nil {
		t.Fatal(err)
	}
	checkOrder(t, f.log, "WebViewEvaluateJavaScript webview early", "WebViewEvaluateJavaScript webview late")
}

// The fake checks every retain and release, including those inside delegate
// callbacks. Hold the sender and receiver as WebKit may for a late message.
func TestPopupCloseOrders(t *testing.T) {
	for _, first := range []string{"script", "title bar", "quit", "before notification", "during callback"} {
		t.Run(first, func(t *testing.T) {
			f := newFake(t)
			v, w := f.webview(allowWindows)
			view := f.keep(f.open(v, ""))
			other := f.open(v, "about:blank")
			popups := f.popups()
			if view == 0 || len(popups) != 2 {
				t.Fatal("missing popup")
			}
			delegate := f.keep(f.o(view).ui)
			v.Close()
			w.close()
			f.AutoreleasePool(func() {
				popupDidClose(delegate, other)
				if len(f.popups()) != 2 {
					t.Fatal("a callback for another view closed a window")
				}
				switch first {
				case "script":
					popupDidClose(delegate, view)
				case "title bar":
					f.closePopup(popups[0])
				case "quit":
					ClosePopups()
				case "before notification", "during callback":
					reenterAt := "ViewRemoveFromSuperview"
					if first == "before notification" {
						reenterAt = "WindowClose"
					}
					f.onCall = func(_ int, name string) {
						if name == reenterAt {
							f.onCall = nil
							popupDidClose(delegate, view)
							ClosePopups()
						}
					}
					popupDidClose(delegate, view)
					if f.onCall != nil {
						t.Error("did not reenter")
					}
				}
				popupDidClose(delegate, view)
				quit := first == "quit" || first == "before notification" || first == "during callback"
				if !f.o(popups[0]).closed || f.o(popups[1]).closed != quit {
					t.Errorf("unexpected open windows %v", f.popups())
				}
				ClosePopups()
				ClosePopups()
				f.live(view, "return to WebKit")
			})
			f.drop(delegate)
			f.drop(view)
			want := 2
			if first == "title bar" {
				want--
			}
			got := 0
			for _, line := range f.log {
				if line == "WindowClose" {
					got++
				}
			}
			if got != want {
				t.Errorf("got %d native close calls, want %d", got, want)
			}
		})
	}
}
