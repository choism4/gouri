//go:build darwin && !ios

package wkwebview

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/wry"
)

// The tests in this file use the real Objective-C runtime, but make no window and no web
// view, so they run everywhere. What needs one is in e2e_darwin_test.go.

func TestNativeClasses(t *testing.T) {
	c := classes()
	if c.err != nil {
		t.Fatal(c.err)
	}
	for class, methods := range map[pureobjc.Class][]string{
		c.webview: {"performKeyEquivalent:", "acceptsFirstMouse:", "draggingEntered:", "draggingUpdated:", "performDragOperation:",
			"draggingExited:", "otherMouseDown:", "otherMouseUp:", "initWithFrame:configuration:", "setPageZoom:", "_inspector"},
		c.parent:  {"keyDown:", "drawRect:"},
		c.message: {"userContentController:didReceiveScriptMessage:"},
		c.title:   {"observeValueForKeyPath:ofObject:change:context:"},
		c.scheme:  {"webView:startURLSchemeTask:", "webView:stopURLSchemeTask:"},
		c.navigation: {"webView:decidePolicyForNavigationAction:decisionHandler:", "webView:decidePolicyForNavigationResponse:decisionHandler:",
			"webView:didFinishNavigation:", "webView:didCommitNavigation:", "webView:navigationAction:didBecomeDownload:",
			"webView:navigationResponse:didBecomeDownload:", "webViewWebContentProcessDidTerminate:"},
		c.download: {"download:decideDestinationUsingResponse:suggestedFilename:completionHandler:", "downloadDidFinish:",
			"download:didFailWithError:resumeData:"},
		c.ui: {"webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:",
			"webView:requestMediaCapturePermissionForOrigin:initiatedByFrame:type:decisionHandler:",
			"webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"},
		windowDelegateClass(): {"windowWillClose:"},
	} {
		for _, method := range methods {
			if !get[bool](ID(class), "instancesRespondToSelector:", objc.Sel(method)) {
				t.Errorf("class %#x does not respond to %s", class, method)
			}
		}
	}
	for class, name := range map[pureobjc.Class]string{
		c.scheme: "WKURLSchemeHandler", c.navigation: "WKNavigationDelegate", c.download: "WKDownloadDelegate",
		c.ui: "WKUIDelegate", windowDelegateClass(): "NSWindowDelegate",
	} {
		// A protocol that the runtime does not know is not adopted; WebKit asks for the methods.
		if p := pureobjc.GetProtocol(name); p != nil && !get[bool](ID(class), "conformsToProtocol:", p) {
			t.Errorf("a class does not adopt %s", name)
		}
	}
}

// TestNativeExceptions makes the real WebKit raise the exceptions that upstream catches. An exception that got
// through would end the program. WebKit ends it too if a configuration is made away from the main thread, so this
// is a child process. It has no window and no web view.
func TestNativeExceptions(t *testing.T) {
	guitest.Require(t) // it opens no window, but starts this binary again
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"=exceptions")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func exceptionsChild() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	sys.AutoreleasePool(func() {
		config := sys.NewConfiguration()
		defer sys.Release(config)
		handler := createURLSchemeHandler("exceptions", 0)
		defer sys.Release(handler)
		for _, c := range []struct {
			scheme string
			ok     bool
		}{
			{"tauri", true}, {"tauri", false}, {"TAURI", false}, {"asset+a.b-1", true},
			{"http", false}, {"HTTPS", false}, {"file", false}, {"about", false}, {"data", false}, {"blob", false},
			{"", false}, {"1a", false}, {"a_b", false}, {"a b", false}, {"é", false}, {"-a", false},
		} {
			if ok := sys.ConfigurationSetURLSchemeHandler(config, handler, c.scheme); ok != c.ok {
				fail("scheme %q: %v", c.scheme, ok)
			}
		}

		// The first handler is not ours, as in a configuration that the application brings.
		controller := sys.ConfigurationUserContentController(config)
		defer sys.Release(controller)
		if !sys.ControllerAddScriptMessageHandler(controller, handler, "ipc") {
			fail("the first message handler is refused")
		}
		sys.AutoreleasePool(func() {
			delegate := newWryWebViewDelegate(controller, 0, func(wry.Request[string]) {})
			if delegate == 0 {
				fail("no delegate")
			}
			sys.Release(delegate)
		})
		if len(messageDelegates) != 0 {
			fail("the delegate was refused and is still retained")
		}
		sys.ControllerRemoveScriptMessageHandler(controller, "ipc")

		if major, _, _ := operatingSystemVersion(); major >= 14 {
			store := sys.NonPersistentDataStore()
			defer sys.Release(store)
			c := &creation{attributes: &wry.WebViewAttributes{}, osMajor: major}
			for _, c.attributes.ProxyConfig = range nativeProxies {
				if err := c.setProxy(store); err != nil {
					fail("%v: %v", c.attributes.ProxyConfig, err)
				}
				if n := len(elements(send(store, "proxyConfigurations"))); n != 1 {
					fail("%v: %d proxies", c.attributes.ProxyConfig, n)
				}
			}
		}

		// An object that is no task refuses the messages of one, and so does a task that WebKit has stopped.
		if sys.TaskDidReceiveResponse(handler, 0) || sys.TaskDidReceiveData(handler, nil) || sys.TaskDidFinish(handler) {
			fail("a message has been answered")
		}
	})
	return errors.Join(errs...)
}

