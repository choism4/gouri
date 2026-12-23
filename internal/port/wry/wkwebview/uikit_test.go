// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import (
	"fmt"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/wkwebview/ios"
)

type uiFake struct {
	*fake
	backgrounds []ID
	focus       ID
	color       *wry.RGBA
}

func (f *uiFake) SetLimitsNavigationsToAppBoundDomains(config ID) { defer f.on("Limit", config)() }
func (f *uiFake) SetBoolForKey(id ID, key string, on bool) {
	if key == "allowsInlineMediaPlayback" {
		defer f.on("Inline", id, on)()
		return
	}
	f.fake.SetBoolForKey(id, key, on)
}
func (f *uiFake) Color(c *wry.RGBA) ID       { f.color = c; return f.made("Color", "color") }
func (f *uiFake) SetOpaque(view ID, on bool) { defer f.on("Opaque", view, on)() }
func (f *uiFake) SetViewBackground(view, color ID) {
	defer f.on("Background", view, color)()
	f.backgrounds = append(f.backgrounds, view)
}
func (f *uiFake) ScrollView(view ID) ID         { defer f.on("Scroll", view)(); return f.object("scroll") }
func (f *uiFake) SetBounces(scroll ID, on bool) { defer f.on("Bounce", scroll, on)() }
func (f *uiFake) BecomeFirstResponder(win ID)   { defer f.on("Responder", win)(); f.focus = win }

type uiWindow struct{ *window }

func (w uiWindow) WindowHandle() (any, error) {
	_, err := w.window.WindowHandle()
	return UIKitWindowHandle{w.view}, err
}
func newUIFake(t *testing.T) (*uiFake, uiWindow, UIKitBackend) {
	f := &uiFake{fake: newFake(t)}
	previous := half
	t.Cleanup(func() { half = previous })
	sys = nil
	InstallUIKit(f)
	win := uiWindow{f.window()}
	t.Cleanup(win.close)
	return f, win, UIKitBackend{Backend{&delegates{f: f.fake}}}
}

func TestUIKitRecycledObjects(t *testing.T) {
	f, w, b := newUIFake(t)
	start := f.next
	var got []request
	var ids []ID
	var messages []int
	for turn := range 2 {
		o := attributes(asynchronous(&got))
		o.IPCHandler = func(wry.Request[string]) { messages = append(messages, turn) }
		o.DocumentTitleChangedHandler = func(string) { messages = append(messages, turn) }
		o.InputAccessoryViewBuilder = func(any) any { messages = append(messages, turn); return nil }
		inner, err := b.New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
		if err != nil {
			t.Fatal(err)
		}
		v := inner.(*InnerWebView)
		task := f.start(v.webview, "tauri://localhost/")
		current := []ID{v.webview, v.manager, v.ipcHandlerDelegate, v.documentTitleChangedObserver, f.o(task).handler, v.navigationPolicyDelegate, v.uiDelegate, task}
		if turn == 0 {
			ids = current
		} else {
			if !slices.Equal(ids, current) {
				t.Fatal("addresses were not reused")
			}
			got[0].r.Respond(response(t, 200, "stale"))
			if f.o(task).state != "" {
				t.Fatal("answered replacement task")
			}
			got[1].r.Respond(response(t, 200, "current"))
			if f.o(task).state != "finished" || string(f.o(task).body) != "current" {
				t.Fatal("replacement task")
			}
		}
		f.post(v.webview, "message", "tauri://localhost/", true)
		UIKitObserve(v.documentTitleChangedObserver, v.webview, "title")
		if result, super := UIKitAccessory(v.webview); result != 0 || super {
			t.Fatal("suppression")
		}
		f.drop(task)
		if err := v.Close(); err != nil {
			t.Fatal(err)
		}
		if err := v.Close(); err != nil {
			t.Fatal(err)
		}
		f.drain()
		for id, obj := range f.objects {
			if id > start && obj.refs != 0 {
				t.Fatalf("leaked %s", obj.kind)
			}
		}
		if len(webviews)+len(controllerRefCount)+len(messageDelegates)+len(titleObservers)+len(schemeHandlers)+len(schemeTasks) != 0 {
			t.Fatal("live registration after detach")
		}
		f.next = start
	}
	if !slices.Equal(messages, []int{0, 0, 0, 1, 1, 1}) {
		t.Fatal(messages)
	}
}

