// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The steps of probe/src/main.rs with the port. The two files are kept line for line alike where the
// languages allow it.

//go:build windows || (linux && !android) || (darwin && !ios)

package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

var bareGTK = runtime.GOOS == "linux" && scenarioName() == "runtime-window"

var graphicsStep func(*recorder, rt.RuntimeType, rt.RuntimeHandle)

// The first thread of the process has the event loop, and it lives as long as the process.
func init() { runtime.LockOSThread() }

func page(path string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(path, "/"), ".html")
	return "<!doctype html><title>" + name + "</title><body>" + name + "<script>window.ipc.postMessage('loaded " + name + "')</script>"
}

func address(file string) string {
	if runtime.GOOS == "windows" {
		return "http://probe.localhost/" + file
	}
	return "probe://localhost/" + file
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func windowEvent(e rt.WindowEvent) (string, any) {
	switch e := e.(type) {
	case rt.WindowEventResized:
		return "Resized", []uint32{e.Size.Width, e.Size.Height}
	case rt.WindowEventMoved:
		return "Moved", []int32{e.Position.X, e.Position.Y}
	case rt.WindowEventCloseRequested:
		return "CloseRequested", nil
	case rt.WindowEventDestroyed:
		return "Destroyed", nil
	case rt.WindowEventFocused:
		return "Focused", e.Focused
	case rt.WindowEventScaleFactorChanged:
		return "ScaleFactorChanged", e.ScaleFactor
	case rt.WindowEventThemeChanged:
		return "ThemeChanged", e.Theme.String()
	default:
		return "other", nil
	}
}

// closing is the window that a page closes from inside its message handler.
var closing struct {
	sync.Mutex
	f func() bool
}

func closeWindow() bool {
	closing.Lock()
	f := closing.f
	closing.f = nil
	closing.Unlock()
	return f != nil && f()
}

func pendingWebview(rec *recorder, label, file string) *rt.PendingWebview {
	p := must(rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), label))
	p.URL = address(file)
	p.RegisterUriSchemeProtocol("probe", func(label string, request http.Request[[]byte], respond func(http.Response[[]byte])) {
		rec.event("protocol", object{"label": label, "method": request.Method.String(), "uri": request.URI.String()})
		body := []byte(page(request.URI.Path()))
		respond(must(http.BuildResponse(http.NewResponseBuilder().Header("Content-Type", "text/html"), body)))
	})
	p.IpcHandler = func(webview rt.DetachedWebview, request http.Request[string]) {
		rec.event("ipc", object{"label": webview.Label, "body": request.Body, "uri": request.URI.String()})
		if request.Body == "close me" {
			rec.event("close returned", closeWindow())
		}
	}
	p.NavigationHandler = func(u *url.URL) bool {
		rec.event("navigation", object{"label": label, "url": u.String()})
		return !strings.Contains(u.Path(), "forbidden")
	}
	p.OnPageLoadHandler = func(u *url.URL, e rt.PageLoadEvent) {
		name := "finished"
		if e == rt.PageLoadEventStarted {
			name = "started"
		}
		rec.event("page load", object{"label": label, "url": u.String(), "event": name})
	}
	p.DocumentTitleChangedHandler = func(title string) {
		rec.event("title", object{"label": label, "title": title})
	}
	return p
}

func listen(rec *recorder, w rt.DetachedWindow) {
	w.Dispatcher.OnWindowEvent(func(e rt.WindowEvent) {
		if name, _ := windowEvent(e); name == "CloseRequested" || name == "Destroyed" {
			rec.event("listener", object{"label": w.Label, "event": name})
		}
	})
}

func size(s dpi.PhysicalSize, err error) (any, error) { return []uint32{s.Width, s.Height}, err }
func position(p dpi.PhysicalPosition, err error) (any, error) {
	return []int32{p.X, p.Y}, err
}

