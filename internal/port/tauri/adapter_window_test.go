// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The windows of internal/desktopadapter with the window and webview builders of the port, on
// windows in memory that keep a size, a scale and a title.

package tauri_test

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// glass is a memorySystem whose windows can be looked at.
type glass struct {
	*memorySystem
	scale float64
	panes []*pane
	pages []*page

	focus map[string][2]func() // of the webviews on Windows, by label

	pageErr error
	onPage  func(*page) // while the engine makes it
	onLoad  func(p *page, url string)

	monitors  []screen
	lost      bool // the system does not name the monitor of a window, nor the main one
	policy    int
	launch    int // the policy that the start of the loop sets
	gtkRefs   int
	gtkUnrefs int
}

func (g *glass) AddFocusListeners(w *wry.WebView, got, lost func()) (gotErr, lostErr error) {
	if g.focus == nil {
		g.focus = map[string][2]func(){}
	}
	g.focus[w.ID()] = [2]func(){got, lost}
	return nil, nil
}

func (g *glass) Windows() tao.PlatformWindowBackend { return g }
func (g *glass) Webviews() wry.WebViewBackend       { return glassViews{g: g} }

func (g *glass) NewWindow(target tao.PlatformEventLoopWindowTarget, a tao.WindowAttributes, p tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	made, err := g.memorySystem.NewWindow(target, a, p)
	if err != nil {
		return nil, err
	}
	w := &pane{g: g, memoryWindow: made.(*memoryWindow), scale: g.scale, title: a.Title, visible: a.Visible}
	if a.InnerSize != nil {
		w.SetInnerSize(a.InnerSize)
	}
	g.panes = append(g.panes, w)
	return w, nil
}

type pane struct {
	*memoryWindow
	scale      float64
	size       dpi.PhysicalSize
	title      string
	visible    bool
	g          *glass
	x, y       int32
	focused    bool
	fullscreen *tao.Fullscreen
	flags      map[string]bool // see on
	log        []string
}

func (w *pane) ScaleFactor() float64        { return w.scale }
func (w *pane) InnerSize() dpi.PhysicalSize { return w.size }
func (w *pane) SetInnerSize(s dpi.Size) {
	w.s.onOwner("SetInnerSize")
	w.size, _ = s.ToPhysicalU32(w.scale)
}
func (w *pane) SetTitle(title string) { w.s.onOwner("SetTitle"); w.title = title }
func (w *pane) Title() string         { return w.title }
func (w *pane) SetVisible(v bool)     { w.visible = v }
func (w *pane) IsVisible() bool       { return w.visible }

// WebviewFrameSize is what the runtime asks on macOS for the size of a window. The only webview
// fills it.
func (g *glass) WebviewFrameSize(w *wry.WebView) dpi.LogicalSize {
	for _, p := range g.pages {
		if p.ID() == w.ID() && !p.closed {
			size, _ := p.pane.size.ToLogicalF64(p.pane.scale)
			return size
		}
	}
	panic("no webview " + w.ID())
}

func (g *glass) Reparent(*wry.WebView, *tao.Window) error { return nil }

// page is a webview.
type page struct {
	wry.InnerWebView
	pane       *pane
	g          *glass
	attrs      *wry.WebViewAttributes
	terminated func()
	log        []string
	closed     bool
}

func (p *page) ID() string { return *p.attrs.ID }
func (p *page) Close() error {
	p.closed = true
	return nil
}
func (p *page) Eval(js string, _ func(string)) error {
	p.g.onOwner("Eval")
	p.log = append(p.log, "eval "+js)
	return nil
}
func (p *page) LoadURL(url string) error {
	p.g.onOwner("LoadURL")
	if p.attrs.NavigationHandler != nil && !p.attrs.NavigationHandler(url) {
		p.log = append(p.log, "refused "+url)
		return nil
	}
	p.log = append(p.log, "load "+url)
	if p.g.onLoad != nil {
		p.g.onLoad(p, url)
	}
	return nil
}
func (p *page) SetBounds(wry.Rect) error { return nil }

type glassViews struct {
	memoryWebviews
	g *glass
}

func (v glassViews) New(_ wry.HasWindowHandle, a *wry.WebViewAttributes, platform *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	if v.g.pageErr != nil {
		return nil, v.g.pageErr
	}
	p := &page{g: v.g, attrs: a, pane: v.g.panes[len(v.g.panes)-1], terminated: platform.OnWebContentProcessTerminateHandler}
	v.g.pages = append(v.g.pages, p)
	if v.g.onPage != nil {
		v.g.onPage(p)
		if v.g.pageErr != nil {
			return nil, v.g.pageErr
		}
	}
	return p, nil
}
func (v glassViews) NewGTK(_ any, a *wry.WebViewAttributes, s *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return v.New(nil, a, s)
}

// onGlass runs test on every desktop system with the window factory of the adapter.
func onGlass(t *testing.T, change func(*desk, *desktopadapter.Options), test func(*desk, *glass)) {
	var g *glass
	onEach(t, func(d *desk, o *desktopadapter.Options) {
		g = &glass{memorySystem: d.system, scale: 1}
		d.system.target = g
		o.Runtime = wryrt.Type{System: g}
		build := desktopadapter.Factory{DataDirectory: d.t.TempDir()}.Build
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			d.handle = h
			return build(h, w)
		}
		if change != nil {
			change(d, o)
		}
	}, func(d *desk) { test(d, g) })
}