var nativeProxies = []wry.ProxyConfig{
	wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: "127.0.0.1", Port: "3128"}},
	wry.ProxyConfigSocks5{Endpoint: wry.ProxyEndpoint{Host: "localhost", Port: "1080"}},
}

// TestNativeProxy makes the objects of Network.framework. Nothing connects.
func TestNativeProxy(t *testing.T) {
	if major, _, _ := operatingSystemVersion(); major < 14 {
		t.Skip("needs macOS 14")
	}
	for _, socks5 := range []bool{false, true} {
		endpoint, err := newNWEndpoint(wry.ProxyEndpoint{Host: "localhost", Port: "1080"})
		if err != nil {
			t.Fatal(err)
		}
		proxy := sys.NewProxyConfig(endpoint, socks5)
		if proxy == 0 {
			t.Errorf("SOCKS %v: no configuration", socks5)
		}
		sys.Release(proxy)
		sys.Release(endpoint)
	}
}

// TestNativeSender asks for the selectors that say who sent a request; the objects exist only in a page.
func TestNativeSender(t *testing.T) {
	if err := objc.LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	for name, methods := range map[string][]string{
		"WKURLSchemeTaskImpl": {"_frame"}, "WKFrameInfo": {"isMainFrame", "request", "webView"}, "WKScriptMessage": {"frameInfo"},
	} {
		for _, method := range methods {
			if !get[bool](class(name), "instancesRespondToSelector:", objc.Sel(method)) {
				t.Errorf("%s has no %s", name, method)
			}
		}
	}
}

func TestNativeVersion(t *testing.T) {
	version, err := platformWebViewVersion()
	if err != nil || version == "" || version[0] < '1' || version[0] > '9' {
		t.Errorf("version %q, %v", version, err)
	}
	if major, _, _ := operatingSystemVersion(); major < 11 {
		t.Errorf("macOS %d", major)
	}
	if _, err := sys.BundleVersion("org.example.missing"); err == nil {
		t.Error("a bundle that does not exist has a version")
	}
}

func TestNativeJSON(t *testing.T) {
	sys.AutoreleasePool(func() {
		array := objc.NSArray(objc.NSString("a\"b"), send(class("NSNumber"), "numberWithInt:", int32(3)))
		for name, c := range map[string]struct {
			value objcID
			json  string
			ok    bool
		}{
			"string":       {objc.NSString("é\"\x00"), `"é\"\u0000"`, true},
			"empty string": {objc.NSString(""), `""`, true},
			"bool":         {send(class("NSNumber"), "numberWithBool:", true), "true", true},
			"number":       {send(class("NSNumber"), "numberWithDouble:", 1.5), "1.5", true},
			"null":         {send(class("NSNull"), "null"), "null", true},
			"array":        {array, `["a\"b",3]`, true},
			// NSJSONSerialization raises an exception for these.
			"date":     {date(0), "", false},
			"infinity": {send(class("NSNumber"), "numberWithDouble:", inf()), "", false},
		} {
			if json, ok := sys.JSON(ID(c.value)); json != c.json || ok != c.ok {
				t.Errorf("%s: %q, %v", name, json, ok)
			}
		}
	})
}

