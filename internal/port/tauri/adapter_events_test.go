// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The callbacks of an application on the real runtime of the port. The events come from the event
// loop and the webviews in memory, in the way in which wry and tao give them.

package tauri_test

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
)

// inLoop runs f on another goroutine once the loop turns, then quits.
func (d *desk) inLoop(f func()) {
	d.t.Helper()
	go func() {
		d.running()
		defer d.Quit() // also after a Fatal, or the loop would go on and hide its message
		f()
		d.running()
	}()
	d.run(nil)
}

// on is a call of an engine.
func (d *desk) on(f func()) {
	d.t.Helper()
	if err := d.Call(func() {
		defer func() {
			if r := recover(); r != nil {
				d.t.Errorf("%v\n%s", r, debug.Stack())
			}
		}()
		f()
	}); err != nil {
		d.t.Error(err)
	}
}

func (p *page) asks(url string) bool { return p.attrs.NavigationHandler(url) }

func (p *page) opens(address string) bool {
	_, denied := p.attrs.NewWindowReqHandler(address, wry.NewWindowFeatures{}).(wry.NewWindowResponseDeny)
	return !denied
}

func addresses(t *testing.T, list ...string) (e tao.EventOpened) {
	for _, s := range list {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		e.URLs = append(e.URLs, u)
	}
	return e
}

func TestAdapterWindowEvents(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var hooks *desktopadapter.Hooks
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		d.hooks.OnResized = func(l string, w, h int) { d.note("%s resized %dx%d", l, w, h) }
		d.hooks.OnMoved = func(l string, x, y int) { d.note("%s moved %d,%d", l, x, y) }
		d.hooks.OnDPIChanged = func(l string, s float64) { d.note("%s scale %g", l, s) }
		d.hooks.OnFocused = func(l string, f bool) { d.note("%s focused %t", l, f) }
		hooks = desktopadapter.NewHooks(d.hooks)
		o.Hooks = hooks
	}, func(d *desk, g *glass) {
		a := d.create("a")
		d.create("b")
		d.inLoop(func() {
			// The runtime takes the size from the window or from the event, depending on the system.
			g.panes[0].size = dpi.PhysicalSize{Width: 30, Height: 20}
			g.panes[0].event(tao.WindowEventResized{Size: g.panes[0].size})
			move := tao.WindowEventMoved{Position: dpi.PhysicalPosition{X: -27, Y: 350}}
			g.panes[0].event(move)
			g.panes[1].event(tao.WindowEventScaleFactorChanged{ScaleFactor: 2, NewInnerSize: &dpi.PhysicalSize{Width: 9, Height: 9}})
			d.running()
			d.want("a resized 30x20", "a moved -27,350", "b scale 2")
			if d.system.os != wryrt.OSWindows { // where the webview reports it
				g.panes[1].event(tao.WindowEventFocused{Focused: true})
				g.panes[1].event(tao.WindowEventFocused{})
				d.running()
				d.want("b focused true", "b focused false")
			}
			hooks.SetWindowLifecycleHooks(core.WindowLifecycleHooks{OnResized: func(string, int, int) { d.note("new hook") }})
			g.panes[0].event(tao.WindowEventResized{Size: g.panes[0].size})
			g.panes[1].event(tao.WindowEventScaleFactorChanged{ScaleFactor: 3, NewInnerSize: &dpi.PhysicalSize{Width: 9, Height: 9}})
			d.running()
			d.want("new hook", "b scale 3") // the others stay
			hooks.SetWindowLifecycleHooks(core.WindowLifecycleHooks{OnMoved: func(l string, x, y int) { d.note("%s now at %d,%d", l, x, y) }})
			g.panes[1].event(tao.WindowEventMoved{})
			d.running()
			d.want("b now at 0,0")
			hooks.Change(func(c *desktopadapter.Callbacks) { c.OnResized = nil })
			g.panes[0].event(tao.WindowEventResized{Size: g.panes[0].size})
			d.running()
			d.want()
			// What was on the way when the window went is not told after its end.
			d.on(func() {
				g.panes[0].event(move)
				g.panes[0].event(tao.WindowEventScaleFactorChanged{ScaleFactor: 4, NewInnerSize: &dpi.PhysicalSize{Width: 9, Height: 9}})
				a.Close()
			})
			d.running()
			d.want("destroyed a")
		})
		d.want("destroyed b", "returned")
	})
}

func TestAdapterCloseVeto(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	allow := false
	onGlass(t, func(d *desk, _ *desktopadapter.Options) {
		allow = false
		d.hooks.OnCloseRequested = func(l string) bool { d.note("%s asked", l); return allow }
	}, func(d *desk, g *glass) {
		a := d.create("a")
		b := d.create("b")
		d.create("last")
		if _, err := d.handle.ListenAny("tauri://close-requested", func(e event.Event) { d.note("page %s", e.Payload()) }); err != nil {
			t.Fatal(err)
		}
		d.inLoop(func() {
			ask := func() { g.panes[0].event(tao.WindowEventCloseRequested{}); d.running(); d.running() }
			ask()
			d.want("a asked", `page {"blocked":true}`)
			_ = d.handle.GetWindow("a").Close() // window.close() of a page
			d.running()
			d.running()
			d.want("a asked", `page {"blocked":true}`)
			b.Close() // the application does not ask itself
			d.want("destroyed b")
			d.on(func() { allow = true })
			a.SetCloseListener(true) // the page has said that it decides
			ask()
			d.want("a asked", "page null")
			if g.panes[0].closed || !a.HasCloseListener() {
				t.Error("closed although the page decides")
			}
			d.on(func() { allow = false })
			ask()
			d.want("a asked", `page {"blocked":true}`)
			d.on(func() { allow = true })
			a.SetCloseListener(false)
			// A page that listens decides after the application.
			w := d.handle.GetWebviewWindow("a")
			_, err := w.Webview.ListenJS(event.EventNameFromStatic("tauri://close-requested"), event.TargetOfWindow("a"), 5)
			if err != nil {
				t.Error(err)
			}
			ask()
			d.want("a asked", "page null")
			if g.panes[0].closed {
				t.Error("closed although the page listens")
			}
			g.panes[2].event(tao.WindowEventCloseRequested{})
			d.running()
			d.running()
			d.want("last asked", "page null", "destroyed last")
		})
		d.want("destroyed a", "returned")
	})
}