// pageWindow is what a command of a page does to open a window: it knows nothing of the adapter.
func pageWindow(d *desk, label string) *tauri.WebviewWindow {
	d.t.Helper()
	w, err := tauri.NewWebviewWindowBuilder(d.handle, label, tauriutils.DefaultWebviewUrl()).DataDirectory(d.t.TempDir()).Build()
	if err != nil {
		d.t.Error("window of a page:", err)
	}
	return w
}

// contractApp is what CheckWindowDefaults needs of a core.App. The rest comes with later steps.
type contractApp struct {
	core.App
	port  *desktopadapter.App
	plain bool // its windows have no handle, which the check would give to the real system
}

func (a contractApp) Configure(c core.Config) error { return a.port.Configure(c) }
func (a contractApp) Run() error                    { return a.port.Run() }
func (a contractApp) Quit()                         { a.port.Quit() }
func (a contractApp) CreateWindow(o core.WindowOptions) (core.Window, error) {
	w, err := a.port.CreateWindow(o)
	if err != nil {
		return nil, err // and not a nil *NativeWindow in the interface
	}
	if a.plain {
		return struct{ core.Window }{w}, nil
	}
	return w, nil
}

func (a contractApp) DispatchMainAsync(f func())               { a.port.DispatchMainAsync(f) }
func (a contractApp) DispatchMainSync(f func())                { a.port.DispatchMainSync(f) }
func (a contractApp) DestroyWindow(label string) error         { return a.port.DestroyWindow(label) }
func (a contractApp) WindowTitle(label string) (string, error) { return a.port.WindowTitle(label) }

func (a contractApp) WindowOuterSize(label string) (int, int, error) {
	return a.port.WindowOuterSize(label)
}
func (a contractApp) CurrentMonitor(label string) (*core.MonitorInfo, error) {
	return a.port.CurrentMonitor(label)
}
func (a contractApp) WindowInnerSize(label string) (int, int, error) {
	return a.port.WindowInnerSize(label)
}

func (a contractApp) WindowScaleFactor(label string) (float64, error) {
	return a.port.WindowScaleFactor(label)
}

// The contract that the current backends fulfil in the desktop jobs, without a change.
func TestAdapterWindowContract(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		onGlass(t, nil, func(d *desk, g *glass) {
			g.scale = scale
			if err := desktopcontract.CheckWindowDefaults(contractApp{port: d.App, plain: true}); err != nil {
				t.Errorf("scale %g: %v", scale, err)
			}
			d.want("destroyed main")
			d.create("other")
			for _, when := range []string{"before Run", "in the loop"} {
				check := func() {
					if err := desktopcontract.CheckLabelReuse(contractApp{port: d.App}); err != nil {
						t.Error(when, err)
					}
				}
				if when == "before Run" {
					check()
					continue
				}
				go func() {
					d.running()
					d.running() // the first window is gone
					check()
					// Away from the main thread the same call waits and gets the label.
					w, err := d.CreateWindow(core.WindowOptions{Label: "contract-reuse"})
					if err != nil {
						t.Error(err)
					} else if err := errors.Join(w.Eval("x"), d.DestroyWindow("contract-reuse")); err != nil {
						t.Error(err)
					}
					if err := d.DestroyWindow("contract-reuse"); err == nil || err.Error() != `window "contract-reuse" not found` {
						t.Error(err)
					}
					d.Quit()
				}()
			}
			d.run(nil)
		})
	}
}

func TestAdapterWindowSize(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onGlass(t, nil, func(d *desk, g *glass) {
		g.scale = 1.5
		w, err := d.CreateWindow(core.WindowOptions{Label: "a", Width: 333, Height: 201, Title: "one"})
		if err != nil {
			t.Fatal(err)
		}
		size := func(width, height int) {
			t.Helper()
			if got, h, err := d.WindowInnerSize("a"); err != nil || got != width || h != height {
				t.Errorf("%dx%d %v, want %dx%d", got, h, err, width, height)
			}
		}
		size(500, 302) // logical at creation, 301.5 is rounded away from zero
		w.SetSize(701, 403)
		size(701, 403) // physical afterwards
		for _, bad := range [][2]int{{0, 5}, {5, 0}, {-1, 5}, {5, -1}, {math.MaxInt64, 5}} {
			w.SetSize(bad[0], bad[1])
		}
		size(701, 403)
		// The window goes to another monitor: the number stays one of physical pixels.
		g.panes[0].scale = 2
		w.SetSize(640, 480)
		size(640, 480)
		if s, err := d.WindowScaleFactor("a"); s != 2 || err != nil {
			t.Error(s, err)
		}
		w.SetTitle("two")
		if title, err := d.WindowTitle("a"); title != "two" || err != nil {
			t.Error(title, err)
		}
		if _, err := d.WindowTitle("b"); err == nil || err.Error() != `window "b" not found` {
			t.Error(err)
		}
		go func() { // from elsewhere, in order
			w.SetSize(10, 11)
			w.SetSize(12, 13)
			w.SetTitle("three")
			_ = d.Call(func() {
				size(12, 13)
				if g.panes[0].title != "three" {
					t.Error(g.panes[0].title)
				}
			})
			d.Quit()
		}()
		d.run(nil)
	})
}

