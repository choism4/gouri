package desktopadapter

import (
	"context"
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// WindowFactory makes a window with its webview and returns it once both are attached. If it fails
// neither is left.
type WindowFactory func(app *tauri.AppHandle, window Window) (*tauri.WebviewWindow, error)

// NativeWindow is a window of a running application. So far it can only be closed; the methods of
// core.Window follow with step 5 of port/ADOPTION.md.
type NativeWindow struct {
	app    *App
	label  string
	ctx    context.Context // of its requests, see RequestContext
	cancel context.CancelFunc
	native *tauri.WebviewWindow // under the lock of app, nil while the window is being made
	closed bool                 // under the lock of app
}

// ID is the label, also after the window is closed.
func (w *NativeWindow) ID() string { return w.label }

// Close destroys the window without asking, from any goroutine and any number of times.
// OnWindowDestroyed has the window before Close returns. The last window ends a running
// application. There is no error: a window whose event loop is over is closed too.
func (w *NativeWindow) Close() error {
	if w.app.forget(w) {
		_ = w.native.Window.Dispatcher().Destroy()
	}
	return nil
}

// CreateWindow makes a window on the owner thread and waits for it. The first call builds the
// application if it comes from the main thread; from elsewhere it waits for Run.
func (a *App) CreateWindow(o core.WindowOptions) (w *NativeWindow, err error) {
	if e := a.Call(func() { w, err = a.createWindow(o) }); e != nil {
		return nil, e
	}
	return w, err
}

func (a *App) createWindow(o core.WindowOptions) (*NativeWindow, error) {
	a.mu.Lock()
	a.making++
	var cfg *core.Config
	if a.configured {
		cfg = &a.config
	}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.making--
		a.mu.Unlock()
	}()
	// Before build, so that options which are refused leave nothing native behind.
	config, err := ConvertWindow(cfg, o, a.opts.Settings)
	if err != nil {
		return nil, err
	}
	if err := a.build(); err != nil {
		return nil, err
	}
	w := &NativeWindow{app: a, label: config.Config.Label}
	w.ctx, w.cancel = context.WithCancel(ipc.WithNativeWindowLabel(context.Background(), w.label))
	a.mu.Lock()
	if a.window(w.label) != nil {
		a.mu.Unlock()
		w.cancel()
		return nil, fmt.Errorf("window %q already exists", w.label)
	}
	// Before the window is made, because its first page can ask for something at once.
	a.windows = append(a.windows, w)
	native := a.native
	a.mu.Unlock()

	var made *tauri.WebviewWindow
	defer func() { // also if the factory panics
		a.mu.Lock()
		defer a.mu.Unlock()
		if w.native = made; made == nil {
			w.cancel()
			a.remove(w)
		}
	}()
	if made, err = a.opts.Windows(native.Handle(), config); err != nil {
		made = nil
		return nil, err
	}
	return w, nil
}

// window finds a window by its label. It needs the lock.
func (a *App) window(label string) *NativeWindow {
	i := slices.IndexFunc(a.windows, func(w *NativeWindow) bool { return w.label == label })
	if i < 0 {
		return nil
	}
	return a.windows[i]
}

// remove needs the lock.
func (a *App) remove(w *NativeWindow) {
	a.windows = slices.DeleteFunc(a.windows, func(o *NativeWindow) bool { return o == w })
}

// RequestContext is the context for a request of a webview, from any goroutine: it has the label of
// the window, exists before the first page is loaded, and ends with the window or the application.
func (a *App) RequestContext(webview string) (context.Context, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w := a.window(webview) // so far each window has one webview, with its label
	if w == nil {
		return nil, fmt.Errorf("no window for webview %q", webview)
	}
	return w.ctx, nil
}

// destroyed is for a window that the user or the port closed. One that Close closed is already
// forgotten.
func (a *App) destroyed(label string) {
	a.mu.Lock()
	w := a.window(label)
	a.mu.Unlock()
	if w != nil {
		a.forget(w)
	}
}

// forget reports a window as destroyed and takes it off the list, once. The label is still taken
// while the hook runs, as in the current backends. It says whether this call was the one.
func (a *App) forget(w *NativeWindow) bool {
	a.mu.Lock()
	if w.closed {
		a.mu.Unlock()
		return false
	}
	w.closed = true
	a.mu.Unlock()
	w.cancel()

	a.reportDestroyed(w.label)

	a.mu.Lock()
	a.remove(w)
	last := a.phase == running && !slices.ContainsFunc(a.windows, func(o *NativeWindow) bool { return o.native != nil })
	a.mu.Unlock()
	if last {
		a.Quit()
	}
	return true
}

func (a *App) reportDestroyed(label string) {
	if a.opts.OnWindowDestroyed == nil {
		return
	}
	defer a.guard("on_window_destroyed_panic", func() {})
	a.opts.OnWindowDestroyed(label)
}
