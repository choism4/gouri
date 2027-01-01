package desktopadapter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	porturl "github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// ErrWindowClosed is the answer of a window that is gone, or whose webview is.
var ErrWindowClosed = errors.New("runtime: window is closed")

// WindowFactory makes a window with its webview and returns it once both are attached. If it fails
// neither is left.
type WindowFactory func(app *tauri.AppHandle, window Window) (*tauri.WebviewWindow, error)

// LabelBusyError says that the window which had the label is closed, but the event loop has not
// handled its end yet. Until then the port keeps the label, as Tauri does. CreateWindow waits for it
// except where that could last forever: on the owner thread, where nobody else could turn the loop,
// and on every thread while OnWindowDestroyed still reports the window, because Close orders the end
// only after that.
type LabelBusyError struct {
	Label string
	gone  <-chan struct{} // nil if nobody may wait
}

func (e LabelBusyError) Error() string {
	// It starts like the error for a label in use, which is known only by its text.
	return fmt.Sprintf("window %q already exists: it is closed, but the event loop has not handled its end yet", e.Label)
}

// NativeWindow is one window of the application, from its creation to its end, whoever made it. It
// never stands for a later window with the same label.
type NativeWindow struct {
	app        *App
	label      string
	disableIPC bool
	ctx        context.Context // of its requests, see RequestContext
	cancel     context.CancelFunc
	gone       chan struct{} // closed when the port has forgotten the window

	closeListener atomic.Bool // see SetCloseListener
	facade        func() any  // see Facade

	// Under the lock of app.
	window   *tauri.Window // nil until the window exists
	making   bool          // createWindow is not done with it
	closed   bool
	released bool
	refused  error // the port did not take the order to destroy it

	// What the window manager of Linux was told, see setButtons. Only for the owner thread.
	noMaximize, noMinimize bool
}

var _ core.Window = (*NativeWindow)(nil)

func (a *App) entry(label string, disableIPC bool) *NativeWindow {
	w := &NativeWindow{app: a, label: label, disableIPC: disableIPC, gone: make(chan struct{})}
	w.ctx, w.cancel = context.WithCancel(ipc.WithNativeWindowLabel(context.Background(), label))
	return w
}

// IPCDisabled says whether a window that is there was made without the bridge.
func (a *App) IPCDisabled(label string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, list := range [][]*NativeWindow{a.windows, a.leaving} {
		for _, w := range list {
			if w.label == label && w.disableIPC {
				return true
			}
		}
	}
	return false
}

// ID is the label, also after the window is closed.
func (w *NativeWindow) ID() string { return w.label }

// live is the window of the port, or nil if this one is closed or not made yet.
func (w *NativeWindow) live() *tauri.Window {
	w.app.mu.Lock()
	defer w.app.mu.Unlock()
	if w.closed {
		return nil
	}
	return w.window
}

// view is the webview that belongs to this window and has its label. A page can close the webview
// alone.
func (w *NativeWindow) view() *tauri.Webview {
	window := w.live()
	if window == nil {
		return nil
	}
	if v := window.GetWebview(w.label); v != nil && v.Window() == window {
		return v
	}
	return nil
}

// SetTitle changes the title. A closed window ignores it, and the log has any other failure.
func (w *NativeWindow) SetTitle(title string) {
	if window := w.live(); window != nil {
		w.report("set_title_failed", window.SetTitle(title))
	}
}

// SetSize changes the inner size, in physical pixels. A size that is not positive is ignored, as is
// a closed window.
func (w *NativeWindow) SetSize(width, height int) {
	if width <= 0 || height <= 0 || int64(width) > 1<<31-1 || int64(height) > 1<<31-1 {
		return
	}
	if window := w.live(); window != nil {
		w.report("set_size_failed", window.SetSize(dpi.PhysicalSize{Width: uint32(width), Height: uint32(height)}))
	}
}

func (w *NativeWindow) report(message string, err error) {
	if err != nil {
		w.app.opts.Logger.Error(message, "window", w.label, "error", err)
	}
}

// Eval starts a script in the page. It does not wait for a result.
func (w *NativeWindow) Eval(js string) error {
	view := w.view()
	if view == nil {
		return ErrWindowClosed
	}
	return view.Eval(js)
}