func TestAdapterWindowPage(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onGlass(t, nil, func(d *desk, g *glass) {
		w, err := d.CreateWindow(core.WindowOptions{Label: "a", URL: "https://example.org/start"})
		if err != nil {
			t.Fatal(err)
		}
		p := g.pages[0]
		if p.attrs.URL == nil || *p.attrs.URL != "https://example.org/start" {
			t.Error("first page", p.attrs.URL)
		}
		if err := errors.Join(w.Eval("1"), w.LoadURL("https://example.org/next?q=ä#x"), w.LoadURL("gouri://localhost/a"), w.Eval("2")); err != nil {
			t.Error(err)
		}
		want := []string{"eval 1", "load https://example.org/next?q=%C3%A4#x", "load gouri://localhost/a", "eval 2"}
		if !slices.Equal(p.log, want) {
			t.Errorf("%q", p.log)
		}
		if err := w.LoadURL(""); err == nil || err.Error() != "loadURL: empty URL" {
			t.Error(err)
		}
		for _, bad := range []string{"next.html", "http://[", "https://exa mple/"} {
			if err := w.LoadURL(bad); err == nil || !strings.HasPrefix(err.Error(), fmt.Sprintf("loadURL: parse %q: ", bad)) {
				t.Error(bad, err)
			}
		}
		if len(p.log) != len(want) {
			t.Error("a refused address was loaded")
		}
		w.Close()
		w.SetSize(5, 5)
		w.SetTitle("late")
		if err := w.Eval("late"); !errors.Is(err, desktopadapter.ErrWindowClosed) {
			t.Error(err)
		}
		if err := w.LoadURL("https://example.org/"); !errors.Is(err, desktopadapter.ErrWindowClosed) {
			t.Error(err)
		}
		if len(p.log) != len(want) || g.panes[0].title == "late" || w.ID() != "a" {
			t.Error("a closed window still works")
		}
		d.Quit()
		d.run(nil)
	})
}

// LoadURL is asked about like a link. A plugin of the application refuses here.
func TestAdapterWindowNavigationRule(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "rule", OnNavigation: func(_ *tauri.Webview, u *url.URL) bool { return u.Scheme() != "http" }})
		})
	}, func(d *desk, g *glass) {
		w := d.create("a")
		if err := errors.Join(w.LoadURL("http://example.org/"), w.LoadURL("https://example.org/")); err != nil {
			t.Error(err)
		}
		if want := []string{"refused http://example.org/", "load https://example.org/"}; !slices.Equal(g.pages[0].log, want) {
			t.Errorf("%q", g.pages[0].log)
		}
		d.Quit()
		d.run(nil)
	})
}

// A label is taken until the loop has handled the end of its window, as in Tauri. Who can wait
// does, and the old handle never reaches the new window.
func TestAdapterLabelAgain(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onGlass(t, nil, func(d *desk, g *glass) {
		first := d.create("a")
		d.create("other")
		go func() {
			for i := range 20 {
				old := first
				old.Close()
				if err := old.Eval("late"); !errors.Is(err, desktopadapter.ErrWindowClosed) {
					t.Error(i, err)
				}
				next, err := d.CreateWindow(core.WindowOptions{Label: "a"})
				if err != nil {
					t.Error(i, err)
					break
				}
				old.Close()
				old.SetTitle("stale")
				d.running()
				if title, err := d.WindowTitle("a"); err != nil || title == "stale" {
					t.Error(i, title, err)
				}
				if err := next.Eval("new"); err != nil {
					t.Error(i, err)
				}
				first = next
			}
			d.running()
			for i, p := range g.pages {
				if want := i > 1; slices.Equal(p.log, []string{"eval new"}) != want {
					t.Errorf("page %d: %q", i, p.log)
				}
			}
			d.Quit()
		}()
		d.run(nil)
	})
	// On the owner thread nobody else could turn the loop.
	onGlass(t, nil, func(d *desk, _ *glass) {
		busy := func(when string) {
			t.Helper()
			var e desktopadapter.LabelBusyError
			if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.As(err, &e) || e.Label != "a" || !strings.HasPrefix(err.Error(), `window "a" already exists`) {
				t.Error(when, w, err)
			}
		}
		d.create("a").Close()
		busy("before Run")
		d.Post(func() {
			d.create("b").Close()
			d.Post(func() {
				w := d.create("a")
				w.Close()
				busy("in the loop")
				d.Quit()
			})
		})
		d.run(nil)
	})
	// While the end is reported nobody waits: Close orders it only afterwards. Whoever asks then, and
	// on whichever thread, can tell the answer from that for a window that stays.
	for _, away := range []bool{false, true} {
		var app *desktopadapter.App
		var asked atomic.Bool // the second window of that label ends with the application
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			asked.Store(false)
			d.hooks.OnDestroyed = func(label string) {
				if label != "a" || asked.Swap(true) {
					return
				}
				_, err := app.CreateWindow(core.WindowOptions{Label: "a"})
				var e desktopadapter.LabelBusyError
				if !errors.As(err, &e) || e.Label != "a" || !strings.HasPrefix(err.Error(), `window "a" already exists`) {
					t.Errorf("in the hook, away %t: %T %v", away, err, err)
				}
				if _, err := app.CreateWindow(core.WindowOptions{Label: "other"}); err == nil || errors.As(err, &e) {
					t.Errorf("a window that stays, away %t: %T %v", away, err, err)
				}
				d.note("asked")
			}
		}, func(d *desk, _ *glass) {
			app = d.App
			d.create("other")
			w := d.create("a")
			if !away {
				w.Close()
			}
			go func() {
				w.Close()
				if _, err := d.CreateWindow(core.WindowOptions{Label: "a"}); err != nil {
					t.Error("after the hook:", err)
				}
				d.want("asked")
				d.Quit()
			}()
			d.run(nil)
		})
	}
	// The loop ends before it has handled the end of the window that had the label.
	onGlass(t, nil, func(d *desk, _ *glass) {
		d.system.hasty = true
		d.create("other")
		w := d.create("a")
		result := errs()
		d.Post(func() {
			go func() {
				_, err := d.CreateWindow(core.WindowOptions{Label: "a"})
				result <- err
			}()
			time.Sleep(20 * time.Millisecond) // it is in the queue now
			d.Quit()
			w.Close()
		})
		d.run(nil)
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error(err)
		}
	})
	// A window that cannot be destroyed keeps its label, and nobody waits for it.
	onGlass(t, nil, func(d *desk, _ *glass) {
		refused := errors.New("refused")
		w := d.create("a")
		d.create("other")
		tauri.RefuseDestroy(d.handle.GetWindow("a"), refused)
		go func() {
			w.Close()
			_, err := d.CreateWindow(core.WindowOptions{Label: "a"})
			if !errors.Is(err, refused) || !strings.HasPrefix(err.Error(), `window "a" already exists`) {
				t.Error(err)
			}
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed a", "destroyed other", "returned")
	})
	// A CreateWindow already waiting on busy.gone unblocks when Destroy returns an error.
	onGlass(t, nil, func(d *desk, _ *glass) {
		refused := errors.New("refused")
		w := d.create("a")
		d.create("other")
		entered, gate := make(chan struct{}), make(chan struct{})
		tauri.BlockAndRefuseDestroy(d.handle.GetWindow("a"), entered, gate, refused)
		result := errs()
		go func() { w.Close() }()
		go func() {
			<-entered
			go func() {
				_, err := d.CreateWindow(core.WindowOptions{Label: "a"})
				result <- err
			}()
			time.Sleep(20 * time.Millisecond)
			close(gate)
			select {
			case err := <-result:
				if !errors.Is(err, refused) || !strings.HasPrefix(err.Error(), `window "a" already exists`) {
					t.Errorf("waiter got %v, want %v", err, refused)
				}
			case <-time.After(2 * time.Second):
				t.Error("waiter did not unblock when Destroy returned an error")
			}
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed a", "destroyed other", "returned")
	})
	// Nobody waits forever for a label.
	onGlass(t, nil, func(d *desk, _ *glass) {
		w := d.create("a")
		result := errs()
		d.Post(func() {
			w.Close() // ends the application, as it is the last one
			// A busy loop, so that a window often still gets the label before the end.
			go func() {
				for range 240 {
					d.Post(func() { time.Sleep(20 * time.Microsecond) })
				}
			}()
			go func() {
				for {
					w, err := d.CreateWindow(core.WindowOptions{Label: "a"})
					if err != nil {
						result <- err
						return
					}
					w.Close() // the loop still did this work before it ended: the label is taken again, by this window
				}
			}()
		})
		d.run(nil)
		if err := <-result; !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error(err)
		}
	})
}