func windowFacts(rec *recorder, w rt.DetachedWindow) {
	d := w.Dispatcher
	fact := func(name string, value any, err error) { rec.fact(w.Label+"."+name, value, err) }
	flag := func(name string, get func() (bool, error)) { value, err := get(); fact(name, value, err) }
	pair := func(name string, value any, err error) { fact(name, value, err) }
	title, err := d.Title()
	fact("title", title, err)
	scale, err := d.ScaleFactor()
	fact("scale", scale, err)
	value, err := size(d.InnerSize())
	pair("inner size", value, err)
	value, err = size(d.OuterSize())
	pair("outer size", value, err)
	value, err = position(d.InnerPosition())
	pair("inner position", value, err)
	value, err = position(d.OuterPosition())
	pair("outer position", value, err)
	flag("fullscreen", d.IsFullscreen)
	flag("minimized", d.IsMinimized)
	flag("maximized", d.IsMaximized)
	flag("decorated", d.IsDecorated)
	flag("resizable", d.IsResizable)
	flag("maximizable", d.IsMaximizable)
	flag("minimizable", d.IsMinimizable)
	flag("closable", d.IsClosable)
	flag("visible", d.IsVisible)
	flag("enabled", d.IsEnabled)
	flag("always on top", d.IsAlwaysOnTop)
	theme, err := d.Theme()
	fact("theme", theme.String(), err)
	m, err := d.CurrentMonitor()
	if m == nil {
		fact("monitor", nil, err)
		return
	}
	a := m.WorkArea
	fact("monitor", []any{m.Position.X, m.Position.Y, m.Size.Width, m.Size.Height, m.ScaleFactor,
		a.Position.X, a.Position.Y, a.Size.Width, a.Size.Height}, err)
}

func webviewFacts(rec *recorder, name string, w rt.DetachedWebview) {
	u, err := w.Dispatcher.URL()
	rec.fact(name+".url", u, err)
	value, err := position(w.Dispatcher.Position())
	rec.fact(name+".position", value, err)
	value, err = size(w.Dispatcher.Size())
	rec.fact(name+".size", value, err)
}