func TestAdapterLiveResize(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var tell func(uintptr, bool)
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		o.Native.LiveResize = func(f func(uintptr, bool)) error { tell = f; return nil }
		d.hooks.OnLiveResize = func(label string, resizing bool) { d.note("live %s %t", label, resizing) }
	}, func(d *desk, _ *glass) {
		// The windows in memory have a handle only in a build for macOS.
		if d.system.os != wryrt.OSMacOS || goruntime.GOOS != "darwin" {
			return
		}
		d.create("a")
		b := d.create("b")
		d.inLoop(func() {
			d.on(func() {
				handle := b.ToplevelHandle()
				tell(handle, true)
				tell(handle, false)
				tell(handle+1000, true) // of another part of the process
			})
		})
		d.want("live b true", "live b false", "destroyed a", "destroyed b", "returned")
	})
}

// The public IsFocused asks the system where it can, as v0.5.0 did on Windows. The page of @tauri-apps/api gets the
// answer of Tauri, which is no there while WebView2 has the keyboard.
func TestAdapterForeground(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var active uintptr
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		o.Native.Foreground = func(window uintptr) bool { return window == active }
	}, func(d *desk, _ *glass) {
		if d.system.os != wryrt.OSMacOS || goruntime.GOOS != "darwin" { // as above
			return
		}
		a, b := d.create("a"), d.create("b")
		active = b.ToplevelHandle()
		for i, w := range []*desktopadapter.NativeWindow{a, b} {
			if on, err := w.IsFocused(); on != (i == 1) || err != nil {
				t.Errorf("window %d is focused: %t %v", i, on, err)
			}
		}
	})
}

// Tauri has these events only on macOS.
func TestAdapterOpenAndReopen(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	macOS := func(d *desk) bool { return d.system.os == wryrt.OSMacOS }
	onGlass(t, func(d *desk, _ *desktopadapter.Options) {
		d.hooks.OnOpenURLs = func(urls []string) { d.note("open %q", urls) }
		d.hooks.OnReopen = func(visible bool) bool { d.note("reopen %t", visible); return false }
	}, func(d *desk, g *glass) {
		if !macOS(d) {
			return
		}
		d.create("a")
		if _, err := d.handle.ListenAny("gouri://open-urls", func(e event.Event) { d.note("page %s", e.Payload()) }); err != nil {
			t.Fatal(err)
		}
		d.inLoop(func() {
			_ = d.system.push(addresses(t, "demo://b/2", "file:///x%20y", "demo://a/1"))
			_ = d.system.push(addresses(t))
			_ = d.system.push(tao.EventReopen{HasVisibleWindows: true})
			_ = d.system.push(tao.EventReopen{})
			d.running()
			if g.panes[0].visible != true {
				t.Error("the window is hidden")
			}
		})
		d.want(`open ["demo://b/2" "file:///x%20y" "demo://a/1"]`, `page ["demo://b/2","file:///x%20y","demo://a/1"]`, "reopen true", "reopen false", "destroyed a", "returned")
	})
	// What the system gives before the loop turns comes after the windows of the configuration.
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		build := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			d.note("new %s", w.Config.Label)
			return build(h, w)
		}
		d.hooks.OnOpenURLs = func(urls []string) { d.note("open %q", urls); d.Quit() }
	}, func(d *desk, _ *glass) {
		if !macOS(d) {
			return
		}
		d.configure("one", "two")
		_ = d.system.push(addresses(t, "demo://a"))
		d.run(nil)
		d.want("new one", "new two", `open ["demo://a"]`, "destroyed one", "destroyed two", "returned")
	})
	// Without a callback the first window comes back, if none can be seen.
	onGlass(t, nil, func(d *desk, g *glass) {
		if !macOS(d) {
			return
		}
		gone := d.create("gone")
		d.create("a")
		d.create("b")
		d.inLoop(func() {
			gone.Close()
			d.on(func() { g.panes[1].visible, g.panes[2].visible = false, false })
			_ = d.system.push(tao.EventReopen{HasVisibleWindows: true})
			d.running()
			d.on(func() {
				if g.panes[1].visible {
					t.Error("shown although a window is visible")
				}
			})
			_ = d.system.push(tao.EventReopen{})
			d.running()
			d.running()
			d.on(func() {
				if !g.panes[1].visible || g.panes[2].visible || !slices.Equal(g.panes[1].log, []string{"minimized false", "focus"}) {
					t.Error(g.panes[1].visible, g.panes[2].visible, g.panes[1].log)
				}
			})
		})
	})
}

