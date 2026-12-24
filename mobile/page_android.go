// The neutral K1 fixture goes through the runtime on the tao worker.
// The other activities still exercise the individual A1–A3 adapters.
package main

import (
	"errors"
	"strings"
	"sync"

	h "github.com/choism4/gouri/internal/port/http"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	runtimewry "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	w "github.com/choism4/gouri/internal/port/wry/android"
)

var firstFixture sync.Once
var runtimeFixture = make(chan string, 1) // the program for the first activity
var webRegistered = make(chan struct{})

func (e webEnv) TaoEnv() a.Env { return e.env }

func runPage(b *a.Backend, loop *a.EventLoop) error {
	<-webRegistered
	factory := runtimewry.Type{System: runtimewry.NativeSystem(b, loop, views)}
	app, err := factory.New(rt.RuntimeInitArgs{})
	if err != nil {
		return err
	}
	defer app.Close()
	handle := app.Handle()
	pending, err := rt.NewPendingWindow(factory.NewWindowBuilder(), "main")
	if err != nil {
		return err
	}
	attrs, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), "main")
	if err != nil {
		pending.Close()
		return err
	}
	pending.Webview = attrs
	attrs.URL = "http://tauri.localhost/"
	attrs.OnWebviewCreated = func(c rt.CreationContext) error {
		if !ui.OnUI() || c.Webview == w.Ref(0) {
			return errors.New("invalid creation context")
		}
		if _, err := handle.FindClass(c.Env, c.Activity, "org/example/probe/MainActivity"); err != nil {
			return err
		}
		logLine("A4", "created")
		return nil
	}
	attrs.UriSchemeProtocols["tauri"] = func(_ string, req h.Request[[]byte], respond func(h.Response[[]byte])) {
		resp := h.NewResponse([]byte{})
		if req.URI.String() == "tauri://localhost/" {
			resp.Body = []byte(page + frameProbe)
			resp.Headers.Insert(h.MustParseHeaderName("content-type"), h.MustHeaderValue("text/html; charset=utf-8"))
		} else {
			resp.Status = h.StatusNotFound
		}
		respond(resp)
	}
	attrs.IpcHandler = func(v rt.DetachedWebview, req h.Request[string]) {
		sender, ok := h.GetExtension[rt.CommittedSender](req.Extensions)
		if !ok || !sender.MainFrame || sender.FrameUnknown || sender.Label != "main" || sender.URL != "http://tauri.localhost/" {
			logLine("Probe", "FAIL")
			return
		}
		view := v.Dispatcher
		if req.Body == "frames-exercised" {
			logLine("A4", "frames-exercised")
			return
		}
		reply := invoke(req.Body)
		if !strings.HasPrefix(reply, "{") {
			logLine("Probe", reply)
			return
		}
		if err := view.EvalScriptWithCallback("6 * 7", func(result string) {
			if result == "42" {
				logLine("Probe", "eval-42")
			} else {
				logLine("Probe", "FAIL")
			}
		}); err != nil {
			logLine("Probe", "FAIL")
			return
		}
		for _, part := range strings.Split(reply, "\n") {
			if err := view.EvalScript("receive(" + part + ")"); err != nil {
				logLine("Probe", "FAIL")
			}
		}
	}

	win, err := app.CreateWindow(pending, nil)
	if err != nil {
		return err
	}
	err = win.Webview.Webview.Dispatcher.WithWebview(func(value any) {
		if err := value.(w.JniHandle).Exec(func(c w.Context) {
			if c.WebView != 0 && ui.OnUI() {
				logLine("A4", "handle")
			}
		}); err != nil {
			logLine("A4", err.Error())
		}
	})
	if err != nil {
		return err
	}
	return app.Run(func(event rt.RunEvent) {
		switch e := event.(type) {
		case rt.RunEventWindowEvent:
			switch e.Event.(type) {
			case rt.WindowEventSuspended:
				logLine("Probe", "pause")
			case rt.WindowEventResumed:
				logLine("Probe", "resume")
			}
		case rt.RunEventOpened:
			for _, url := range e.URLs {
				if url.String() == "https://example.org/close" {
					if err := handle.RequestExit(0); err != nil {
						logLine("Probe", "FAIL")
					}
				}
			}
		case rt.RunEventExitRequested:
			if e.Code != nil {
				_ = e.Tx.Send(rt.ExitRequestedEventActionPrevent)
				// Stand in for Tauri's app plugin. The terminal onDestroy
				// must reach the runtime before the loop can exit.
				handle.RunOnAndroidContext(func(env, activity, view any) {
					if view == nil {
						logLine("Probe", "FAIL")
						return
					}
					if _, err := env.(w.Env).Call(activity.(w.Ref), "finishAffinity", "()V"); err != nil {
						logLine("Probe", "FAIL")
					}
				}, func() { logLine("Probe", "FAIL") })
			}
		case rt.RunEventExit:
			logLine("Probe", "closed")
		}
	})
}

// Both frames report execution to the parent, even if no IPC object was
// exposed. Any direct message from either child must fail the exercise.
const frameProbe = `<script>
(() => {
 const frames = new Set()
 window.addEventListener("message", e => {
   if (e.data === "tried" && frames.delete(e.source) && frames.size === 0)
     window.ipc.postMessage("frames-exercised")
 })
 for (const opaque of [false, true]) {
   const frame = document.createElement("iframe")
   frame.hidden = true
   if (opaque) frame.sandbox = "allow-scripts"
   frame.srcdoc = '<script>try { if (window.ipc) window.ipc.postMessage("forbidden-frame") } finally { parent.postMessage("tried","*") }<\/script>'
   document.body.appendChild(frame)
   frames.add(frame.contentWindow)
 }
})()
</script>`
