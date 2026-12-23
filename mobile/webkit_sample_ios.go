// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Simulator fixture for both application delegate and scene launches.
package main

/*
#include <stdlib.h>
#include <stdint.h>
void wkRecord(const char *);
void gouri_sample(uintptr_t, int);
*/
import "C"

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
	wk "github.com/choism4/gouri/internal/port/wry/wkwebview"
)

type sampleRoot wk.ID

func (root sampleRoot) WindowHandle() (any, error) {
	return wk.UIKitWindowHandle{UIView: wk.ID(root)}, nil
}

var sampleViews = map[tao.WindowId]wry.InnerWebView{}

func closeSample(id tao.WindowId) {
	if view := sampleViews[id]; view != nil {
		delete(sampleViews, id)
		if err := view.Close(); err != nil {
			panic(err)
		}
	}
}

// weakObject is a zeroing weak reference. The runtime clears it when the object is deallocated.
type weakObject struct{ slot *uintptr }

var (
	storeWeak   func(slot *uintptr, object uintptr) uintptr
	loadWeak    func(slot *uintptr) uintptr // retained
	releaseWeak func(object uintptr)
)

func weak(o wk.Owned) weakObject {
	if storeWeak == nil {
		purego.RegisterLibFunc(&storeWeak, purego.RTLD_DEFAULT, "objc_storeWeak")
		purego.RegisterLibFunc(&loadWeak, purego.RTLD_DEFAULT, "objc_loadWeakRetained")
		purego.RegisterLibFunc(&releaseWeak, purego.RTLD_DEFAULT, "objc_release")
	}
	// The runtime writes to the slot later, so it is C memory.
	slot := (*uintptr)(C.calloc(1, C.size_t(unsafe.Sizeof(uintptr(0)))))
	storeWeak(slot, uintptr(o.Get()))
	return weakObject{slot}
}

func (w weakObject) alive() bool {
	object := loadWeak(w.slot)
	if object != 0 {
		releaseWeak(object)
	}
	return object != 0
}

// page is served from tauri, and calls its commands with a POST to ipc, as a page of Tauri does.
const (
	sampleOrigin = "tauri://localhost"
	sampleInit   = `window.gouriPost = (body) => fetch("ipc://localhost/invoke", {method: "POST", body});
addEventListener("load", () => window.ipc.postMessage("sender"));`
)

func exerciseWebKit(id tao.WindowId, root uintptr) {
	attributes := func() (wry.WebViewAttributes, wry.PlatformSpecificWebViewAttributes) {
		return wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	}

	// WebKit raises an exception for a scheme of its own. It must arrive as an error.
	a, p := attributes()
	a.CustomProtocols["https"] = func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {}
	if _, err := (wk.Backend{}).New(sampleRoot(root), &a, &p); !errors.As(err, new(wry.URLSchemeRegisterError)) {
		panic("https was not refused")
	}
	C.gouri_sample(0, 6)

	// A web view that is closed leaves its parent, and WebKit has nothing left that keeps it or its handlers.
	a, p = attributes()
	a.IPCHandler = func(wry.Request[string]) {}
	a.DocumentTitleChangedHandler = func(string) {}
	first, err := (wk.Backend{}).New(sampleRoot(root), &a, &p)
	if err != nil {
		panic(err)
	}
	raw := first.(*wk.InnerWebView).RawWebView().(wk.Owned)
	manager := first.(*wk.InnerWebView).Manager().(wk.Owned)
	closed := []weakObject{weak(raw), weak(manager)}
	raw.Release()
	manager.Release()
	if err := first.Close(); err != nil {
		panic(err)
	}

	a, p = attributes()
	url := sampleOrigin + "/"
	a.URL = &url
	a.InitializationScripts = append(a.InitializationScripts, wry.InitializationScript{Script: sampleInit})
	respond := func(responder *wry.RequestAsyncResponder, kind, body string) {
		reply := wry.DefaultResponse([]byte(body))
		reply.Headers.Insert(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue(kind))
		reply.Headers.Insert(wry.MustParseHeaderName("access-control-allow-origin"), wry.MustHeaderValue(sampleOrigin))
		responder.Respond(reply)
	}
	a.CustomProtocols["tauri"] = func(_ string, request wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		if request.URI.String() != url {
			panic("unexpected sample URL")
		}
		respond(responder, "text/html", page)
	}
	named := false // the page has sent a message, and WebKit named the page
	run := func(raw string) (result string) {
		view := sampleViews[id]
		if view == nil {
			return "" // the window is gone
		}
		for _, frame := range strings.Split(invoke(raw), "\n") {
			switch {
			case strings.HasPrefix(frame, `{"event"`):
				if err := view.Eval("receive("+frame+")", nil); err != nil {
					panic(err)
				}
			case strings.HasPrefix(frame, "{"):
				result = frame
			default:
				record(frame) // a report of the page, each second
				if closed != nil && named && !slices.ContainsFunc(closed, weakObject.alive) {
					closed = nil
					C.gouri_sample(0, 5)
				}
			}
		}
		return result
	}
	a.CustomProtocols["ipc"] = func(_ string, request wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		origin, _ := request.Headers.GetStr("origin")
		if string(origin.Bytes()) != sampleOrigin || request.Method.String() != "POST" {
			record(fmt.Sprintf("wrong-origin %s %s", request.Method, origin.Bytes()))
		}
		respond(responder, "application/json", run(string(request.Body)))
	}
	a.IPCHandler = func(request wry.Request[string]) {
		sender, _ := http.GetExtension[wry.RequestSender](request.Extensions)
		if named = request.Body == "sender" && sender == (wry.RequestSender{URL: url, ThisWebView: true, MainFrame: true}); !named {
			record(fmt.Sprintf("wrong-sender %q %+v", request.Body, sender))
		}
	}
	view, err := (wk.Backend{}).New(sampleRoot(root), &a, &p)
	if err != nil {
		panic(err)
	}
	sampleViews[id] = view
}

func record(line string) {
	text := C.CString(line)
	defer C.free(unsafe.Pointer(text))
	C.wkRecord(text)
}