func TestAdapterNavigation(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var refuse string
	var windows bool
	change := func(d *desk, o *desktopadapter.Options) {
		refuse, windows = "", strings.HasSuffix(d.t.Name(), "/Windows")
		o.Settings.GOOS = "linux"
		if windows {
			o.Settings.GOOS = "windows"
		}
		d.hooks.OnNavigation = func(r core.NavigationRequest) bool {
			d.note("%s %s main=%t new=%t %s", r.WindowLabel, r.URL, r.IsMainFrame, r.IsNewWindow, r.NavigationType)
			return refuse == "" || !strings.Contains(r.URL, refuse)
		}
	}
	other := core.NavigationOther
	onGlass(t, change, func(d *desk, g *glass) {
		// The engine asks about the first page before the window has its webview.
		g.onPage = func(p *page) {
			if !p.asks("https://example.org/first") {
				t.Error("the first page is refused")
			}
		}
		a := d.create("a")
		d.want(fmt.Sprintf("a https://example.org/first main=true new=false %s", other))
		g.onPage = nil
		d.create("other") // keeps the application
		d.inLoop(func() {
			p := g.pages[0]
			d.on(func() {
				refuse = "bad"
				if !p.asks("https://example.org/ok") || p.asks("https://bad.example/") {
					t.Error("the answer is lost")
				}
				d.want("a https://example.org/ok main=true new=false "+string(other), "a https://bad.example/ main=true new=false "+string(other))
				// What wry does not tell is for one question.
				p.attrs.Extension.Navigating(wry.Navigation{SubFrame: true, Type: wry.NavigationLinkClicked})
				p.asks("https://example.org/frame")
				p.asks("https://example.org/next")
				d.want("a https://example.org/frame main=false new=false "+string(core.NavigationLinkClicked), "a https://example.org/next main=true new=false "+string(other))
				for from, to := range map[wry.NavigationType]core.NavigationType{
					wry.NavigationFormSubmitted: core.NavigationFormSubmitted, wry.NavigationBackForward: core.NavigationBackForward,
					wry.NavigationReload: core.NavigationReload, wry.NavigationFormResubmitted: core.NavigationFormResubmit, 99: other,
				} {
					p.attrs.Extension.Navigating(wry.Navigation{Type: from})
					p.asks("https://example.org/")
					d.want("a https://example.org/ main=true new=false " + string(to))
				}
				// Not a URL for Tauri, which would load it without a question.
				if p.asks("https://bad example/") || !p.asks("no url") {
					t.Error("an address that Tauri cannot read")
				}
				d.want("a https://bad example/ main=true new=false "+string(other), "a no url main=true new=false "+string(other))
				// macOS asks twice about a new window, and says so the first time.
				if p.opens("https://bad.example/") || p.opens("https://example.org/w") != windows {
					t.Error("new windows")
				}
				d.want("a https://bad.example/ main=true new=true "+string(other), "a https://example.org/w main=true new=true "+string(other))
				p.attrs.Extension.Navigating(wry.Navigation{NewWindow: true})
				if !p.asks("https://bad.example/") {
					t.Error("the question about the window is answered before it is asked")
				}
				d.want()
			})
			_ = a.LoadURL("https://bad.example/")
			d.running()
			if want := []string{"refused https://bad.example/"}; !slices.Equal(p.log, want) {
				t.Errorf("%q", p.log)
			}
			d.want("a https://bad.example/ main=true new=false " + string(other))
			a.Close()
			d.create("a") // the next one with this label does not answer for the old webview
			d.want("destroyed a")
			d.on(func() {
				if p.asks("https://example.org/late") || p.opens("https://example.org/late") {
					t.Error("a webview that is gone goes on")
				}
			})
			d.want()
		})
	})
	// A window that a page makes: it is asked about too, and window.open cannot go around that.
	onGlass(t, change, func(d *desk, g *glass) {
		d.create("a")
		d.inLoop(func() {
			tool := pageWindow(d, "tool")
			d.on(func() {
				refuse = "bad"
				p := g.pages[1]
				if p.asks("https://bad.example/") || p.opens("https://bad.example/") || p.opens("https://example.org/") != windows {
					t.Error("a page-made window goes around the callback")
				}
			})
			d.want("tool https://bad.example/ main=true new=false "+string(other), "tool https://bad.example/ main=true new=true "+string(other),
				"tool https://example.org/ main=true new=true "+string(other))
			_ = tool.Window.Destroy()
			d.running()
			d.running()
			d.want("destroyed tool")
			// Nor does a webview go on whose window could not be made.
			fault := errors.New("fault")
			g.onPage = func(p *page) {
				if !p.asks("https://example.org/") {
					t.Error("refused while the window is made")
				}
				g.pageErr = fault
			}
			if _, err := d.CreateWindow(core.WindowOptions{Label: "half"}); err == nil {
				t.Error("no error")
			}
			g.onPage, g.pageErr = nil, nil
			d.running()
			d.want("half https://example.org/ main=true new=false " + string(other))
			d.on(func() {
				for _, p := range g.pages[1:] {
					if p.asks("https://example.org/late") {
						t.Error("a webview without its window goes on")
					}
				}
			})
			d.want()
		})
	})
	// Without a callback pages may go where they want, and new windows are as today.
	onGlass(t, func(d *desk, o *desktopadapter.Options) { change(d, o); d.hooks.OnNavigation = nil }, func(d *desk, g *glass) {
		d.create("a")
		d.inLoop(func() {
			d.on(func() {
				if p := g.pages[0]; !p.asks("https://example.org/") || !p.asks("no url") || p.opens("https://example.org/") != windows {
					t.Error("without a callback")
				}
			})
		})
	})
}

func TestAdapterPageLoad(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var port []string // the port hears of a page first: it ends the last document
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		port = nil
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.OnPageLoad(func(w *tauri.Webview, p tauri.PageLoadPayload) { port = append(port, w.Label()) })
		})
		d.hooks.OnPageLoad = func(e core.PageLoadEvent) {
			if e.Event == core.PageLoadFinished && len(port) == 0 {
				t.Error("the port does not know the page yet")
			}
			d.note("%s %s %s %q %d", e.WindowLabel, e.Event, e.URL, e.Error, e.ErrorCode)
		}
		d.hooks.OnWebContentProcessTerminate = func(l string) { d.note("%s process", l) }
	}, func(d *desk, g *glass) {
		g.onPage = func(p *page) { p.attrs.OnPageLoadHandler(wry.PageLoadStarted, "https://example.org/") }
		a := d.create("a")
		g.onPage = nil
		d.create("other")
		d.inLoop(func() {
			p := g.pages[0]
			d.on(func() {
				p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "https://example.org/")
				p.attrs.OnPageLoadHandler(wry.PageLoadStarted, "https://example.net/")
				p.attrs.Extension.PageLoadFailed(wry.PageLoadFailure{URL: "https://example.net/", Message: "no host", Code: -1003})
				p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "https://example.net/")
				p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "https://example.org/") // a download, or a refused address
				p.attrs.Extension.ProcessTerminated()
			})
			d.want(`a started https://example.org/ "" 0`, `a finished https://example.org/ "" 0`, `a started https://example.net/ "" 0`,
				`a failed https://example.net/ "no host" -1003`, "a process")
			if !slices.Equal(port, []string{"a", "a", "a", "a"}) {
				t.Errorf("the port heard of %q", port)
			}
			a.Close()
			d.on(func() {
				p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "https://example.net/")
				p.attrs.Extension.PageLoadFailed(wry.PageLoadFailure{})
				p.attrs.Extension.ProcessTerminated()
			})
			d.want("destroyed a")
		})
	})
}