// script is what the application does, on a goroutine of its own.
func script(rec *recorder, runtimeType rt.RuntimeType, handle rt.RuntimeHandle, main rt.DetachedWindow) {
	var page rt.DetachedWebview
	if !bareGTK {
		page = main.Webview.Webview
	}
	loaded := func(name, label, file string) event {
		return event{"ipc", object{"label": label, "body": "loaded " + name, "uri": address(file)}}
	}
	ok := func(name string, err error) { rec.fact(name, "ok", err) }
	parse := func(file string) *url.URL { return must(url.Parse(address(file))) }

	if bareGTK {
		rec.settle(event{})
	} else {
		rec.settle(loaded("first", "main", "first.html"))
	}
	windowFacts(rec, main)
	if !bareGTK {
		webviewFacts(rec, "main page", page)
	}
	rec.cut("setters")

	d := main.Dispatcher
	ok("set title", d.SetTitle("Second"))
	ok("set size", d.SetSize(dpi.LogicalSize{Width: 500, Height: 400}))
	// Let GTK finish the size change before requesting a second configure event.
	if runtime.GOOS == "linux" {
		rec.settle(event{})
	}
	ok("set position", d.SetPosition(dpi.LogicalPosition{X: 120, Y: 90}))
	ok("set min size", d.SetMinSize(dpi.LogicalSize{Width: 300, Height: 200}))
	ok("set maximizable", d.SetMaximizable(false))
	ok("set minimizable", d.SetMinimizable(false))
	ok("set always on top", d.SetAlwaysOnTop(true))
	rec.settle(event{})
	windowFacts(rec, main)
	if !bareGTK {
		webviewFacts(rec, "main page", page)
	}
	if runtime.GOOS == "linux" {
		ok("disable", d.SetEnabled(false))
		enabled, err := d.IsEnabled()
		rec.fact("enabled after disable", enabled, err)
		ok("enable", d.SetEnabled(true))
		ok("center", d.Center())
		rec.settle(event{})
		centered, err := position(d.OuterPosition())
		rec.fact("centered", centered, err)
	}
	rec.cut("main thread")

	ok("run", handle.RunOnMainThread(func() {
		rec.event("task 1 begins", nil)
		err := handle.RunOnMainThread(func() { rec.event("task 2", nil) })
		rec.event("task 1 ends", err == nil)
	}))
	ok("run again", handle.RunOnMainThread(func() { rec.event("task 3", nil) }))
	ok("user event", handle.CreateProxy().SendEvent("hello"))
	rec.settle(event{"UserEvent", "hello"})
	if !bareGTK {
		rec.cut("scripts")

		ok("eval", page.Dispatcher.EvalScriptWithCallback("[1 + 1, document.title]", func(result string) {
			rec.event("result", result)
		}))
		ok("post", page.Dispatcher.EvalScript("window.ipc.postMessage('evaluated')"))
		rec.settle(event{"result", nil})
		rec.settle(event{"ipc", object{"label": "main", "body": "evaluated", "uri": address("first.html")}})
		rec.cut("navigation")

		ok("forbidden", page.Dispatcher.Navigate(parse("forbidden.html")))
		rec.settle(event{"navigation", object{"label": "main", "url": address("forbidden.html")}})
		ok("navigate", page.Dispatcher.Navigate(parse("second.html")))
		rec.settle(loaded("second", "main", "second.html"))
		webviewFacts(rec, "main page", page)
	}
	rec.cut("window from the main thread")

	// Made inside a task of the main thread, as tauri does in a command.
	made := make(chan rt.DetachedWindow, 1)
	ok("run", handle.RunOnMainThread(func() {
		builder := runtimeType.NewWindowBuilder().Title("Other").InnerSize(420, 300).Position(200, 150)
		window, err := handle.CreateWindow(must(rt.NewPendingWindow(builder, "other")), nil)
		rec.event("create returned", err == nil)
		made <- must(window, err)
	}))
	other := <-made
	listen(rec, other)
	rec.settle(event{})
	windowFacts(rec, other)
	if !bareGTK {
		rec.cut("child web view")

		p := pendingWebview(rec, "child", "child.html")
		p.WebviewAttributes.Bounds = &rt.Rect{
			Position: dpi.LogicalPosition{X: 20, Y: 10}, Size: dpi.LogicalSize{Width: 200, Height: 150},
		}
		p.WebviewAttributes.AutoResize = true
		child := must(other.Dispatcher.CreateWebview(p))
		rec.settle(loaded("child", "child", "child.html"))
		webviewFacts(rec, "child", child)
		ok("resize", other.Dispatcher.SetSize(dpi.LogicalSize{Width: 840, Height: 600}))
		rec.settle(event{})
		value, err := position(child.Dispatcher.Position())
		rec.fact("child.position after", value, err)
		value, err = size(child.Dispatcher.Size())
		rec.fact("child.size after", value, err)
		rec.cut("reparent")

		ok("bounds", child.Dispatcher.SetBounds(rt.Rect{
			Position: dpi.PhysicalPosition{X: 30, Y: 40}, Size: dpi.PhysicalSize{Width: 120, Height: 110},
		}))
		ok("hide", child.Dispatcher.Hide())
		ok("show", child.Dispatcher.Show())
		ok("reparent", child.Dispatcher.Reparent(main.ID))
		rec.settle(event{})
		webviewFacts(rec, "child", child)
		ok("post", child.Dispatcher.EvalScript("window.ipc.postMessage('still here')"))
		rec.settle(event{"ipc", object{"label": "child", "body": "still here", "uri": address("child.html")}})
		ok("close child", child.Dispatcher.Close())
		rec.settle(event{})
		webviewFacts(rec, "child", child)
	}
	rec.cut("close other")

	// The first request is refused by the application, see record.
	ok("close", other.Dispatcher.Close())
	rec.settle(event{"listener", object{"label": "other", "event": "CloseRequested"}})
	title, err := other.Dispatcher.Title()
	rec.fact("other.title", title, err)
	ok("close again", other.Dispatcher.Close())
	rec.settle(event{"listener", object{"label": "other", "event": "Destroyed"}})
	title, err = other.Dispatcher.Title()
	rec.fact("other.title after", title, err)
	rec.cut("close inside a callback")

	closing.Lock()
	closing.f = func() bool {
		closed := main.Dispatcher.Close() == nil
		// The request waits for the loop, so the window is still there.
		title, err := main.Dispatcher.Title()
		if err != nil {
			title = "(error)"
		}
		rec.event("title inside", title)
		return closed
	}
	closing.Unlock()
	if bareGTK {
		ok("post", handle.RunOnMainThread(func() { rec.event("close returned", closeWindow()) }))
	} else {
		ok("post", page.Dispatcher.EvalScript("window.ipc.postMessage('close me')"))
	}
	rec.settle(event{"ExitRequested", nil})
	title, err = main.Dispatcher.Title()
	rec.fact("main.title after", title, err)
	if !bareGTK {
		address, err := page.Dispatcher.URL()
		rec.fact("main page.url after", address, err)
	}
	rec.cut("destroy a late window")

	builder := runtimeType.NewWindowBuilder().Title("Late").InnerSize(300, 200).Visible(false)
	pending := must(rt.NewPendingWindow(builder, "late"))
	if !bareGTK {
		pending.SetWebview(pendingWebview(rec, "late", "late.html"))
	}
	late := must(handle.CreateWindow(pending, nil))
	listen(rec, late)
	if bareGTK {
		rec.settle(event{})
	} else {
		rec.settle(loaded("late", "late", "late.html"))
	}
	visible, err := late.Dispatcher.IsVisible()
	rec.fact("late.visible", visible, err)
	ok("destroy", late.Dispatcher.Destroy())
	rec.settle(event{"ExitRequested", nil})
	if graphicsStep != nil {
		graphicsStep(rec, runtimeType, handle)
	}
	rec.cut("exit")

	ok("exit", handle.RequestExit(7))
}