func inf() float64 { zero := 0.0; return 1 / zero }

// TestNativeBlock calls blocks through their address, as those of WebKit are called.
func TestNativeBlock(t *testing.T) {
	var got []uintptr
	withBlock(func(_ pureobjc.Block, v uintptr) { got = append(got, v) }, func(b pureobjc.Block) {
		sys.CallBlockInt(ID(b), 2)
		sys.CallBlockID(ID(b), 0)
		sys.CallBlockID(ID(b), 0x1234)
	})
	sys.CallBlockInt(0, 1) // no block is no call
	if len(got) != 3 || got[0] != 2 || got[1] != 0 || got[2] != 0x1234 {
		t.Errorf("%#x", got)
	}
}

func TestNativeFileURL(t *testing.T) {
	sys.AutoreleasePool(func() {
		url := sys.FileURLWithPath("/a b/c#?.txt")
		defer sys.Release(url)
		if got := text(send(url, "path")); got != "/a b/c#?.txt" || !get[bool](url, "isFileURL") {
			t.Errorf("%q", got)
		}
	})
}

// TestNativeWebViewClass asks for the class of what is no web view. TestE2ENativeWebView has a real one.
func TestNativeWebViewClass(t *testing.T) {
	sys.AutoreleasePool(func() {
		for _, object := range []ID{ID(objc.NSString("a")), ID(class("NSObject"))} {
			if mac.IsWKWebView(object) {
				t.Errorf("%#x is a web view", object)
			}
		}
	})
}

// TestNativePasteboard uses a pasteboard of its own, not the one of the user.
func TestNativePasteboard(t *testing.T) {
	guitest.Require(t) // it needs the pasteboard service
	sys.AutoreleasePool(func() {
		dir := t.TempDir()
		pasteboard := ID(send(class("NSPasteboard"), "pasteboardWithUniqueName"))
		defer send(pasteboard, "releaseGlobally")
		clear := func() { get[int](pasteboard, "clearContents") }
		clear()
		if fileURLPaths(pasteboard) != nil || filenames(pasteboard) != nil {
			t.Error("an empty pasteboard has files")
		}
		file := sys.FileURLWithPath(dir)
		defer sys.Release(file)
		reference := send(file, "fileReferenceURL")
		page := sys.URLWithString("https://example.com/")
		defer sys.Release(page)
		get[bool](pasteboard, "writeObjects:", objc.NSArray(obj(page), reference))
		want := text(send(ID(send(ID(reference), "filePathURL")), "path"))
		if got := fileURLPaths(pasteboard); len(got) != 1 || got[0] != want || want == "" {
			t.Errorf("files %q, want %q", got, want)
		}
		clear()
		kind := stringConstant("NSFilenamesPboardType")
		send(pasteboard, "declareTypes:owner:", objc.NSArray(kind), objcID(0))
		get[bool](pasteboard, "setPropertyList:forType:", objc.NSArray(objc.NSString("/a"), objc.NSString("/b")), kind)
		if got := filenames(pasteboard); len(got) != 2 || got[0] != "/a" || got[1] != "/b" {
			t.Errorf("names %q", got)
		}
	})
}

func TestNativeRequest(t *testing.T) {
	sys.AutoreleasePool(func() {
		if url := sys.URLWithString(""); url != 0 {
			t.Error("an empty URL is one")
		}
		url := sys.URLWithString("tauri://localhost/a%20b?c#d")
		defer sys.Release(url)
		request := sys.RequestWithURL(url)
		defer sys.Release(request)
		sys.RequestAddHeader(request, "X-One", "1")
		sys.RequestAddHeader(request, "X-One", "2")
		send(request, "setHTTPMethod:", objc.NSString("POST"))
		send(request, "setHTTPBody:", objc.NSData([]byte("body")))

		got, err := readRequest(request, url)
		if err != nil {
			t.Fatal(err)
		}
		if got.URI.String() != "tauri://localhost/a%20b?c" || got.Method.String() != "POST" || string(got.Body) != "body" {
			t.Errorf("%v %v %q", got.Method, got.URI, got.Body)
		}
		if v, _ := got.Headers.GetStr("x-one"); string(v.Bytes()) != "1,2" {
			t.Errorf("header %q", v.Bytes())
		}

		body := strings.Repeat("0123456789", 20_000) // more than one buffer
		stream := send(class("NSInputStream"), "inputStreamWithData:", objc.NSData([]byte(body)))
		send(request, "setHTTPBodyStream:", stream)
		if got, err = readRequest(request, url); err != nil || string(got.Body) != body {
			t.Errorf("%d bytes of a stream, %v", len(got.Body), err)
		}
	})
}