func TestAdapterPageLoadErrorPageStatus14(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var port []string
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		port = nil
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.OnPageLoad(func(w *tauri.Webview, p tauri.PageLoadPayload) {
				kind := "started"
				if p.Event == rt.PageLoadEventFinished {
					kind = "finished"
				}
				port = append(port, kind+" "+w.Label()+" "+p.URL.String())
			})
		})
		d.hooks.OnPageLoad = func(e core.PageLoadEvent) {
			d.note("%s %s %s %q %d", e.WindowLabel, e.Event, e.URL, e.Error, e.ErrorCode)
		}
	}, func(d *desk, g *glass) {
		d.create("a")
		d.inLoop(func() {
			p := g.pages[0]
			d.on(func() {
				p.attrs.OnPageLoadHandler(wry.PageLoadStarted, "https://gone/")
				p.attrs.Extension.PageLoadFailed(wry.PageLoadFailure{URL: "https://gone/", Message: "webview2 error status 14", Code: 14})
				p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "https://gone/")
			})
			d.want(`a started https://gone/ "" 0`, `a failed https://gone/ "webview2 error status 14" 14`)
			if want := []string{"started a https://gone/", "finished a https://gone/"}; !slices.Equal(port, want) {
				t.Errorf("inner page load handler got %q, want %q", port, want)
			}
		})
	})
}

func TestAdapterWebviewProcessTerminate(t *testing.T) {
	guitest.Headless(t, "send WebKit's notification through the in-memory webview delegate")
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		switch d.system.os {
		case wryrt.OSMacOS:
			o.Settings.GOOS = "darwin"
		case wryrt.OSWindows:
			o.Settings.GOOS = "windows"
		default:
			o.Settings.GOOS = "linux"
		}
		d.hooks.OnWebviewProcessTerminate = func(view *tauri.Webview) {
			d.note("view %s", view.Label())
			if err := view.Reload(); err != nil {
				t.Error(err)
			}
		}
		d.hooks.OnWebContentProcessTerminate = func(label string) { d.note("window %s", label) }
	}, func(d *desk, g *glass) {
		first := d.create("editor")
		d.create("other")
		d.inLoop(func() {
			old := g.pages[0]
			if d.system.os != wryrt.OSMacOS {
				d.on(func() { old.attrs.Extension.ProcessTerminated() })
				d.want("window editor")
				return
			}
			if old.terminated == nil {
				t.Error("missing macOS handler")
				return
			}
			d.on(old.terminated)
			d.want("view editor", "window editor")
			if !slices.Contains(old.log, "reload") || slices.Contains(g.pages[1].log, "reload") {
				t.Error("wrong target", old.log, g.pages[1].log)
			}
			first.Close()
			d.create("editor")
			d.on(old.terminated)
			d.want("destroyed editor")
			current := g.pages[len(g.pages)-1]
			if slices.Contains(current.log, "reload") {
				t.Error("old delegate reloaded a new view")
			}
			d.on(current.terminated)
			d.want("view editor", "window editor")
		})
	})
}

func TestAdapterDownloads(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var answer core.DownloadDecision
	hook := func(d *desk) core.DownloadHandler {
		return func(e core.DownloadEvent) core.DownloadDecision {
			d.note("%s %s %s as %q to %q ok=%t %q", e.WindowLabel, e.Kind, e.URL, e.SuggestedFilename, filepath.ToSlash(e.DestinationPath), e.Success, e.Error)
			return answer
		}
	}
	onGlass(t, func(d *desk, _ *desktopadapter.Options) {
		answer = core.DownloadDecision{}
		d.hooks.OnDownload = hook(d)
	}, func(d *desk, g *glass) {
		a := d.create("a")
		d.create("b")
		dir := t.TempDir()
		d.inLoop(func() {
			d.on(func() {
				p := g.pages[0].attrs
				start := func(address, path string) (string, bool) {
					ok := p.DownloadStartedHandler(address, &path)
					return path, ok
				}
				const u = "https://example.org/f"
				if path, ok := start(u, "/tmp/f.zip"); path != "/tmp/f.zip" || !ok {
					t.Error(path, ok)
				}
				d.want(`a requested ` + u + ` as "f.zip" to "/tmp/f.zip" ok=false ""`)
				// A second one of the same address, elsewhere. They end in order.
				to := filepath.Join(dir, "new", "g.zip")
				answer = core.DownloadDecision{DestinationPath: " " + to + " "}
				if path, ok := start(u, "/tmp/f.zip"); path != to || !ok {
					t.Error(path, ok)
				}
				if info, err := os.Stat(filepath.Dir(to)); err != nil || !info.IsDir() {
					t.Error("no folder:", err)
				}
				p.DownloadCompletedHandler(u, nil, true)
				p.Extension.DownloadFailed(u, "disk full")
				p.DownloadCompletedHandler(u, nil, false)
				d.want(`a requested `+u+` as "f.zip" to "/tmp/f.zip" ok=false ""`,
					`a finished `+u+` as "f.zip" to "/tmp/f.zip" ok=true ""`,
					`a finished `+u+` as "f.zip" to "`+filepath.ToSlash(to)+`" ok=false "disk full"`)
				// A refused one, one that nobody asked about, and one without a folder are forwarded as the engine reports them.
				answer = core.DownloadDecision{Cancel: true}
				if _, ok := start(u, "/tmp/f.zip"); ok {
					t.Error("not cancelled")
				}
				p.DownloadCompletedHandler(u, nil, false)
				p.DownloadCompletedHandler("https://example.org/other", nil, true)
				file := filepath.Join(dir, "file")
				if err := os.WriteFile(file, nil, 0o600); err != nil {
					t.Error(err)
				}
				answer = core.DownloadDecision{DestinationPath: filepath.Join(file, "x")}
				if _, ok := start(u, "/tmp/f.zip"); ok || d.logged("download_mkdir_failed") != 1 {
					t.Error("saved without a folder")
				}
				p.DownloadCompletedHandler(u, nil, false)
				d.want(
					`a requested `+u+` as "f.zip" to "/tmp/f.zip" ok=false ""`,
					`a finished `+u+` as "" to "" ok=false "download failed"`,
					`a finished https://example.org/other as "" to "" ok=true ""`,
					`a requested `+u+` as "f.zip" to "/tmp/f.zip" ok=false ""`,
					`a finished `+u+` as "" to "" ok=false "download failed"`,
				)
				// Without a reason, with a path from the engine.
				answer = core.DownloadDecision{}
				start(u, "")
				end := "/tmp/end"
				p.DownloadCompletedHandler(u, &end, false)
				d.want(`a requested `+u+` as "" to "" ok=false ""`, `a finished `+u+` as "" to "/tmp/end" ok=false "download failed"`)
				// The window goes first.
				start(u, "/tmp/f.zip")
				a.Close()
				p.DownloadCompletedHandler(u, nil, true)
				if _, ok := start(u, "/tmp/f.zip"); ok {
					t.Error("a webview that is gone downloads")
				}
				d.want(`a requested `+u+` as "f.zip" to "/tmp/f.zip" ok=false ""`, "destroyed a")
			})
		})
	})
	// Without a callback the webview keeps what it does with files today.
	onGlass(t, nil, func(d *desk, g *glass) {
		d.create("a")
		d.inLoop(func() {
			if g.pages[0].attrs.DownloadCompletedHandler != nil {
				t.Error("a handler that nobody wants")
			}
		})
	})
}