// Windows end in the callbacks of others, and of themselves while they are being made.
func TestAdapterCloseInCallbacks(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	for _, stage := range []string{"tauri://webview-created", "tauri://window-created"} {
		onGlass(t, nil, func(d *desk, g *glass) {
			d.create("other")
			closed := false
			if _, err := d.handle.ListenAny(stage, func(event.Event) {
				if w := d.handle.GetWindow("a"); w != nil && !closed {
					closed = true
					if err := w.Destroy(); err != nil {
						t.Error(err)
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			first, firstErr := d.CreateWindow(core.WindowOptions{Label: "a"})
			go func() {
				second, err := d.CreateWindow(core.WindowOptions{Label: "a"})
				for err != nil && strings.HasSuffix(err.Error(), "already exists") { // its end is still on the way
					second, err = d.CreateWindow(core.WindowOptions{Label: "a"})
				}
				if err != nil {
					t.Error(stage, err)
				} else if err := second.Eval("second"); err != nil {
					t.Error(stage, err)
				}
				if firstErr == nil { // the port handles the end after the callback
					if err := first.Eval("late"); !errors.Is(err, desktopadapter.ErrWindowClosed) {
						t.Error(stage, err)
					}
				}
				d.Quit()
			}()
			d.run(nil)
			if !closed {
				t.Error(stage, "never came")
			}
			for i, p := range g.panes {
				if p.leaked() {
					t.Error(stage, "native window", i, "is open")
				}
			}
		})
	}
	// In its own factory: nobody gets the window, and it ends once.
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		build := o.Windows
		first := true
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			made, err := build(h, w)
			if w.Config.Label == "a" && first {
				first = false
				d.Quit()
			}
			return made, err
		}
	}, func(d *desk, g *glass) {
		if _, err := d.CreateWindow(core.WindowOptions{Label: "a"}); err != nil {
			t.Error(err) // a Quit before Run waits for it
		}
		d.run(nil)
		d.want("destroyed a", "returned")
		if g.panes[0].leaked() {
			t.Error("the native window is open")
		}
	})
	// The user closes the window, and the hook of another window closes a third one.
	var third *desktopadapter.NativeWindow
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		d.hooks.OnDestroyed = func(label string) {
			d.note("destroyed %s", label)
			if label == "a" {
				third.Close()
			}
		}
	}, func(d *desk, g *glass) {
		d.create("a")
		third = d.create("c")
		d.create("last")
		go func() {
			d.running()
			g.panes[0].event(tao.WindowEventCloseRequested{})
			next, err := d.CreateWindow(core.WindowOptions{Label: "c"})
			for err != nil && strings.HasSuffix(err.Error(), "already exists") { // the user was not there yet
				next, err = d.CreateWindow(core.WindowOptions{Label: "c"})
			}
			if err != nil || next.Eval("x") != nil {
				t.Error(err)
			}
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed a", "destroyed c", "destroyed last", "destroyed c", "returned")
	})
}