func TestNativeResponse(t *testing.T) {
	sys.AutoreleasePool(func() {
		url := sys.URLWithString("tauri://localhost/")
		defer sys.Release(url)
		response := sys.NewHTTPURLResponse(url, 206, "HTTP/1.1", map[string]string{"content-type": "text/plain"})
		if response == 0 {
			t.Fatal("no response")
		}
		defer sys.Release(response)
		if status := get[int](response, "statusCode"); status != 206 {
			t.Errorf("status %d", status)
		}
		if mime := text(send(response, "MIMEType")); mime != "text/plain" {
			t.Errorf("type %q", mime)
		}
	})
}

// TestNativeCookies takes cookies through NSHTTPCookie and back.
func TestNativeCookies(t *testing.T) {
	expires := time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	yes, no := true, false
	domain, dotted, path, lax, strict, none := "example.com", ".example.com", "/p", wry.SameSiteLax, wry.SameSiteStrict, wry.SameSiteNone
	for name, c := range map[string]struct{ in, out wry.Cookie }{
		"session": {
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path},
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path, Secure: &no, HTTPOnly: &no, SameSite: &none},
		},
		"all": {
			wry.Cookie{Name: "a", Value: "b", Domain: &dotted, Path: &path, Expires: &expires, Secure: &yes, HTTPOnly: &yes, SameSite: &lax},
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path, Expires: &expires, Secure: &yes, HTTPOnly: &yes, SameSite: &lax},
		},
		"strict": {
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path, SameSite: &strict},
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path, Secure: &no, HTTPOnly: &no, SameSite: &strict},
		},
		// An upstream quirk: NSHTTPCookie only looks whether there is a value, and "FALSE" is one.
		"explicit no": {
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path, Secure: &no, HTTPOnly: &no},
			wry.Cookie{Name: "a", Value: "b", Domain: &domain, Path: &path, Secure: &yes, HTTPOnly: &yes, SameSite: &none},
		},
	} {
		sys.AutoreleasePool(func() {
			native, err := cookieIntoWKWebView(&c.in)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				return
			}
			defer sys.Release(native)
			if got, want := describeCookie(cookieFromWKWebView(readCookie(native))), describeCookie(c.out); got != want {
				t.Errorf("%s:\n%s\nnot\n%s", name, got, want)
			}
		})
	}
}

// TestNativeRunLoop shows whether waitForBlockingOperation can get an answer: work queued for
// the main thread has to run while the main run loop accepts input. It needs the main thread, so it
// runs in a child process, which makes no window.
func TestNativeRunLoop(t *testing.T) {
	guitest.Require(t) // it opens no window, but starts this binary again
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"=runloop")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}

func runLoopChild() error {
	if !sys.IsMainThread() {
		return errors.New("not on the main thread")
	}
	answer := make(chan int, 1)
	if err := sys.ExecAsync(func() { answer <- 1 }); err != nil {
		return err
	}
	_, err := waitForBlockingOperation(answer)
	return err
}

const childVariable = "GOURI_WRY_WKWEBVIEW_CHILD"

var children = map[string]func() error{"runloop": runLoopChild, "exceptions": exceptionsChild}

func init() {
	if os.Getenv(childVariable) != "" {
		runtime.LockOSThread() // the main goroutine is on the main thread here, and stays
	}
}

func TestMain(m *testing.M) {
	name := os.Getenv(childVariable)
	if name == "" {
		os.Exit(m.Run())
	}
	child, ok := children[name]
	if !ok {
		println("no child", name)
		os.Exit(2)
	}
	if err := child(); err != nil {
		println(err.Error())
		os.Exit(1)
	}
	os.Exit(0)
}