// As in Tauri 2.12.7 the adapter forwards every DownloadEventFinished reported by the engine
// without swallowing it. On Windows (WebView2) and Linux (WebKitGTK) a refused download emits
// (url, nil, false); on macOS and iOS (WKWebView) none arrives.
func TestAdapterDownloadsCancelled(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	const u = "https://example.org/same.zip"
	run := func(t *testing.T, fn func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision))) {
		t.Helper()
		var answer core.DownloadDecision
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			switch d.system.os {
			case wryrt.OSMacOS:
				o.Settings.GOOS = "darwin"
			case wryrt.OSWindows:
				o.Settings.GOOS = "windows"
			default:
				o.Settings.GOOS = "linux"
			}
			answer = core.DownloadDecision{}
			d.hooks.OnDownload = func(e core.DownloadEvent) core.DownloadDecision {
				d.note("%s %s %s to %q ok=%t %q", e.WindowLabel, e.Kind, e.URL, filepath.ToSlash(e.DestinationPath), e.Success, e.Error)
				return answer
			}
		}, func(d *desk, g *glass) {
			d.create("a")
			d.create("b")
			d.inLoop(func() {
				d.on(func() {
					p := g.pages[0].attrs
					start := func(address, path string) (string, bool) {
						ok := p.DownloadStartedHandler(address, &path)
						return path, ok
					}
					fn(d, start, p.DownloadCompletedHandler, func(a core.DownloadDecision) { answer = a })
				})
			})
		})
	}

	t.Run("refused_then_allowed_without_cancelled_end", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			setAnswer(core.DownloadDecision{Cancel: true})
			if _, ok := start(u, "/tmp/a.zip"); ok {
				t.Fatal("refused download allowed")
			}
			setAnswer(core.DownloadDecision{})
			if _, ok := start(u, "/tmp/b.zip"); !ok {
				t.Fatal("allowed download refused")
			}
			okPath := "/tmp/b.zip"
			end(u, &okPath, true)
			d.want(
				`a requested `+u+` to "/tmp/a.zip" ok=false ""`,
				`a requested `+u+` to "/tmp/b.zip" ok=false ""`,
				`a finished `+u+` to "/tmp/b.zip" ok=true ""`,
			)
		})
	})

	t.Run("refused_then_allowed_failure_not_swallowed_on_macos", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			if d.system.os != wryrt.OSMacOS {
				return
			}
			setAnswer(core.DownloadDecision{Cancel: true})
			if _, ok := start(u, "/tmp/a.zip"); ok {
				t.Fatal("refused download allowed")
			}
			setAnswer(core.DownloadDecision{})
			if _, ok := start(u, "/tmp/b.zip"); !ok {
				t.Fatal("allowed download refused")
			}
			end(u, nil, false)
			d.want(
				`a requested `+u+` to "/tmp/a.zip" ok=false ""`,
				`a requested `+u+` to "/tmp/b.zip" ok=false ""`,
				`a finished `+u+` to "/tmp/b.zip" ok=false "download failed"`,
			)
		})
	})

	t.Run("two_at_once", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			dir := t.TempDir()
			first := filepath.Join(dir, "one.zip")
			second := filepath.Join(dir, "two.zip")
			setAnswer(core.DownloadDecision{DestinationPath: first})
			if _, ok := start(u, "/tmp/one.zip"); !ok {
				t.Fatal("first download refused")
			}
			setAnswer(core.DownloadDecision{DestinationPath: second})
			if _, ok := start(u, "/tmp/two.zip"); !ok {
				t.Fatal("second download refused")
			}
			if d.system.os != wryrt.OSMacOS {
				// Concurrent cancelled download whose end arrives before either allowed one finishes.
				// With no identity from the engine, the adapter forwards it and pops the oldest matching allowed entry (FIFO).
				setAnswer(core.DownloadDecision{Cancel: true})
				if _, ok := start(u, "/tmp/cancel.zip"); ok {
					t.Fatal("cancelled download allowed")
				}
				end(u, nil, false)
			}
			end(u, &first, true)
			end(u, &second, true)
			want := []string{
				`a requested ` + u + ` to "/tmp/one.zip" ok=false ""`,
				`a requested ` + u + ` to "/tmp/two.zip" ok=false ""`,
			}
			if d.system.os != wryrt.OSMacOS {
				want = append(want,
					`a requested `+u+` to "/tmp/cancel.zip" ok=false ""`,
					`a finished `+u+` to "`+filepath.ToSlash(first)+`" ok=false "download failed"`,
				)
			}
			want = append(want,
				`a finished `+u+` to "`+filepath.ToSlash(first)+`" ok=true ""`,
				`a finished `+u+` to "`+filepath.ToSlash(second)+`" ok=true ""`,
			)
			d.want(want...)
		})
	})

	t.Run("refused_where_engine_reports_end_anyway", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			setAnswer(core.DownloadDecision{Cancel: true})
			if _, ok := start(u, "/tmp/cancel.zip"); ok {
				t.Fatal("refused download allowed")
			}
			end(u, nil, false)
			setAnswer(core.DownloadDecision{})
			if _, ok := start(u, "/tmp/ok.zip"); !ok {
				t.Fatal("allowed download refused")
			}
			okPath := "/tmp/ok.zip"
			end(u, &okPath, true)
			d.want(
				`a requested `+u+` to "/tmp/cancel.zip" ok=false ""`,
				`a finished `+u+` to "" ok=false "download failed"`,
				`a requested `+u+` to "/tmp/ok.zip" ok=false ""`,
				`a finished `+u+` to "/tmp/ok.zip" ok=true ""`,
			)
		})
	})

	t.Run("refused_then_allowed_with_cancelled_end_before_allowed_end", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			if d.system.os == wryrt.OSMacOS {
				return
			}
			setAnswer(core.DownloadDecision{Cancel: true})
			if _, ok := start(u, "/tmp/cancel.zip"); ok {
				t.Fatal("refused download allowed")
			}
			setAnswer(core.DownloadDecision{})
			if _, ok := start(u, "/tmp/ok.zip"); !ok {
				t.Fatal("allowed download refused")
			}
			end(u, nil, false)
			okPath := "/tmp/ok.zip"
			end(u, &okPath, true)
			d.want(
				`a requested `+u+` to "/tmp/cancel.zip" ok=false ""`,
				`a requested `+u+` to "/tmp/ok.zip" ok=false ""`,
				`a finished `+u+` to "/tmp/ok.zip" ok=false "download failed"`,
				`a finished `+u+` to "/tmp/ok.zip" ok=true ""`,
			)
		})
	})

	t.Run("cancelled_end_and_later_failure_both_forwarded", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			if d.system.os == wryrt.OSMacOS {
				return
			}
			setAnswer(core.DownloadDecision{Cancel: true})
			if _, ok := start(u, "/tmp/cancel.zip"); ok {
				t.Fatal("refused download allowed")
			}
			end(u, nil, false)
			setAnswer(core.DownloadDecision{})
			if _, ok := start(u, "/tmp/fail.zip"); !ok {
				t.Fatal("allowed download refused")
			}
			end(u, nil, false)
			d.want(
				`a requested `+u+` to "/tmp/cancel.zip" ok=false ""`,
				`a finished `+u+` to "" ok=false "download failed"`,
				`a requested `+u+` to "/tmp/fail.zip" ok=false ""`,
				`a finished `+u+` to "/tmp/fail.zip" ok=false "download failed"`,
			)
		})
	})

	t.Run("success_nil_path_and_failure_both_forwarded", func(t *testing.T) {
		run(t, func(d *desk, start func(string, string) (string, bool), end func(string, *string, bool), setAnswer func(core.DownloadDecision)) {
			if d.system.os == wryrt.OSMacOS {
				return
			}
			setAnswer(core.DownloadDecision{Cancel: true})
			if _, ok := start(u, "/tmp/cancel.zip"); ok {
				t.Fatal("refused download allowed")
			}
			setAnswer(core.DownloadDecision{})
			if _, ok := start(u, "/tmp/ok.zip"); !ok {
				t.Fatal("allowed download refused")
			}
			end(u, nil, true)
			end(u, nil, false)
			d.want(
				`a requested `+u+` to "/tmp/cancel.zip" ok=false ""`,
				`a requested `+u+` to "/tmp/ok.zip" ok=false ""`,
				`a finished `+u+` to "/tmp/ok.zip" ok=true ""`,
				`a finished `+u+` to "" ok=false "download failed"`,
			)
		})
	})
}