// A failed Build leaves nothing, is not reported, and does not keep the label.
func TestAdapterFailedWindow(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	fail := errors.New("no webview")
	onGlass(t, nil, func(d *desk, g *glass) {
		d.create("other")
		g.pageErr = fail
		if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || err == nil || !strings.Contains(err.Error(), fail.Error()) {
			t.Error(w, err)
		}
		g.pageErr = nil
		go func() {
			w, err := d.CreateWindow(core.WindowOptions{Label: "a"})
			if err != nil || w.Eval("x") != nil {
				t.Error(err)
			}
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed other", "destroyed a", "returned")
		if len(g.panes) != 3 || !g.panes[1].closed {
			t.Error("the window without a webview is open")
		}
	})
	// A factory that fails after Build does not leave its window either.
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		build := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			if made, err := build(h, w); err != nil || w.Config.Label != "a" {
				return made, err
			}
			return nil, fail
		}
	}, func(d *desk, g *glass) {
		d.create("other")
		if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.Is(err, fail) {
			t.Error(w, err)
		}
		if _, err := d.IPCAccess("a"); err == nil {
			t.Error("the window that failed has access")
		}
		go func() {
			d.running()
			d.running()
			if err := d.Call(func() {
				if !g.panes[1].closed {
					t.Error("the native window is open")
				}
			}); err != nil {
				t.Error(err)
			}
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed other", "returned")
	})
	// The last finished window goes while another one is made, and that one keeps the application.
	var first *desktopadapter.NativeWindow
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		build := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			if w.Config.Label == "next" {
				first.Close()
			}
			return build(h, w)
		}
	}, func(d *desk, _ *glass) {
		first = d.create("first")
		go func() {
			w := d.create("next")
			d.running()
			d.note("still running")
			w.Close()
		}()
		d.run(nil)
		d.want("destroyed first", "still running", "destroyed next", "returned")
	})
	// The last finished window goes while another is making and then fails; a plugin preventing
	// exit without a code still keeps the application running (no Quit bypass in finish).
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		build := o.Windows
		o.Windows = func(h *tauri.AppHandle, w desktopadapter.Window) (*tauri.WebviewWindow, error) {
			if w.Config.Label == "next" {
				first.Close()
				return nil, fail
			}
			return build(h, w)
		}
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "tray", OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
				if v, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && v.Code == nil {
					d.note("plugin: exit nil")
					_ = e.PreventExit()
				}
			}})
		})
	}, func(d *desk, _ *glass) {
		first = d.create("first")
		go func() {
			d.running()
			if w, err := d.CreateWindow(core.WindowOptions{Label: "next"}); w != nil || !errors.Is(err, fail) {
				t.Error(w, err)
			}
			for range 5 {
				d.running()
			}
			d.note("still running")
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed first", "plugin: exit nil", "still running", "returned")
	})
	// attachWebviewFn failure (f2e851ae): native window is closed once (memoryWindow panics if closed twice)
	// even though WindowDispatch.Destroy is called by both buildWithWebview and adapter finish().
	for _, tc := range []struct {
		name              string
		adoptDuringAttach bool
		failSecondDestroy bool
	}{
		{name: "without adopt"},
		{name: "with adopt", adoptDuringAttach: true},
		{name: "with adopt and failing second destroy", adoptDuringAttach: true, failSecondDestroy: true},
	} {
		onGlass(t, nil, func(d *desk, g *glass) {
			var destroys int
			secondErr := errors.New("second destroy failed")
			restore := tauri.FailAttachWebview(func(w *tauri.Window) error {
				if w.Label() != "a" {
					return nil
				}
				var failFn func(n int) error
				if tc.failSecondDestroy {
					failFn = func(n int) error {
						if n == 2 {
							return secondErr
						}
						return nil
					}
				}
				tauri.CountDestroy(w, &destroys, failFn)
				if tc.adoptDuringAttach {
					_, _ = d.WindowTitle(w.Label()) // triggers adoptAll so w.window is set
				}
				return fail
			})
			defer restore()
			d.create("other")
			if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.Is(err, fail) {
				t.Error(tc.name, w, err)
			}
			go func() {
				d.running()
				d.running()
				d.Quit()
			}()
			d.run(nil)
			d.want("destroyed other", "returned")
			if len(g.panes) != 2 || !g.panes[1].closed {
				t.Errorf("%s: panes %d closed %t", tc.name, len(g.panes), len(g.panes) == 2 && g.panes[1].closed)
			}
			// Both buildWithWebview (window_mod.go) and adapter finish() call Destroy on the
			// owner thread because publishWindow ran WindowCreated synchronously before attach.
			if destroys != 2 {
				t.Errorf("%s: WindowDispatch.Destroy calls=%d, want 2", tc.name, destroys)
			}
		})
	}
}