// LoadURL opens an absolute address. The navigation rules of the application decide about it as
// about a link in the page.
func (w *NativeWindow) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	address, err := porturl.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}
	view := w.view()
	if view == nil {
		return ErrWindowClosed
	}
	w.app.cancelHTMLDocument(w.label)
	w.app.askLoad(w.label, true)
	return view.Navigate(address)
}

// LoadHTML shows html as a document of the application. Without a base it is about:blank, and then it may call commands
// as the pages of the application do. A base gives it that address and its rights. Windows ignores the base.
func (w *NativeWindow) LoadHTML(html, base string) error {
	load := w.app.opts.Native.LoadHTML
	if load == nil {
		return missing("LoadHTML")
	}
	return w.do(func(*tauri.Window) error {
		view := w.view()
		if view == nil {
			return ErrWindowClosed
		}
		var err error
		own := base == "" || w.app.effectiveGOOS() == "windows"
		if own {
			w.app.expectHTMLDocument(w.label)
		}
		w.app.askLoad(w.label, true)
		if e := view.WithWebview(func(p tauri.PlatformWebview) {
			var navigation uint64
			if navigation, err = load(p, html, base); navigation != 0 && own {
				w.app.navigationStarted(w.label, navigation, true)
			}
		}); e != nil {
			err = e
		}
		if err != nil && own {
			w.app.failHTMLDocument(w.label)
		}
		return err
	})
}

// Facade is what wrap makes of the window the first time, and the same thing ever after.
func (w *NativeWindow) Facade(wrap func() any) any {
	w.app.mu.Lock()
	if w.facade == nil {
		w.facade = sync.OnceValue(wrap)
	}
	facade := w.facade
	w.app.mu.Unlock()
	return facade()
}

// Close destroys the window without asking, from any goroutine and any number of times.
// OnWindowDestroyed has the window before Close returns. The last window ends a running
// application, unless a plugin of the port prevents that. There is no error: a window whose event loop is over is closed too.
func (w *NativeWindow) Close() error {
	if w.app.forget(w) {
		w.app.mu.Lock()
		window := w.window
		w.app.mu.Unlock()
		if window != nil { // else createWindow does it
			w.destroy(window)
		}
	}
	return nil
}

// destroy orders the end of a window. Without the order its last event never comes, so nobody may
// wait for it.
func (w *NativeWindow) destroy(window *tauri.Window) {
	err := window.Destroy()
	if err == nil {
		return
	}
	w.report("destroy_window_failed", err)
	w.app.mu.Lock()
	defer w.app.mu.Unlock()
	w.refused = err
	w.release()
}

// connectWindows makes the port tell about every window, also one that a page makes through a
// command.
func (a *App) connectWindows(b *tauri.Builder) (*tauri.Builder, error) {
	b, err := b.OnWindowEvent(func(window *tauri.Window, e tauri.WindowEvent) {
		if _, ok := e.(tauriruntime.WindowEventDestroyed); ok {
			a.destroyed(window)
		}
	})
	if err != nil {
		return nil, err
	}
	b, err = b.TellPages(func(window *tauri.Window, e tauri.WindowEvent, scripts tauri.PageScripts) {
		if name, payload := pageEvent(e); name != "" {
			a.tellPage(window, name, payload, scripts)
		}
	})
	if err != nil {
		return nil, err
	}
	return b.Plugin(&tauri.Plugin{
		Name:          "gouri-windows",
		WindowCreated: func(window *tauri.Window) { a.adoptWindow(window, true) },
		WebviewCreated: func(v *tauri.Webview) {
			v.OnDocumentEnd(func() { a.documentEnded(v) })
			a.trackPage(v)
		},
	})
}

// CreateWindow makes a window on the owner thread and waits for it. The first call builds the
// application if it comes from the main thread; from elsewhere it waits for Run.
func (a *App) CreateWindow(o core.WindowOptions) (*NativeWindow, error) {
	return a.BuildWindow(o, nil)
}

