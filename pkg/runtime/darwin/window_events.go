//go:build darwin && !ios

package darwin

import (
	"fmt"
	"sync"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	taomacos "github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
)

// windowEvents takes the events of all tao windows to their Window. It stands in for
// app_state.rs until the event loop is translated (slice M2). Main thread only.
//
// An event is delivered at once, from inside the native callback. Only those of a window that
// is still being created wait, as in Tauri, until it is registered with the app.
type windowEvents struct {
	windows  map[pureobjc.ID]*Window
	creating int                                     // newTaoWindowOnMain calls under way
	early    map[pureobjc.ID][]taomacos.EventWrapper // of windows not in the map yet
}

var (
	taoEvents       = windowEvents{windows: map[pureobjc.ID]*Window{}, early: map[pureobjc.ID][]taomacos.EventWrapper{}}
	setTaoEventSink = sync.OnceFunc(func() { taomacos.SetAppState(&taoEvents) })
)

func eventWindow(wrapper taomacos.EventWrapper) pureobjc.ID {
	switch e := wrapper.(type) {
	case taomacos.StaticEvent:
		if ev, ok := e.Event.(tao.EventWindow); ok {
			if id, ok := ev.WindowId.Inner().(taomacos.Id); ok {
				return pureobjc.ID(id)
			}
		}
	case *taomacos.DpiChangedProxy:
		return pureobjc.ID(e.NsWindow())
	}
	return 0
}

// QueueEvent implements taomacos.AppState.
func (s *windowEvents) QueueEvent(wrapper taomacos.EventWrapper) {
	id := eventWindow(wrapper)
	w := s.windows[id]
	switch {
	case w == nil && s.creating > 0 && id != 0:
		s.early[id] = append(s.early[id], wrapper)
	case w == nil:
		wrapper.Close()
	case w.holdEvents:
		w.heldEvents = append(w.heldEvents, wrapper)
	default:
		w.handleEventOnMain(wrapper)
	}
}

// QueueRedraw implements taomacos.AppState. The web view draws itself.
func (*windowEvents) QueueRedraw(tao.WindowId) {}

// HandleRedraw implements taomacos.AppState.
func (*windowEvents) HandleRedraw(tao.WindowId) {}

// newTaoWindowOnMain creates the native window of w.
func newTaoWindowOnMain(w *Window, attrs tao.WindowAttributes, platform taomacos.PlatformSpecificWindowBuilderAttributes) error {
	setTaoEventSink()
	s := &taoEvents
	s.creating++
	window, err := taomacos.NewWindow(attrs, platform)
	s.creating--
	if err == nil {
		id := pureobjc.ID(window.NSWindow())
		w.tao = window
		w.nsWindow = id
		w.holdEvents = true
		w.heldEvents = s.early[id]
		delete(s.early, id)
		s.windows[id] = w
	}
	if s.creating == 0 { // what is left belongs to windows that were not created
		for id, events := range s.early {
			closeEvents(events)
			delete(s.early, id)
		}
	}
	return err
}

func closeEvents(events []taomacos.EventWrapper) {
	for _, e := range events {
		e.Close()
	}
}

// releaseEvents delivers the events that have waited for the window to be registered, and
// from then on each at once.
func (w *Window) releaseEvents() {
	_ = w.onMainNextTurn(func(_, _ pureobjc.ID) { w.deliverHeldEventsOnMain() })
}

func (w *Window) deliverHeldEventsOnMain() {
	for len(w.heldEvents) > 0 { // closing the window empties it
		e := w.heldEvents[0]
		w.heldEvents = w.heldEvents[1:]
		w.handleEventOnMain(e)
	}
	w.holdEvents = false
}

func (w *Window) callHook(event string, fn func()) {
	callVoidCallbackSafe(w.app.Logger(), event, fn)
}

// handleEventOnMain does what tauri-runtime-wry and tauri do with an event of the window.
func (w *Window) handleEventOnMain(wrapper taomacos.EventWrapper) {
	defer wrapper.Close()
	objc.AutoreleasePool(func() {
		switch e := wrapper.(type) {
		case *taomacos.DpiChangedProxy:
			w.scaleFactorChangedOnMain(e)
		case taomacos.StaticEvent:
			if ev, ok := e.Event.(tao.EventWindow); ok {
				w.handleWindowEventOnMain(ev.Event)
			}
		}
	})
}

func (w *Window) handleWindowEventOnMain(event tao.WindowEvent) {
	switch e := event.(type) {
	case tao.WindowEventCloseRequested:
		if w.closeRequested() {
			_ = w.Close()
		}
	case tao.WindowEventDestroyed:
		// Someone else has closed the native window, which is still inside its close.
		w.close(objc.DispatchMainAsync)
	case tao.WindowEventFocused:
		if e.Focused {
			w.reapplyTrafficLightsOnMain()
			w.emitEvent("tauri://focus", true)
		} else {
			w.emitEvent("tauri://blur", false)
		}
		if cb := w.app.getOnWindowFocusChanged(); cb != nil {
			w.callHook("on_window_focus_changed_panic", func() { cb(w.id, e.Focused) })
		}
	case tao.WindowEventResized:
		w.reapplyTrafficLightsOnMain()
		// Not the size of the event: the web view has replaced the view it is about.
		width, height := w.InnerSize()
		w.emitEvent("tauri://resize", map[string]int{"width": width, "height": height})
		if cb := w.app.getOnWindowResized(); cb != nil {
			w.callHook("on_window_resized_panic", func() { cb(w.id, width, height) })
		}
	case tao.WindowEventMoved:
		w.emitEvent("tauri://move", map[string]int32{"x": e.Position.X, "y": e.Position.Y})
	case tao.WindowEventThemeChanged:
		theme := "light"
		if e.Theme == tao.ThemeDark {
			theme = "dark"
		}
		w.emitEvent("tauri://theme-changed", theme)
	}
}

