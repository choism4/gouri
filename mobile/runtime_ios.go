// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Runtime variant of the same page and lifecycle comparison.
package main

/*
#include <stdint.h>
void gouri_sample(uintptr_t, int);
*/
import "C"

import (
	"fmt"
	h "github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	rw "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"strings"
)

func runIOSRuntime() {
	factory := rw.Type{System: rw.NativeSystem(loop)}
	app, err := factory.New(rt.RuntimeInitArgs{})
	if err != nil {
		panic(err)
	}
	handle := app.Handle()
	serial := 0
	attach := func(scene string) {
		serial++
		label := fmt.Sprintf("window%d", serial)
		builder := factory.NewWindowBuilder()
		if scene != "" {
			builder = builder.RequestedBySceneIdentifier(scene)
		}
		pending, err := rt.NewPendingWindow(builder, label)
		if err != nil {
			panic(err)
		}
		view, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), label)
		if err != nil {
			pending.Close()
			panic(err)
		}
		pending.Webview = view
		url := sampleOrigin + "/"
		view.URL = url
		view.UriSchemeProtocols["tauri"] = func(_ string, req h.Request[[]byte], respond func(h.Response[[]byte])) {
			if req.URI.String() != url {
				panic("unexpected sample URL")
			}
			r := h.NewResponse([]byte(page))
			r.Headers.Insert(h.MustParseHeaderName("content-type"), h.MustHeaderValue("text/html; charset=utf-8"))
			respond(r)
		}
		view.IpcHandler = func(v rt.DetachedWebview, req h.Request[string]) {
			sender, ok := h.GetExtension[rt.CommittedSender](req.Extensions)
			if !ok || sender.URL != url || sender.Label != label || !sender.MainFrame || sender.FrameUnknown {
				panic("missing WebKit main frame")
			}
			for _, line := range strings.Split(invoke(req.Body), "\n") {
				if strings.HasPrefix(line, "{") {
					if err := v.Dispatcher.EvalScript("receive(" + line + ")"); err != nil {
						panic(err)
					}
				} else {
					record(line)
				}
			}
		}
		win, err := handle.CreateWindow(pending, nil)
		if err != nil {
			panic(err)
		}
		if err := win.Webview.Webview.Dispatcher.WithWebview(func(raw any) {
			v, m, c := raw.(rw.WebviewIOS).IOSWebviewHandles()
			if v == 0 || m == 0 || c == 0 || v == m || v == c || m == c {
				panic("invalid UIKit handles")
			}
			C.gouri_sample(C.uintptr_t(v), 0)
		}); err != nil {
			panic(err)
		}
	}
	if err := app.Run(func(event rt.RunEvent) {
		switch e := event.(type) {
		case rt.RunEventReady:
			attach("")
		case rt.RunEventSceneRequested:
			attach(appleHost{}.SceneID(e.Scene.(uintptr)))
		case rt.RunEventWindowEvent:
			switch e.Event.(type) {
			case rt.WindowEventSuspended:
				C.gouri_sample(0, 1)
			case rt.WindowEventResumed:
				C.gouri_sample(0, 2)
			}
		}
	}); err != nil {
		panic(err)
	}
}