// BuildWindow uses the same label ownership, IPC policy and lifetime as
// CreateWindow. A nil builder selects the configured window defaults.
func (a *App) BuildWindow(o core.WindowOptions, builder WindowBuilder) (*NativeWindow, error) {
	for {
		var w *NativeWindow
		var err error
		var owner bool
		if e := a.Call(func() {
			w, err = a.createWindow(o, builder)
		}); e != nil {
			return nil, e
		}
		id, _ := a.opts.Thread()
		a.mu.Lock()
		owner = id == a.owner && a.phase != collecting
		a.mu.Unlock()
		var busy LabelBusyError
		if owner || !errors.As(err, &busy) || busy.gone == nil {
			return w, err
		}
		<-busy.gone // also at the end of the application, and then Call says so
	}
}

func (a *App) createWindow(o core.WindowOptions, builder WindowBuilder) (*NativeWindow, error) {
	id, _ := a.opts.Thread()
	a.mu.Lock()
	var cfg *core.Config
	if a.configured {
		cfg = &a.config
	}
	// Keep Configure out until build has taken the same settings for the page.
	config, err := ConvertWindow(cfg, o, a.opts.Settings)
	if err != nil {
		a.mu.Unlock()
		return nil, err
	}
	if config.DisableIPC && a.opts.IPC == nil {
		a.mu.Unlock()
		return nil, errNoIPCGate
	}
	a.making++
	defer func() {
		a.mu.Lock()
		a.making--
		a.mu.Unlock()
	}()
	if err := a.buildLocked(id); err != nil {
		return nil, err
	}
	a.adoptAll()

	label := config.Config.Label
	a.mu.Lock()
	if w := a.window(label); w != nil {
		closed, native := w.closed, a.native
		a.mu.Unlock()
		if closed { // and being reported
			return nil, LabelBusyError{Label: label}
		}
		if builder != nil {
			// A WebviewWindowBuilder prepares the webview before the window.
			// A native window alone can also occupy the requested label.
			if native.Handle().GetWebview(label) != nil {
				return nil, &tauri.Error{Kind: tauri.ErrKindWebviewLabelAlreadyExists, Arg0: label}
			}
			return nil, &tauri.Error{Kind: tauri.ErrKindWindowLabelAlreadyExists, Arg0: label}
		}
		return nil, fmt.Errorf("window %q already exists", label)
	}
	if i := slices.IndexFunc(a.leaving, func(w *NativeWindow) bool { return w.label == label }); i >= 0 {
		gone, refused := a.leaving[i].gone, a.leaving[i].refused
		a.mu.Unlock()
		if refused != nil {
			return nil, fmt.Errorf("window %q already exists: it could not be closed: %w", label, refused)
		}
		return nil, LabelBusyError{label, gone}
	}
	// The options of a call add to the configuration and take nothing away.
	config.DisableIPC = config.DisableIPC || a.converted.DisableIPC[label]
	// In the list before it exists: its page can already ask while it is being made.
	w := a.entry(label, config.DisableIPC)
	w.making = true
	a.windows = append(a.windows, w)
	native := a.native
	a.mu.Unlock()

	var made *tauri.WebviewWindow
	defer func() { a.finish(w, made) }() // also if the factory panics
	config.builder = builder
	window, err := a.opts.Windows(native.Handle(), config)
	if err != nil {
		return nil, err
	}
	if window == nil {
		return nil, errors.New("runtime: the window factory returned no window")
	}
	made = window
	a.mu.Lock()
	defer a.mu.Unlock()
	if w.closed {
		return nil, ErrWindowClosed
	}
	return w, nil
}

// finish ends the making of w. If there is no window for the caller, nothing stays: what the port
// has of it is destroyed, and its label is free after that.
func (a *App) finish(w *NativeWindow, made *tauri.WebviewWindow) {
	a.mu.Lock()
	w.making = false
	if made != nil {
		w.window = made.Window
		if !w.closed {
			a.mu.Unlock()
			w.dress(w.window)
			return
		}
	}
	if !w.closed { // nobody has heard of this window, so nobody hears of its end
		w.closed = true
		a.remove(w)
		a.leaving = append(a.leaving, w)
	}
	if w.window == nil || a.phase >= stopping {
		a.free(w)
	}
	window := w.window
	if window != nil {
		// A window that reached the port will trigger RunEventExitRequested(nil) if it was the
		// last one, so note it the same way forget does.
		a.gone = a.gone || a.phase == running // see RunEventExitRequested in event
	}
	a.mu.Unlock()
	w.cancel()
	if window != nil {
		w.destroy(window) // does nothing if the factory or the user did it
	}
}