// A window that fails after reaching the port during Run notifies a.gone the same way forget does,
// so RunEventExitRequested(nil) ends the application unless a plugin prevents it.
func TestAdapterFailedWindowExitPolicy(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	fail := errors.New("attach failed")

	// Only window fails during Run (from a goroutine): exits on its own without Quit.
	t.Run("only window during Run from goroutine", func(t *testing.T) {
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
				return b.Plugin(&tauri.Plugin{Name: "obs", OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
					if v, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && v.Code == nil {
						d.note("exit nil")
					}
				}})
			})
		}, func(d *desk, g *glass) {
			restore := tauri.FailAttachWebview(func(w *tauri.Window) error {
				if w.Label() == "a" {
					return fail
				}
				return nil
			})
			defer restore()
			go func() {
				d.running()
				if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.Is(err, fail) {
					t.Errorf("CreateWindow: %v %v", w, err)
				}
			}()
			d.run(nil)
			d.want("exit nil", "returned")
			if len(g.panes) != 1 || !g.panes[0].closed || len(d.handle.Windows()) != 0 {
				t.Errorf("panes=%d closed=%t windows=%d", len(g.panes), len(g.panes) == 1 && g.panes[0].closed, len(d.handle.Windows()))
			}
		})
	})

	// Failure before Run stays as it is today: the application does not exit when Run starts.
	t.Run("before Run stays running", func(t *testing.T) {
		onGlass(t, nil, func(d *desk, g *glass) {
			restore := tauri.FailAttachWebview(func(w *tauri.Window) error {
				if w.Label() == "a" {
					return fail
				}
				return nil
			})
			defer restore()
			if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.Is(err, fail) {
				t.Fatalf("CreateWindow: %v %v", w, err)
			}
			go func() {
				d.running()
				d.running()
				d.note("still running")
				d.Quit()
			}()
			d.run(nil)
			d.want("still running", "returned")
			if len(g.panes) != 1 || !g.panes[0].closed {
				t.Errorf("panes=%d closed=%t", len(g.panes), len(g.panes) == 1 && g.panes[0].closed)
			}
		})
	})

	// Failure during Run while another window lives: the application keeps running.
	t.Run("while another window lives", func(t *testing.T) {
		onGlass(t, nil, func(d *desk, g *glass) {
			restore := tauri.FailAttachWebview(func(w *tauri.Window) error {
				if w.Label() == "a" {
					return fail
				}
				return nil
			})
			defer restore()
			other := d.create("other")
			go func() {
				d.running()
				if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.Is(err, fail) {
					t.Errorf("CreateWindow: %v %v", w, err)
				}
				d.running()
				d.note("still running")
				other.Close()
			}()
			d.run(nil)
			d.want("still running", "destroyed other", "returned")
			if len(g.panes) != 2 || !g.panes[0].closed || !g.panes[1].closed {
				t.Errorf("panes=%d", len(g.panes))
			}
		})
	})

	// Plugin prevents the first RunEventExitRequested(nil) once, then allows the second.
	t.Run("plugin prevents once", func(t *testing.T) {
		var prevented chan struct{}
		onGlass(t, func(d *desk, o *desktopadapter.Options) {
			prevent := true
			ch := make(chan struct{})
			prevented = ch
			o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
				return b.Plugin(&tauri.Plugin{Name: "once", OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
					if v, ok := e.Runtime.(tauriruntime.RunEventExitRequested); ok && v.Code == nil {
						if prevent {
							prevent = false
							d.note("plugin: prevented")
							_ = e.PreventExit()
							close(ch)
							return
						}
						d.note("plugin: allowed")
					}
				}})
			})
		}, func(d *desk, g *glass) {
			restore := tauri.FailAttachWebview(func(w *tauri.Window) error {
				if w.Label() == "a" {
					return fail
				}
				return nil
			})
			defer restore()
			go func() {
				d.running()
				if w, err := d.CreateWindow(core.WindowOptions{Label: "a"}); w != nil || !errors.Is(err, fail) {
					t.Errorf("CreateWindow: %v %v", w, err)
				}
				<-prevented
				d.running()
				d.note("still running")
				d.create("b").Close()
			}()
			d.run(nil)
			d.want("plugin: prevented", "still running", "destroyed b", "plugin: allowed", "returned")
			if len(g.panes) != 2 || !g.panes[0].closed || !g.panes[1].closed {
				t.Errorf("panes=%d", len(g.panes))
			}
		})
	})
}

// A window destroyed between manager registration and adopt must be forgotten immediately.
func TestAdapterAdoptAlreadyGone(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "vanish", WindowCreated: func(w *tauri.Window) {
				if w.Label() == "ghost" {
					tauri.CloseWindowForTest(w)
				}
			}})
		})
	}, func(d *desk, _ *glass) {
		d.create("main")
		go func() {
			d.running()
			if err := d.Call(func() {
				_, err := tauri.NewWebviewWindowBuilder(d.handle, "ghost", tauriutils.DefaultWebviewUrl()).DataDirectory(d.t.TempDir()).Build()
				if err == nil || !strings.Contains(err.Error(), "window closed before webview attachment") {
					t.Errorf("ghost build error: %v", err)
				}
				// Checked before the event loop handles WindowEventDestroyed: adopt itself must
				// have called destroyed when it saw the window was already gone from the manager.
				if _, err := d.WindowTitle("ghost"); err == nil || err.Error() != `window "ghost" not found` {
					t.Errorf("ghost still live right after adopt: %v", err)
				}
				d.note("after build")
			}); err != nil {
				t.Error(err)
			}
			d.running()
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed ghost", "after build", "destroyed main", "returned")
	})
}

