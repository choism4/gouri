//go:build ios

// Command gocore is the c-archive shim that embeds the Go core in the iOS
// app. It is the ONLY file in the iOS path that uses cgo, and it contains no
// C code of its own: just //export declarations so Swift can call in.
//
// Build (macOS + Xcode only; see ../scripts/build-go-core.sh):
//
//	CGO_ENABLED=1 GOOS=ios GOARCH=arm64 CC=<clangwrap> \
//	  go build -buildmode=c-archive -o libgouri.a ./mobile/ios/gocore
//
// Why cgo at all: ios/arm64 requires external (cgo) linking —
// `GOOS=ios GOARCH=arm64 CGO_ENABLED=0 go build` fails with
// "ios/arm64 requires external (cgo) linking, but cgo is not enabled", and
// -buildmode=c-shared is not supported on ios/arm64. So the desktop
// "zero Cgo" property cannot extend to the iOS link boundary; what survives
// is that all Go source (app code, pkg/core, pkg/ipc, pkg/runtime/ios) stays
// CGO-free and this shim is the single, auditable exception. See
// ../DESIGN.md for the full comparison (gomobile bind / c-archive /
// c-shared / pure executable).
//
// A real app replaces registerCommands with its own command registration —
// ideally the same Register function its desktop main uses. That shared
// entry-point convention does not exist yet; the demo "ping" command below
// proves the JS <-> Go round trip end to end.
package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/pkg/runtime/ios"
)

var (
	once sync.Once
	app  *ios.App
)

func ensureApp() *ios.App {
	once.Do(func() {
		a, err := ios.NewApp()
		if err != nil {
			panic(err)
		}
		registerCommands(a)
		app = a
	})
	return app
}

type demoBackend struct{}

func (demoBackend) Ping(_ context.Context, args struct {
	Msg string `json:"msg"`
}) string {
	return "pong: " + args.Msg
}

func registerCommands(a *ios.App) {
	// TODO(app): register the app's real commands here, e.g.
	//   _ = a.BindStruct(&Backend{})
	// The demo command matches examples/smoke-app's Ping.
	_ = a.BindStruct(demoBackend{})
}

// GouriStart initializes the Go core. Call once from the Swift host before
// creating the webview. Safe to call more than once.
//
//export GouriStart
func GouriStart() {
	ensureApp()
}

// GouriInitScript returns the document-start JS bridge (window.__GOURI__
// invoke/listen/emit) for the host to inject as a WKUserScript.
// The returned string is malloc'd; release it with GouriFree.
//
//export GouriInitScript
func GouriInitScript() *C.char {
	return C.CString(ensureApp().InitScript())
}

// GouriHandleInvoke runs one invoke request JSON (as posted by the JS bridge
// to window.webkit.messageHandlers.gouri) and returns the resolve JS the
// host must evaluate in the webview. It may block while the command handler
// runs, so the host must call it off the main thread.
// The returned string is malloc'd; release it with GouriFree.
//
//export GouriHandleInvoke
func GouriHandleInvoke(requestJSON *C.char) *C.char {
	raw := C.GoString(requestJSON)
	js, err := ensureApp().HandleInvoke(context.Background(), []byte(raw))
	if err != nil {
		// HandleInvoke only fails if the response cannot be encoded; still
		// settle the JS promise instead of leaving it pending forever.
		js = `window.__GOURI_INTERNALS__.resolve({"id":"","ok":false,"data":null,"error":"ERR_INTERNAL: encode response"});`
	}
	return C.CString(js)
}

// GouriFree releases a string returned by GouriInitScript/GouriHandleInvoke.
//
//export GouriFree
func GouriFree(p *C.char) {
	C.free(unsafe.Pointer(p))
}

// main is required by -buildmode=c-archive and is never called on iOS;
// UIKit owns the process entry point.
func main() {}