// The scene that desktopcontract.TestLifecycle plays on the current backends, with their engines. Here
// the engine is a fake that fetches the addresses and calls the handlers in the order of WebKit.
func TestAdapterBrowserLikeTheBackends(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var b *desktopcontract.Browser
	onGlass(t, func(d *desk, _ *desktopadapter.Options) {
		var err error
		if b, err = desktopcontract.NewBrowser(d.t.TempDir()); err != nil {
			t.Fatal(err)
		}
		d.hooks = desktopadapter.Callbacks{OnNavigation: b.Navigation, OnPageLoad: b.PageLoad, OnDownload: b.Download,
			WindowLifecycleHooks: core.WindowLifecycleHooks{OnCloseRequested: b.CloseRequested, OnDestroyed: b.Destroyed}}
	}, func(d *desk, g *glass) {
		g.onLoad = func(p *page, address string) {
			_ = d.Post(func() { fetch(d.t, p, address) })
		}
		if err := b.Play(desktopcontract.BrowserApp{
			Create: func(o core.WindowOptions) (func(string) error, error) {
				w, err := d.CreateWindow(o)
				if err != nil {
					return nil, err
				}
				p := g.pages[0]
				return w.LoadURL, d.Post(func() { _ = p.LoadURL(*p.attrs.URL) })
			},
			Ask:  func(label string) error { g.panes[0].event(tao.WindowEventCloseRequested{}); return nil },
			Sync: d.DispatchMainSync,
			Quit: d.Quit,
			Run:  d.Run,
		}); err != nil {
			d.t.Error(err)
		}
	})
}

// fetch is the engine after the application has allowed an address.
func fetch(t *testing.T, p *page, address string) {
	p.attrs.OnPageLoadHandler(wry.PageLoadStarted, address)
	r, err := http.Get(address)
	if err != nil {
		p.attrs.Extension.PageLoadFailed(wry.PageLoadFailure{URL: address, Message: err.Error()})
		return
	}
	defer r.Body.Close()
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	if err != nil {
		p.attrs.OnPageLoadHandler(wry.PageLoadFinished, address)
		return
	}
	path := filepath.Join(t.TempDir(), params["filename"])
	if !p.attrs.DownloadStartedHandler(address, &path) {
		return
	}
	data, err := io.ReadAll(r.Body)
	if err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	p.attrs.DownloadCompletedHandler(address, &path, err == nil)
}