// find needs the lock.
func (a *App) find(window *tauri.Window) *NativeWindow {
	for _, list := range [][]*NativeWindow{a.windows, a.leaving} {
		for _, w := range list {
			if w.window == window {
				return w
			}
		}
	}
	return nil
}

// adopt is the entry of a window of the port. One that did not come from CreateWindow gets its
// entry here, so it counts for the end of the application, is reported when it goes, and has the
// IPC policy.
func (a *App) adopt(window *tauri.Window) *NativeWindow {
	return a.adoptWindow(window, false)
}

func (a *App) adoptWindow(window *tauri.Window, created bool) *NativeWindow {
	a.mu.Lock()
	w := a.find(window)
	if w == nil {
		// A snapshot can outlive the window. Only WindowCreated must report
		// the end of a window that was already gone when we first saw it.
		if !created && window.GetWindow(window.Label()) != window {
			a.mu.Unlock()
			return nil
		}
		for _, o := range slices.Concat(a.windows, a.leaving) {
			if o.window == nil && o.label == window.Label() {
				o.window, w = window, o
				break
			}
		}
	}
	if w != nil || a.phase >= stopping {
		a.mu.Unlock()
		return w
	}
	w = a.entry(window.Label(), a.converted.DisableIPC[window.Label()])
	w.window = window
	a.windows = append(a.windows, w)
	a.mu.Unlock()
	if window.GetWindow(w.label) != window { // it ended meanwhile, and destroyed did not know it
		a.destroyed(window)
	}
	w.dress(window)
	return w
}

// adoptAll is for windows that another goroutine has just made. The port tells about those only
// when the loop turns.
func (a *App) adoptAll() {
	a.mu.Lock()
	native := a.native
	a.mu.Unlock()
	if native == nil {
		return
	}
	for _, window := range native.Windows() {
		a.adopt(window)
	}
}

// destroyed is the last event of a window, after the port has given its label free.
func (a *App) destroyed(window *tauri.Window) {
	a.mu.Lock()
	w := a.find(window)
	a.mu.Unlock()
	if w == nil {
		return
	}
	a.forget(w)
	a.mu.Lock()
	a.free(w)
	a.mu.Unlock()
}

// remove needs the lock.
func (a *App) remove(w *NativeWindow) {
	a.windows = slices.DeleteFunc(a.windows, func(o *NativeWindow) bool { return o == w })
}

// free gives the label of w to the next window. It needs the lock.
func (a *App) free(w *NativeWindow) {
	a.leaving = slices.DeleteFunc(a.leaving, func(o *NativeWindow) bool { return o == w })
	w.release()
}

// release needs the lock.
func (w *NativeWindow) release() {
	if !w.released {
		w.released = true
		close(w.gone)
	}
}

// releaseLabels answers everybody who waits for a label. It needs the lock.
func (a *App) releaseLabels() {
	for _, w := range a.leaving {
		w.release()
	}
	a.leaving = nil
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
	a.gone = a.gone || a.phase == running // see RunEventExitRequested in event
	a.mu.Unlock()
	w.cancel()

	a.reportDestroyed(w.label)
	a.adoptAll()
	_, _ = a.tellPages("", "tauri://destroyed", map[string]string{"label": w.label})

	a.mu.Lock()
	a.remove(w)
	if a.phase >= stopping {
		w.release()
	} else if !w.released { // else its last event came while it was reported
		a.leaving = append(a.leaving, w)
	}
	a.mu.Unlock()
	return true
}

func (a *App) reportDestroyed(label string) {
	if f := a.opts.Hooks.get().OnDestroyed; f != nil {
		a.tell("on_window_destroyed_panic", func() { f(label) })
	}
}

// byLabel returns the port window with this label now. Used by menu and window plugins.
func (a *App) byLabel(label string) (*tauri.Window, error) {
	a.adoptAll()
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.window(label); w != nil && !w.closed && w.window != nil {
		return w.window, nil
	}
	return nil, fmt.Errorf("window %q not found", label)
}
