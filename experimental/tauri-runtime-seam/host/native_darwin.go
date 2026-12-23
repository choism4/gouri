package main

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

type library uintptr

func openLibrary(path string) (library, error) {
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	return library(lib), err
}

func (l library) symbol(name string) (uintptr, error) { return purego.Dlsym(uintptr(l), name) }

var threadIDNP func(thread uintptr, id *uint64) int32

func init() {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	purego.RegisterLibFunc(&threadIDNP, lib, "pthread_threadid_np")
}

func currentThreadID() uint64 {
	var id uint64
	threadIDNP(0, &id)
	return id
}

type appAdapter struct{ *darwin.App }

func newApp(h *host) (nativeApp, error) {
	app, err := darwin.NewApp(
		darwin.WithOnNavigation(func(req core.NavigationRequest) bool {
			if !req.IsMainFrame || req.IsNewWindow {
				return true
			}
			return h.navigationAllowed(req.WindowLabel, req.URL)
		}),
		darwin.WithOnPageLoad(h.onPageLoad),
	)
	if err != nil {
		return nil, err
	}
	app.SetQuitOnLastWindowClosed(false)
	app.SetDefaultMenu(false) // tauri installs its own before the loop starts
	app.SetWindowLifecycleHooks(h.hooks(app.WindowInnerSize))
	app.SetOnOpenURLs(func(urls []string) { h.emit(map[string]any{"type": "opened", "urls": urls}) })
	return appAdapter{app}, nil
}

func (a appAdapter) window(label string) (core.Window, bool) { return a.WindowByLabel(label) }

func (a appAdapter) registerScheme(scheme string, start func(schemeTask)) {
	a.RegisterSchemeHandler(scheme, darwin.SchemeHandlerFunc(func(t darwin.SchemeTask) { start(t) }))
}

func (a appAdapter) setZoom(label string, factor float64) error {
	return a.SetWebviewZoom(label, factor)
}

func (a appAdapter) setIcon(string, []byte, int, int) error { return nil }

func (a appAdapter) setActivationPolicy(policy int) error {
	if !a.SetActivationPolicy(darwin.ActivationPolicy(policy)) {
		return errors.New("NSApp refused the activation policy")
	}
	return nil
}

func nsApp() pureobjc.ID {
	return pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
}

func (a appAdapter) setAppHidden(hidden bool) error {
	sel := "unhide:"
	if hidden {
		sel = "hide:"
	}
	nsApp().Send(objc.Sel(sel), pureobjc.ID(0))
	return nil
}

func (a appAdapter) nativeWebview(label string) (uintptr, uintptr) {
	return a.WindowWKWebView(label), a.WindowNSWindow(label)
}

// toplevel is what Rust's ns_window() returns for the window.
func toplevel(app nativeApp, label string) uintptr {
	return app.(appAdapter).WindowNSWindow(label)
}

// clickClose presses the window's close button.
func clickClose(app nativeApp, label string) {
	win := pureobjc.ID(toplevel(app, label))
	objc.DispatchMainAsync(func() { win.Send(objc.Sel("performClose:"), pureobjc.ID(0)) })
}

// secondRuntime names what a tao or wry copy would have registered.
func secondRuntime() []string {
	var found []string
	for _, name := range []string{"TaoApp", "TaoAppDelegateParent", "TaoWindow", "TaoView", "TaoWindowDelegate", "WryWebView"} {
		if objc.Class(name) != 0 {
			found = append(found, "Objective-C class "+name)
		}
	}
	return found
}

func className(id pureobjc.ID) string {
	return objc.GoString(id.Send(objc.Sel("className")))
}

// nativeWindows lists every NSWindow of this process, whoever created it.
func nativeWindows() []nativeWindow {
	var out []nativeWindow
	objc.DispatchMainSync(func() {
		wk := objc.Class("WKWebView")
		var webviews func(view pureobjc.ID) []string
		webviews = func(view pureobjc.ID) (found []string) {
			if view == 0 {
				return nil
			}
			if objc.IsKindOfClass(view, wk) {
				return []string{className(view)}
			}
			subviews := view.Send(objc.Sel("subviews"))
			for i := range objc.SendUintptr(subviews, objc.Sel("count")) {
				found = append(found, webviews(subviews.Send(objc.Sel("objectAtIndex:"), i))...)
			}
			return found
		}
		list := nsApp().Send(objc.Sel("windows"))
		for i := range objc.SendUintptr(list, objc.Sel("count")) {
			win := list.Send(objc.Sel("objectAtIndex:"), i)
			out = append(out, nativeWindow{
				handle:   uintptr(win),
				kind:     "NSWindow",
				class:    className(win),
				title:    objc.GoString(win.Send(objc.Sel("title"))),
				visible:  objc.SendBool(win, objc.Sel("isVisible")),
				webviews: webviews(win.Send(objc.Sel("contentView"))),
			})
		}
	})
	return out
}

func osSummary() string {
	return fmt.Sprintf("NSApp class %s, delegate %s", className(nsApp()), className(nsApp().Send(objc.Sel("delegate"))))
}