// At every callback the application may do what it wants.
func TestAdapterCallbacksDoAnything(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	const u = "https://example.org/"
	type cb = desktopadapter.Callbacks
	points := map[string]struct {
		set  func(c *cb, hit func())
		fire func(d *desk, g *glass, w *pane, p *page)
	}{
		"moved": {func(c *cb, hit func()) { c.OnMoved = func(string, int, int) { hit() } }, func(_ *desk, _ *glass, w *pane, _ *page) {
			w.event(tao.WindowEventMoved{Position: dpi.PhysicalPosition{X: -1, Y: 5}})
		}},
		"resized": {func(c *cb, hit func()) { c.OnResized = func(string, int, int) { hit() } }, func(_ *desk, _ *glass, w *pane, _ *page) {
			w.event(tao.WindowEventResized{Size: w.size})
		}},
		"scale": {func(c *cb, hit func()) { c.OnDPIChanged = func(string, float64) { hit() } }, func(_ *desk, _ *glass, w *pane, _ *page) {
			w.event(tao.WindowEventScaleFactorChanged{ScaleFactor: 2, NewInnerSize: &dpi.PhysicalSize{Width: 9, Height: 9}})
		}},
		"close allowed": {func(c *cb, hit func()) { c.OnCloseRequested = func(string) bool { hit(); return true } }, func(_ *desk, _ *glass, w *pane, _ *page) {
			w.event(tao.WindowEventCloseRequested{})
		}},
		"close refused": {func(c *cb, hit func()) { c.OnCloseRequested = func(string) bool { hit(); return false } }, func(_ *desk, _ *glass, w *pane, _ *page) {
			w.event(tao.WindowEventCloseRequested{})
		}},
		"destroyed": {nil, func(_ *desk, _ *glass, w *pane, _ *page) { w.event(tao.WindowEventCloseRequested{}) }},
		"exit": {func(c *cb, hit func()) { c.OnExitRequested = func() bool { hit(); return false } }, func(d *desk, _ *glass, _ *pane, _ *page) {
			_ = d.handle.Exit(0)
		}},
		"open": {func(c *cb, hit func()) { c.OnOpenURLs = func([]string) { hit() } }, func(d *desk, _ *glass, _ *pane, _ *page) {
			_ = d.system.push(addresses(t, u))
		}},
		"reopen": {func(c *cb, hit func()) { c.OnReopen = func(bool) bool { hit(); return true } }, func(d *desk, _ *glass, _ *pane, _ *page) {
			_ = d.system.push(tao.EventReopen{})
		}},
		"navigation": {func(c *cb, hit func()) {
			c.OnNavigation = func(core.NavigationRequest) bool { hit(); return true }
		}, func(d *desk, _ *glass, _ *pane, p *page) { d.on(func() { p.asks(u) }) }},
		"new window": {func(c *cb, hit func()) {
			c.OnNavigation = func(core.NavigationRequest) bool { hit(); return true }
		}, func(d *desk, _ *glass, _ *pane, p *page) { d.on(func() { p.opens(u) }) }},
		"page": {func(c *cb, hit func()) { c.OnPageLoad = func(core.PageLoadEvent) { hit() } }, func(d *desk, _ *glass, _ *pane, p *page) {
			d.on(func() { p.attrs.OnPageLoadHandler(wry.PageLoadStarted, u) })
		}},
		"page failed": {func(c *cb, hit func()) { c.OnPageLoad = func(core.PageLoadEvent) { hit() } }, func(d *desk, _ *glass, _ *pane, p *page) {
			d.on(func() { p.attrs.Extension.PageLoadFailed(wry.PageLoadFailure{URL: u}) })
		}},
		"process": {func(c *cb, hit func()) { c.OnWebContentProcessTerminate = func(string) { hit() } }, func(d *desk, _ *glass, _ *pane, p *page) {
			d.on(func() { p.attrs.Extension.ProcessTerminated() })
		}},
		"download": {func(c *cb, hit func()) {
			c.OnDownload = func(core.DownloadEvent) (r core.DownloadDecision) { hit(); return }
		}, func(d *desk, _ *glass, _ *pane, p *page) {
			d.on(func() { path := "f"; p.attrs.DownloadStartedHandler(u, &path) })
		}},
		"download done": {func(c *cb, hit func()) {
			c.OnDownload = func(e core.DownloadEvent) (r core.DownloadDecision) {
				if e.Kind == core.DownloadFinished {
					hit()
				}
				return
			}
		}, func(d *desk, _ *glass, _ *pane, p *page) {
			d.on(func() {
				path := "f"
				p.attrs.DownloadStartedHandler(u, &path)
				p.attrs.DownloadCompletedHandler(u, nil, true)
			})
		}},
	}
	type windows struct{ own, other *desktopadapter.NativeWindow }
	again := func(d *desk, label string) error {
		_, err := d.CreateWindow(core.WindowOptions{Label: label})
		return err
	}
	actions := map[string]func(d *desk, w windows){
		"nothing":     func(*desk, windows) {},
		"close own":   func(_ *desk, w windows) { w.own.Close(); w.own.Close() },
		"close other": func(_ *desk, w windows) { w.other.Close() },
		"close all":   func(_ *desk, w windows) { w.other.Close(); w.own.Close() },
		"again": func(d *desk, w windows) {
			w.own.Close()
			var busy desktopadapter.LabelBusyError
			if err := again(d, "own"); !errors.As(err, &busy) && (err == nil || !strings.HasSuffix(err.Error(), "already exists")) {
				t.Error("the label is free too early:", err)
			}
			d.Post(func() {
				// The loop has handled the end, unless the window is only just being reported.
				if err := again(d, "own"); err != nil && !errors.As(err, &busy) {
					t.Error("the label is not free:", err)
				}
			})
		},
		"another": func(d *desk, _ windows) {
			if err := again(d, "another"); err != nil {
				t.Error(err)
			}
		},
		"quit":  func(d *desk, _ windows) { d.Quit() },
		"exit":  func(d *desk, _ windows) { d.RequestExit() },
		"panic": func(*desk, windows) { panic("in a callback") },
	}
	for at, point := range points {
		for name, act := range actions {
			t.Run(at+"/"+name, func(t *testing.T) {
				hits := 0
				var w windows
				var made, gone []string
				onGlass(t, func(d *desk, o *desktopadapter.Options) {
					hits, made, gone = 0, nil, nil
					hit := func() {
						if hits++; hits == 1 {
							act(d, w)
						}
					}
					build := o.Windows
					o.Windows = func(h *tauri.AppHandle, v desktopadapter.Window) (*tauri.WebviewWindow, error) {
						made = append(made, v.Config.Label)
						return build(h, v)
					}
					d.hooks.OnDestroyed = func(label string) {
						gone = append(gone, label)
						if point.set == nil && label == "own" {
							hit()
						}
					}
					if point.set != nil {
						point.set(&d.hooks, hit)
					}
				}, func(d *desk, g *glass) {
					if (at == "open" || at == "reopen") && d.system.os != wryrt.OSMacOS {
						return // Tauri has them only there
					}
					w = windows{d.create("own"), d.create("other")}
					d.create("last")
					go func() {
						d.running()
						point.fire(d, g, g.panes[0], g.pages[0])
						for range 4 {
							_ = d.Call(func() {}) // it may be over
						}
						d.Quit()
					}()
					d.run(nil)
					if hits == 0 {
						t.Error("the callback never ran")
					}
					slices.Sort(made)
					slices.Sort(gone)
					if !slices.Equal(made, gone) {
						t.Errorf("made %q, reported %q", made, gone)
					}
					for i, p := range g.panes {
						if p.leaked() {
							t.Error("native window", i, "is open")
						}
					}
					if name == "panic" && !strings.Contains(d.log.String(), `_panic" panic="in a callback"`) && !strings.Contains(d.log.String(), `_panic panic="in a callback"`) {
						t.Error("the log has no panic:", d.log.String())
					}
				})
			})
		}
	}
}

