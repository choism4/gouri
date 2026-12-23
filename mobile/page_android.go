// Neutral K1 fixture. Both the Go host and real Tauri must evaluate the
// same expression and deliver the page's echo, event and rotation reports.
package main

import (
	"strings"

	h "github.com/choism4/gouri/internal/port/http"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"github.com/choism4/gouri/internal/port/wry"
	w "github.com/choism4/gouri/internal/port/wry/android"
)

func buildPage(id a.ActivityID) {
	protectFor("wry", func() error {
		uri := "http://tauri.localhost/"
		attrs := wry.NewWebViewAttributes(false)
		attrs.URL = &uri
		attrs.CustomProtocols["tauri"] = func(_ wry.WebViewID, req wry.Request[[]byte], respond *wry.RequestAsyncResponder) {
			resp := h.NewResponse([]byte{})
			if req.URI.String() == "tauri://localhost/" {
				resp.Body = []byte(page + frameProbe)
				resp.Headers.Insert(h.MustParseHeaderName("content-type"), h.MustHeaderValue("text/html; charset=utf-8"))
			} else {
				resp.Status = h.StatusNotFound
			}
			respond.Respond(resp)
		}
		ready := make(chan struct{})
		var view wry.InnerWebView
		attrs.IPCHandler = func(req wry.Request[string]) {
			<-ready
			if view == nil {
				return
			}
			if req.Body == "frames-exercised" {
				logLine("A4", "frames-exercised")
				return
			}
			reply := invoke(req.Body)
			if !strings.HasPrefix(reply, "{") {
				logLine("Probe", reply)
				return
			}
			if err := view.Eval("6 * 7", func(result string) {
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
				if err := view.Eval("receive("+part+")", nil); err != nil {
					logLine("Probe", "FAIL")
				}
			}
		}
		manager := w.WindowHandle(func(e w.Env) (w.Ref, error) { return webRef(glue.ActivityWindowManager(e.(webEnv).env, id)) })
		defer close(ready)
		var err error
		view, err = views.New(manager, &attrs, &wry.PlatformSpecificWebViewAttributes{})
		return err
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