// scaleFactorChangedOnMain is handle_scale_factor_changed_event of tao's app_state.rs. The
// hook cannot ask for another size, so the window keeps the one it has.
func (w *Window) scaleFactorChangedOnMain(e *taomacos.DpiChangedProxy) {
	size, err := e.SuggestedSize.ToPhysicalU32(e.ScaleFactor)
	if err != nil {
		return
	}
	w.emitEvent("tauri://scale-change", map[string]any{
		"scaleFactor": e.ScaleFactor,
		"size":        map[string]uint32{"width": size.Width, "height": size.Height},
	})
	if cb := w.app.getOnWindowDPIChanged(); cb != nil {
		w.callHook("on_window_dpi_changed_panic", func() { cb(w.id, e.ScaleFactor) })
	}
}

// reapplyTrafficLightsOnMain puts the buttons back where they were asked to be, after AppKit
// has laid out the title bar. In Tauri the container of wry does this when it is drawn; it
// takes over with slice M3.
func (w *Window) reapplyTrafficLightsOnMain() {
	w.mu.Lock()
	pos := w.trafficLightPos
	w.mu.Unlock()
	if pos == nil || w.isClosed() {
		return
	}
	// The inset alone waits for a redraw of the tao view, which is not in the window anymore.
	// Setting the title moves the buttons at once.
	w.tao.SetTrafficLightInset(*pos)
	w.tao.SetTitle(w.tao.Title())
}

// The live resize hook is Gouri's own. tao does not report it, so an object of ours watches
// the notifications of the window.
var (
	liveResizeWindows = map[pureobjc.ID]*Window{} // by observer; main thread only

	liveResizeClass = sync.OnceValues(func() (pureobjc.Class, error) {
		if err := objc.LoadFrameworks(); err != nil {
			return 0, err
		}
		method := func(resizing bool) func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID) {
			return func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID) {
				w := liveResizeWindows[self]
				if w == nil {
					return
				}
				if cb := w.app.getOnWindowLiveResize(); cb != nil {
					w.callHook("on_window_live_resize_panic", func() { cb(w.id, resizing) })
				}
			}
		}
		cls, err := pureobjc.RegisterClass("GouriLiveResizeObserver", pureobjc.GetClass("NSObject"), nil, nil, []pureobjc.MethodDef{
			{Cmd: objc.Sel("liveResizeStarted:"), Fn: method(true)},
			{Cmd: objc.Sel("liveResizeEnded:"), Fn: method(false)},
		})
		if err != nil {
			return 0, fmt.Errorf("register GouriLiveResizeObserver: %w", err)
		}
		return cls, nil
	})
)

func notificationCenter() pureobjc.ID {
	return pureobjc.ID(objc.Class("NSNotificationCenter")).Send(objc.Sel("defaultCenter"))
}

func (w *Window) watchLiveResizeOnMain() error {
	cls, err := liveResizeClass()
	if err != nil {
		return err
	}
	observer := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	if observer == 0 {
		return fmt.Errorf("darwin: the live resize observer cannot be created")
	}
	w.liveResizeObserver = observer
	liveResizeWindows[observer] = w
	add := objc.Sel("addObserver:selector:name:object:")
	notificationCenter().Send(add, observer, objc.Sel("liveResizeStarted:"), objc.NSString("NSWindowWillStartLiveResizeNotification"), w.nsWindow)
	notificationCenter().Send(add, observer, objc.Sel("liveResizeEnded:"), objc.NSString("NSWindowDidEndLiveResizeNotification"), w.nsWindow)
	return nil
}

func (w *Window) unwatchLiveResizeOnMain() {
	observer := w.liveResizeObserver
	if observer == 0 {
		return
	}
	w.liveResizeObserver = 0
	delete(liveResizeWindows, observer)
	notificationCenter().Send(objc.Sel("removeObserver:"), observer)
	objc.DispatchMainAsync(func() { objc.Release(observer) }) // a method of it may be running
}

// webViewSizeOnMain is inner_size of tauri-runtime-wry 2.12.5 for a window with one web view.
func (w *Window) webViewSizeOnMain(webView pureobjc.ID) dpi.PhysicalSize {
	if webView == 0 {
		return w.tao.InnerSize()
	}
	size := objc.SendRect(webView, objc.Sel("frame")).Size
	physical, err := dpi.LogicalSize{Width: size.Width, Height: size.Height}.ToPhysicalU32(w.tao.ScaleFactor())
	if err != nil {
		return dpi.PhysicalSize{}
	}
	return physical
}
