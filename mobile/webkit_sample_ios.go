// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Simulator fixture for both application delegate and scene launches.
package main

/*
#include <stdlib.h>
#include "webkit_ios.h"
void wkRecord(const char *);
*/
import "C"

import (
	"strings"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
	wk "github.com/choism4/gouri/internal/port/wry/wkwebview"
)

type sampleRoot webID

func (root sampleRoot) WindowHandle() (any, error) {
	return wk.UIKitWindowHandle{UIView: webID(root)}, nil
}

// The fixture has no navigation, download, drag or UI policy. I5 supplies
// the delegates. The first IPC message proves that the page has committed.
type fixtureDelegates struct {
	wk.Delegates
	pending *wk.PendingScripts
}

func (d *fixtureDelegates) NewNavigationDelegate(p wk.NavigationDelegateParams) (webID, error) {
	d.pending = p.PendingScripts
	return 0, nil
}
func (*fixtureDelegates) NewUIDelegate(func(string, wry.NewWindowFeatures) wry.NewWindowResponse, func(wry.PermissionKind) wry.PermissionResponse) (webID, error) {
	return 0, nil
}

var sampleViews = map[tao.WindowId]wry.InnerWebView{}

func installWebKit() { wk.InstallUIKit(webHost{}) }
func closeSample(id tao.WindowId) {
	if view := sampleViews[id]; view != nil {
		delete(sampleViews, id)
		if err := view.Close(); err != nil {
			panic(err)
		}
	}
}

func exerciseWebKit(id tao.WindowId, root webID) {
	d := &fixtureDelegates{}
	backend := wk.UIKitBackend{Backend: wk.Backend{Delegates: d}}
	a := wry.DefaultWebViewAttributes()
	a.DownloadStartedHandler = nil
	p := wry.DefaultPlatformSpecificWebViewAttributes()
	a.DocumentTitleChangedHandler = func(string) {}
	a.CustomProtocols["tauri"] = func(_ string, request wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		if request.URI.String() != "tauri://localhost/" {
			panic("unexpected sample URL")
		}
		reply := wry.DefaultResponse([]byte(page))
		reply.Headers.Insert(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue("text/html"))
		responder.Respond(reply)
	}
	a.IPCHandler = func(request wry.Request[string]) {
		view := sampleViews[id]
		if view == nil {
			return
		}
		reply := invoke(request.Body)
		if strings.HasPrefix(reply, "{") {
			scripts := d.pending.Take()
			for _, frame := range strings.Split(reply, "\n") {
				scripts = append(scripts, "receive("+frame+")")
			}
			for _, script := range scripts {
				if err := view.Eval(script, nil); err != nil {
					panic(err)
				}
			}
		} else {
			text := C.CString(reply)
			defer C.free(unsafe.Pointer(text))
			C.wkRecord(text)
		}
	}

	// Exercise the exception boundary without relying on a private SDK key.
	if C.wkSetBoolForKey(C.uintptr_t(root), strID("gouriMissingProperty"), 1) != 0 {
		panic("unexpected KVC success")
	}
	before := C.wkLiveHandlers()
	first, err := backend.New(sampleRoot(root), &a, &p)
	if err != nil {
		panic(err)
	}
	if C.wkLiveHandlers() != before+2 {
		panic("missing IPC or title handler")
	}
	raw := first.(*wk.InnerWebView).RawWebView().(wk.Owned)
	defer raw.Release()
	if err := first.Close(); err != nil {
		panic(err)
	}
	if parent := (webHost{}).ViewSuperview(raw.Get()); parent != 0 {
		webHost{}.Release(parent)
		panic("closed web view still attached")
	}
	raw.Release()
	if C.wkLiveHandlers() != before {
		panic("detached handler still retained")
	}
	C.gouri_sample(0, 5)
	url := "tauri://localhost/"
	a.URL = &url
	view, err := backend.New(sampleRoot(root), &a, &p)
	if err != nil {
		panic(err)
	}
	sampleViews[id] = view
}