func TestUIKitConfiguration(t *testing.T) {
	for _, version := range [][3]int{{13, 0, 0}, {14, 0, 0}, {15, 3, 0}, {15, 4, 0}, {16, 6, 0}, {17, 0, 0}} {
		t.Run(fmt.Sprintf("%d.%d", version[0], version[1]), func(t *testing.T) {
			f, w, b := newUIFake(t)
			f.os = version
			o := attributes()
			o.LimitNavigationsToAppBoundDomains = true
			o.JavaScriptDisabled = true
			o.Autoplay = true
			o.DataStoreIdentifier = &[16]byte{7}
			o.WebViewConfiguration = "macOS only"
			view, err := b.New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
			if err != nil {
				t.Fatal(err)
			}
			v := view.(*InnerWebView)
			defer v.Close()
			checkOrder(t, f.log, "ConfigurationDisallowContentJavaScript", "Inline configuration true", "ConfigurationSetMediaTypes", "InitWryWebView", "Color", "Opaque webview false", "Background view color", "Background webview color", "ViewSetAutoresizingMask", "Scroll", "Bounce scroll false", "ViewAddSubview")
			if (position(f.log, "Limit") >= 0) != (version[0] >= 14) || (position(f.log, "DataStoreForIdentifier") >= 0) != (version[0] >= 17) || (position(f.log, "PreferencesSetElementFullscreenEnabled") >= 0) != (version[0] > 15 || version[0] == 15 && version[1] >= 4) {
				t.Fatal(f.log)
			}
			if UIKitChild(v.webview) || f.color != nil || f.o(v.webview).mask != 18 || f.o(v.webview).frame != f.o(w.view).frame {
				t.Fatal("initial appearance")
			}
			if _, super := UIKitAccessory(v.webview); !super {
				t.Fatal("missing superclass call")
			}
			color := wry.RGBA{R: 8, G: 101, B: 221, A: 25}
			if err := v.SetBackgroundColor(color); err != nil || *f.color != color || !slices.Equal(f.backgrounds, []ID{w.view, v.webview, w.view, v.webview}) {
				t.Fatal(f.backgrounds)
			}
			if err := v.FocusParent(); err != nil || f.focus != w.id {
				t.Fatal("responder")
			}
			f.o(v.webview).frame = NSRect{NSPoint{11, 13}, NSSize{41, 57}}
			if err := v.SetBounds(wry.Rect{}); err != nil {
				t.Fatal(err)
			}
			bounds, err := v.Bounds()
			if err != nil || bounds.Position != (tao.LogicalPosition{X: 11, Y: 530}) {
				t.Fatal(bounds, err)
			}
		})
	}
}

func TestUIKitReentrantAccessory(t *testing.T) {
	f, w, b := newUIFake(t)
	parent := newUIKitParent()
	parent.Release()
	o := attributes()
	var v *InnerWebView
	var owned Owned
	o.InputAccessoryViewBuilder = func(value any) any {
		if value != ios.WKWebView(v.webview) {
			t.Fatal("wrong builder argument")
		}
		v.Close()
		owned = NewOwned(f.object("accessory"))
		return owned
	}
	inner, err := b.NewAsChild(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
	if err != nil {
		t.Fatal(err)
	}
	v = inner.(*InnerWebView)
	id := v.webview
	if !UIKitChild(id) || !slices.Equal(f.backgrounds, []ID{id}) {
		t.Fatal("child background")
	}
	result, super := UIKitAccessory(id)
	if result == 0 || super || owned.Get() != 0 || f.o(id).refs != 0 || f.o(result).refs != 1 {
		t.Fatal("incorrect transfer")
	}
	f.drop(result)
}

func TestUIKitFailures(t *testing.T) {
	for _, fail := range []string{"Alloc webview", "InitWryWebView", "Color"} {
		t.Run(fail, func(t *testing.T) {
			f, w, b := newUIFake(t)
			f.fail[fail] = true
			o := attributes()
			v, err := b.New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
			if err == nil || v != nil {
				t.Fatal("allocation failure accepted")
			}
		})
	}
}

func TestUIKitFailedSendAndClosedParent(t *testing.T) {
	f, w, b := newUIFake(t)
	var got []request
	o := attributes(asynchronous(&got))
	if _, err := b.New(w.window, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes); err == nil {
		t.Fatal("accepted AppKit handle")
	}
	inner, err := b.New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
	if err != nil {
		t.Fatal(err)
	}
	v := inner.(*InnerWebView)
	task := f.start(v.webview, "tauri://localhost/")
	UIKitTaskFailed(task)
	UIKitTaskFailed(task)
	got[0].r.Respond(response(t, 200, "rejected"))
	if f.o(task).state != "" || len(schemeTasks) != 0 {
		t.Fatal("sent after WebKit rejected the response")
	}
	f.drop(task)
	v.Close()
	f.onCall = func(_ int, name string) {
		if name == "Scroll" {
			f.onCall = nil
			w.close()
		}
	}
	if _, err := b.New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes); err != ErrWindowClosed {
		t.Fatal(err)
	}
}