<<<<<<< HEAD
// The scenario "macos", which run_macos.go has.
var (
	macosFirstWindow func(rt.WindowBuilder) rt.WindowBuilder
	macosScript      func(*recorder, rt.RuntimeType, rt.RuntimeHandle, rt.DetachedWindow)
)

// recordDocument is the scenario "document", which run_document_macos.go has.
var recordDocument func(rec *recorder) int32

// mainHWND is the first window on Windows, set before the loop runs.
var mainHWND uintptr

// scripts are the scenarios by the names of the command line.
var scripts = map[string]func(*recorder, rt.RuntimeType, rt.RuntimeHandle, rt.DetachedWindow){"common": script}

// record opens the first window and runs the event loop.
func record(file string, run int, scenario string) {
	macos := scenario == "macos" && macosScript != nil
	steps := scripts[scenario]
	if macos {
		steps = macosScript
	}
	if scenario != "document" && steps == nil {
		fmt.Fprintf(os.Stderr, "there is no scenario %q\n", scenario)
		os.Exit(2)
	}
	rec := newRecorder()
	rec.scenario = resolvedScenarioName(scenario)
	time.AfterFunc(wholeRun, func() {
		rec.cut(tooLong)
		rec.save(file, run, false)
		os.Exit(3)
	})
	if scenario == "document" {
		if recordDocument == nil {
			panic("the scenario document is for macOS")
		}
		rec.fact("exit code", recordDocument(rec), nil)
		rec.cut("")
		rec.save(file, run, true)
		return
	}

	runtimeType := tauriruntimewry.Type{System: tauriruntimewry.NativeSystem()}
	args := rt.RuntimeInitArgs{}
	if runtime.GOOS == "linux" {
		id := "org.example.RuntimeProbe"
		args.AppID = &id
	}
	r := must(runtimeType.New(args))
	builder := runtimeType.NewWindowBuilder().Title("First").InnerSize(640, 480).Position(60, 80)
	if macos {
		builder = macosFirstWindow(builder)
	}
	pending := must(rt.NewPendingWindow(builder, "main"))
	if !bareGTK {
		pending.SetWebview(pendingWebview(rec, "main", "first.html"))
	}
	window := must(r.CreateWindow(pending, func(raw rt.RawWindow) {
		mainHWND = raw.HWND
		if runtime.GOOS == "linux" {
			rec.fact("GTK window", raw.GTKWindow != nil && raw.GTKWindow != uintptr(0), nil)
			rec.fact("default box", raw.DefaultVBox != nil, nil)
		}
		rec.event("after window creation", nil)
	}))
	listen(rec, window)

	var start sync.Once
	handle, refused := r.Handle(), false
	code := must(r.RunReturn(func(e rt.RunEvent) {
		switch e := e.(type) {
		case rt.RunEventReady:
			rec.event("Ready", nil)
			start.Do(func() { go steps(rec, runtimeType, handle, window) })
		case rt.RunEventWindowEvent:
			name, value := windowEvent(e.Event)
			rec.event("WindowEvent", object{"label": e.Label, "event": name, "value": value})
			if request, ok := e.Event.(rt.WindowEventCloseRequested); ok && e.Label == "other" && !refused {
				refused = true
				_ = request.SignalTx.Send(true)
			}
		case rt.RunEventExitRequested:
			rec.event("ExitRequested", e.Code)
			if e.Code == nil {
				_ = e.Tx.Send(rt.ExitRequestedEventActionPrevent)
			}
		case rt.RunEventUserEvent:
			rec.event("UserEvent", e.Event)
		case rt.RunEventExit:
			rec.event("Exit", nil)
		case rt.RunEventResumed:
			rec.event("Resumed", nil)
		}
	}))
	rec.fact("exit code", code, nil)
	rec.cut("")
	rec.save(file, run, true)
}