func TestCloseVetoDOM(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	var allow bool
	onGlass(t, func(d *desk, _ *desktopadapter.Options) {
		allow = false
		d.hooks.OnCloseRequested = func(string) bool { d.note("asked"); return allow }
	}, func(d *desk, g *glass) {
		d.create("a").SetCloseListener(true)
		p := g.pages[0]
		showOwn(p)
		d.inLoop(func() {
			for _, payload := range []string{`{"blocked":true}`, "null"} {
				d.on(func() {
					allow = payload == "null"
					p.log = nil
					g.panes[0].event(tao.WindowEventCloseRequested{})
				})
				d.running()
				d.running()
				d.want("asked")
				d.on(func() {
					if got := dom(p); !slices.Equal(got, []string{"tauri://close-requested " + payload}) {
						d.t.Errorf("DOM close event = %q, want payload %s", got, payload)
					}
				})
			}
		})
	})
}

func TestCloseListenerAfterNavigation(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	onGlass(t, nil, func(d *desk, g *glass) {
		d.create("first")
		d.create("keep")
		p := g.pages[0]
		showOwn(p)
		v := d.handle.GetWebview("first")
		if _, err := v.ListenJS(event.EventNameFromStatic("tauri://close-requested"), event.TargetOfWindow("first"), 7); err != nil {
			d.t.Fatal(err)
		}
		p.attrs.OnPageLoadHandler(wry.PageLoadStarted, "gouri://localhost/next")
		p.attrs.OnPageLoadHandler(wry.PageLoadFinished, "gouri://localhost/next")
		d.inLoop(func() {
			g.panes[0].event(tao.WindowEventCloseRequested{})
			d.running()
			d.running()
			d.on(func() {
				if !g.panes[0].closed {
					d.t.Error("old document vetoed close")
				}
			})
		})
	})
}

func TestAdapterMediaPrompt(t *testing.T) {
	guitest.Headless(t, "permission callbacks of memory webviews")
	controls(t, nil, func(d *desk, g *glass, goos string) {
		d.create("main")
		handler := g.pages[0].attrs.PermissionHandler
		if goos == "darwin" {
			for _, kind := range []wry.PermissionKind{wry.PermissionKindCamera, wry.PermissionKindMicrophone} {
				if handler == nil || handler(kind) != wry.PermissionResponseDefault {
					d.t.Error("no WebKit prompt for", kind)
				}
			}
			_, err := tauri.NewWebviewWindowBuilder(d.handle, "other", tauriutils.DefaultWebviewUrl()).
				DataDirectory(d.t.TempDir()).
				OnPermissionRequest(func(*tauri.Webview, rt.PermissionKind) rt.PermissionResponse {
					return rt.PermissionResponseDeny
				}).Build()
			if err != nil {
				d.t.Fatal(err)
			}
			if deny := g.pages[1].attrs.PermissionHandler; deny == nil || deny(wry.PermissionKindCamera) != wry.PermissionResponseDeny {
				d.t.Error("lost explicit permission handler")
			}
		} else if handler != nil {
			d.t.Error("unexpected permission handler")
		}
		d.inLoop(func() {})
	})
}

func TestReplacementViewHasNoCommittedPage(t *testing.T) {
	guitest.Headless(t, "events of memory windows")
	onGlass(t, nil, func(d *desk, g *glass) {
		d.create("keep")
		old := d.create("child")
		g.pages[1].attrs.OnPageLoadHandler(wry.PageLoadStarted, "gouri://localhost/old")
		d.inLoop(func() {
			if err := old.Close(); err != nil {
				d.t.Error(err)
				return
			}
			d.create("child")
			if err := d.EmitTo("child", "probe", nil); err != nil {
				d.t.Error(err)
			}
			d.on(func() {
				got := strings.Join(g.pages[2].log, "\n")
				if strings.Contains(got, "gouri://probe") {
					d.t.Error("replacement inherited the old committed page")
				}
			})
		})
	})
}

func TestNavigationDisarmsClose(t *testing.T) {
	guitest.Headless(t, "in-memory window")
	onGlass(t, nil, func(d *desk, g *glass) {
		w := d.create("main")
		load := g.pages[0].attrs.OnPageLoadHandler
		load(wry.PageLoadStarted, "gouri://localhost/a")
		if err := d.SetCloseRequestedListener("main", true); err != nil {
			d.t.Fatal(err)
		}
		load(wry.PageLoadStarted, "gouri://localhost/b")
		if w.HasCloseListener() {
			d.t.Error("previous document still owns the close decision")
		}
		d.Quit()
		d.run(nil)
	})
}