// A window that a page made is a window of the application: it keeps it alive, its end is reported,
// and CreateWindow knows its label.
func TestAdapterPageWindows(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	onGlass(t, nil, func(d *desk, _ *glass) {
		main := d.create("main")
		go func() {
			w := pageWindow(d, "tool")
			if _, err := d.CreateWindow(core.WindowOptions{Label: "tool"}); err == nil || err.Error() != `window "tool" already exists` {
				t.Error(err)
			}
			main.Close()
			d.running()
			d.note("still running")
			if title, err := d.WindowTitle("tool"); err != nil {
				t.Error(title, err)
			}
			_ = w.Window.Close() // the page asks, and nobody refuses
		}()
		d.run(nil)
		d.want("destroyed main", "still running", "destroyed tool", "returned")
	})
	// The last known window goes before the loop has told about the new one.
	var closed chan struct{}
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		closed = make(chan struct{})
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.Plugin(&tauri.Plugin{Name: "slow", WindowCreated: func(w *tauri.Window) {
				if w.Label() == "tool" {
					<-closed
				}
			}})
		})
	}, func(d *desk, _ *glass) {
		main := d.create("main")
		go func() {
			d.running()
			w := pageWindow(d, "tool")
			main.Close()
			close(closed)
			for range 10 { // a Quit would end this
				if err := d.Call(func() {}); err != nil {
					t.Error(err)
				}
				time.Sleep(time.Millisecond)
			}
			d.note("still running")
			_ = w.Window.Destroy()
		}()
		d.run(nil)
		d.want("destroyed main", "still running", "destroyed tool", "returned")
	})
	// A page takes a label in the moment in which the port gives it free.
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		again := false
		o.Connect = append(o.Connect, func(b *tauri.Builder, _ *tauri.Context, _ desktopadapter.Application) (*tauri.Builder, error) {
			return b.OnWindowEvent(func(w *tauri.Window, e tauri.WindowEvent) {
				if _, ok := e.(tauriruntime.WindowEventDestroyed); ok && w.Label() == "a" && !again {
					again = true
					pageWindow(d, "a")
				}
			})
		})
	}, func(d *desk, _ *glass) {
		d.create("other")
		old := d.create("a")
		go func() {
			old.Close()
			d.running()
			d.running()
			if _, err := d.CreateWindow(core.WindowOptions{Label: "a"}); err == nil || err.Error() != `window "a" already exists` {
				t.Error(err)
			}
			d.Quit()
		}()
		d.run(nil)
		d.want("destroyed a", "destroyed other", "destroyed a", "returned")
	})
}

// A page can close a webview or move it to another window. The window stays, and what it did with
// the webview fails.
func TestAdapterWebviewLeaves(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var access func(string) (desktopadapter.IPCAccess, error)
	onGlass(t, func(_ *desk, o *desktopadapter.Options) {
		o.IPC = func(b *tauri.Builder, _ *tauri.Context, a func(string) (desktopadapter.IPCAccess, error)) (*tauri.Builder, error) {
			access = a
			return b, nil
		}
	}, func(d *desk, g *glass) {
		a, _ := d.create("a"), d.create("b")
		if _, err := d.CreateWindow(core.WindowOptions{Label: "quiet", DisableIPC: true}); err != nil {
			t.Fatal(err)
		}
		gone := func() {
			t.Helper()
			if err := a.Eval("x"); !errors.Is(err, desktopadapter.ErrWindowClosed) {
				t.Error(err)
			}
			if err := a.LoadURL("https://example.org/"); !errors.Is(err, desktopadapter.ErrWindowClosed) {
				t.Error(err)
			}
			if title, err := d.WindowTitle("a"); err != nil {
				t.Error("the window is gone too:", title, err)
			}
		}
		if err := d.handle.GetWebview("a").Reparent(d.handle.GetWindow("quiet")); err != nil {
			t.Fatal(err)
		}
		gone()
		if got, err := access("a"); err != nil || got.Window != "quiet" || !got.Blocked {
			t.Errorf("the webview has the policy of its old window: %+v %v", got, err)
		}
		if err := d.handle.GetWebview("b").Close(); err != nil {
			t.Fatal(err)
		}
		if got, err := access("b"); err == nil {
			t.Errorf("access without a webview: %+v", got)
		}
		if ctx, err := d.RequestContext("b"); err == nil {
			t.Error("a request without a webview:", ctx)
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterWindowPolicy(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var access func(string) (desktopadapter.IPCAccess, error)
	policy := &ipc.IPCPolicy{DisableIPCWindows: []string{"closed-*"}, DefaultDeny: true,
		Rules: []ipc.CapabilityRule{{Windows: []string{"main", "a", "page", "closed-*", "quiet"}, AllowedCommands: []string{"read"}}}}
	gate := func(_ *desk, o *desktopadapter.Options) {
		o.Policy = policy
		o.IPC = func(b *tauri.Builder, _ *tauri.Context, a func(string) (desktopadapter.IPCAccess, error)) (*tauri.Builder, error) {
			access = a
			return b, nil
		}
	}
	want := func(when, webview, window string, blocked bool) {
		t.Helper()
		got, err := access(webview)
		if err != nil || got.Window != window || got.Blocked != blocked || got.Policy == nil {
			t.Errorf("%s: %s: %+v %v", when, webview, got, err)
			return
		}
		if got.Policy.Authorize(window, "gouri://localhost", "", "delete") == nil {
			t.Error(when, "the rules are lost")
		}
	}
	none := func(when, webview string) {
		t.Helper()
		if got, err := access(webview); !errors.Is(err, desktopadapter.ErrWindowClosed) || got != (desktopadapter.IPCAccess{}) {
			t.Errorf("%s: %+v %v", when, got, err)
		}
	}
	reported := func(d *desk, o *desktopadapter.Options) {
		gate(d, o)
		d.hooks.OnDestroyed = func(label string) { none("while it is reported", label) }
	}
	onGlass(t, reported, func(d *desk, _ *glass) {
		if err := d.Configure(core.Config{Identifier: "org.example.demo", App: core.AppConfig{Windows: []core.WindowOptions{{Label: "quiet", DisableIPC: true}}}}); err != nil {
			t.Fatal(err)
		}
		a := d.create("a")
		policy.Rules, policy.DisableIPCWindows = nil, nil // the snapshot does not follow
		defer func(r []ipc.CapabilityRule, w []string) { policy.Rules, policy.DisableIPCWindows = r, w }(
			[]ipc.CapabilityRule{{Windows: []string{"main", "a", "page", "closed-*", "quiet"}, AllowedCommands: []string{"read"}}}, []string{"closed-*"})
		want("before Run", "a", "a", false)
		none("not there", "page")
		if _, err := d.CreateWindow(core.WindowOptions{Label: "main", DisableIPC: true}); err != nil {
			t.Error(err)
		}
		want("option", "main", "main", true)
		// A late configuration can exclude the label of an open window, and give it back if the
		// window was made with IPC.
		quiet := core.WindowOptions{Label: "quiet", DisableIPC: true}
		configure := func(windows ...core.WindowOptions) {
			t.Helper()
			if err := d.Configure(core.Config{Identifier: "org.example.demo", App: core.AppConfig{Windows: windows}}); err != nil {
				t.Error(err)
			}
		}
		configure(quiet, core.WindowOptions{Label: "a", DisableIPC: true}, core.WindowOptions{Label: "main"})
		want("configured late", "a", "a", true)
		want("the option stays", "main", "main", true)
		configure(quiet)
		want("free again", "a", "a", false)
		want("the option stays", "main", "main", true)
		go func() {
			for i := range 3 { // each time a new window under the old label
				pageWindow(d, "page")
				want("made by the page", "page", "page", false)
				pageWindow(d, "closed-1")
				want("made by the page", "closed-1", "closed-1", true)
				// Configured without IPC, so neither a page nor a call opens it with IPC.
				if i%2 == 0 {
					pageWindow(d, "quiet")
				} else {
					d.create("quiet")
				}
				want("configured", "quiet", "quiet", true)
				pageWindow(d, "unknown")
				want("no rule", "unknown", "unknown", true)
				a.Close()
				none(fmt.Sprint("closed ", i), "a")
				var err error
				if a, err = d.CreateWindow(core.WindowOptions{Label: "a"}); err != nil {
					t.Error(err)
				}
				want("again", "a", "a", false)
				for _, label := range []string{"page", "closed-1", "quiet", "unknown"} {
					if w := d.handle.GetWindow(label); w != nil {
						_ = w.Destroy()
					}
				}
				d.running()
				d.running()
				none("destroyed", "page")
			}
			d.Quit()
		}()
		d.run(nil)
		none("after the end", "a")
	})
	// The configured label is blocked as that of a webview too, in whatever window it is, and so is
	// every webview in the window that has it.
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		gate(d, o)
		o.Policy = &ipc.IPCPolicy{}
	}, func(d *desk, _ *glass) {
		if err := desktopcontract.CheckConfiguredDisableIPC(contractApp{port: d.App}, func(w core.Window) bool {
			got, err := access(w.ID())
			if err != nil {
				t.Error(err)
			}
			return got.Blocked
		}); err != nil {
			t.Error(err)
		}
		d.create("open")
		go func() {
			d.running()
			d.create("contract-quiet")
			if err := d.handle.GetWebview("contract-quiet").Reparent(d.handle.GetWindow("open")); err != nil {
				t.Error(err)
			}
			if got, err := access("contract-quiet"); err != nil || got.Window != "open" || !got.Blocked {
				t.Errorf("%+v %v", got, err)
			}
			if got, err := access("open"); err != nil || got.Blocked {
				t.Errorf("%+v %v", got, err)
			}
			if err := d.handle.GetWebview("open").Reparent(d.handle.GetWindow("contract-quiet")); err != nil {
				t.Error(err)
			}
			if got, err := access("open"); err != nil || got.Window != "contract-quiet" || !got.Blocked {
				t.Errorf("%+v %v", got, err)
			}
			d.Quit()
		}()
		d.run(nil)
	})

	// What nobody enforces is refused and not forgotten.
	desktopowner.ReleaseForTest(t)
	if _, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		return desktopadapter.Options{Runtime: wryrt.Type{System: newMemorySystem(wryrt.OSLinux)}, Thread: func() (uint64, bool) { return 1, true },
			Windows: desktopadapter.Factory{}.Build, Policy: policy}, nil
	}); !errors.Is(err, desktopowner.ErrUnavailable) || !strings.Contains(err.Error(), "no gate") {
		t.Error("policy without a gate:", err)
	}
	onGlass(t, nil, func(d *desk, _ *glass) {
		if _, err := d.CreateWindow(core.WindowOptions{DisableIPC: true}); !errors.Is(err, desktopowner.ErrUnavailable) {
			t.Error("DisableIPC without a gate:", err)
		}
		quiet := core.Config{App: core.AppConfig{Windows: []core.WindowOptions{{Label: "open"}, {Label: "quiet", DisableIPC: true}}}}
		if err := d.Configure(quiet); !errors.Is(err, desktopowner.ErrUnavailable) || !strings.Contains(err.Error(), "no gate") {
			t.Error("configured DisableIPC without a gate:", err)
		}
		if d.system.loops != 0 {
			t.Error("a loop for a refused window")
		}
		d.Quit()
		d.run(nil)
	})
}
