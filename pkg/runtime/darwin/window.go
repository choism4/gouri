//go:build darwin

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsWindowStyleMaskTitled              = uintptr(1 << 0)
	nsWindowStyleMaskClosable            = uintptr(1 << 1)
	nsWindowStyleMaskMiniaturizable      = uintptr(1 << 2)
	nsWindowStyleMaskResizable           = uintptr(1 << 3)
	nsWindowStyleMaskFullScreen          = uintptr(1 << 14)
	nsWindowStyleMaskFullSizeContentView = uintptr(1 << 15)
	nsBackingStoreBuffered               = uintptr(2)

	nsWindowTitleVisible = uintptr(0)
	nsWindowTitleHidden  = uintptr(1)

	nsWindowCloseButton       = uintptr(0)
	nsWindowMiniaturizeButton = uintptr(1)
	nsWindowZoomButton        = uintptr(2)

	nsViewWidthSizable  = uintptr(1 << 1)
	nsViewHeightSizable = uintptr(1 << 4)

	wkUserScriptInjectionTimeAtDocumentStart = int(0)
	gouriMessageHandlerName                  = "gouri"
)

// ErrWindowClosed is returned when operating on a closed Window.
var ErrWindowClosed = errors.New("darwin: window is closed")

var (
	_ core.Window               = (*Window)(nil)
	_ core.NativeWindowProvider = (*Window)(nil)
	_ core.WindowReloader       = (*Window)(nil)
)

const defaultInternalsScript = "(function() {\n" + ipc.TransportCodecJS + `
  if (!window.__GOURI_INTERNALS__) {
    const pending = new Map();
    let nextId = 1;
    window.__GOURI_INTERNALS__ = {
      decodeBinary: gouriDecodeBinary,
      currentWindowLabel: function() {
        return typeof window.__GOURI_WINDOW_LABEL__ === "string" && window.__GOURI_WINDOW_LABEL__
          ? window.__GOURI_WINDOW_LABEL__
          : "main";
      },
      get windowLabel() {
        return window.__GOURI_INTERNALS__.currentWindowLabel();
      },
      invoke: function(cmd, args, options) {
        if (typeof cmd !== "string" || cmd.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: command must be a non-empty string"));
        }
        const id = "gouri_" + (nextId++);
        const windowLabel = window.__GOURI_INTERNALS__.currentWindowLabel();
        const postFallback = function() {
          return new Promise(function(resolve, reject) {
            pending.set(id, { resolve: resolve, reject: reject });
            try {
              const msg = {
                id: id,
                cmd: cmd,
                windowLabel: windowLabel,
                args: gouriEncodeArgs(args)
              };
              if (options && typeof options === "object" && options.headers) {
                const hdrs = gouriNormalizeHeaders(options.headers);
                if (hdrs) msg.headers = hdrs;
              }
              window.webkit.messageHandlers.gouri.postMessage(JSON.stringify(msg));
            } catch (err) {
              pending.delete(id);
              reject(err instanceof Error ? err : new Error(String(err)));
            }
          });
        };
        return gouriDirectInvoke(cmd, args, options, id, windowLabel, postFallback);
      },
      resolve: function(resp) {
        if (!resp || !resp.id) return;
        const entry = pending.get(resp.id);
        if (entry) {
          pending.delete(resp.id);
          if (resp.ok) {
            entry.resolve(gouriDecodeResult(resp.data));
          } else {
            entry.reject(new Error(resp.error || "unknown error"));
          }
        }
        if (typeof window.__GOURI_INTERNALS__.onResolve === "function") {
          window.__GOURI_INTERNALS__.onResolve(resp);
        }
      },
      fetchResponse: function(id, token) {
        gouriFetchIPCResponse(pending, id, token);
      },
      emit: function(event, payload) {
        if (typeof event !== "string" || event.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: event name must be a non-empty string"));
        }
        return window.__GOURI_INTERNALS__.invoke("plugin:event|emit", {
          event: event,
          payload: payload === undefined ? null : payload
        });
      },
      emitTo: function(target, event, payload) {
        if (typeof event !== "string" || event.length === 0) {
          return Promise.reject(new Error("ERR_INVALID_ARGS: event name must be a non-empty string"));
        }
        const targetLabel = typeof target === "string"
          ? target.trim()
          : (target && typeof target.label === "string" ? target.label.trim() : "");
        return window.__GOURI_INTERNALS__.invoke("plugin:event|emit_to", {
          target: targetLabel,
          label: targetLabel,
          event: event,
          payload: payload === undefined ? null : payload
        });
      }
    };
  }
  if (typeof window.__gouri_ipc_fetch !== "function") {
    window.__gouri_ipc_fetch = function(id, token) {
      const t = window.__GOURI_INTERNALS__;
      if (t && typeof t.fetchResponse === "function") {
        return t.fetchResponse(id, token);
      }
    };
  }
})();`

var (
	msgHandlerOnce sync.Once
	msgHandlerCls  pureobjc.Class
	msgHandlerErr  error

	winDelegateOnce sync.Once
	winDelegateCls  pureobjc.Class
	winDelegateErr  error

	msgHandlerMu      sync.RWMutex
	msgHandlerWindows = make(map[pureobjc.ID]*Window)

	winDelegateMu   sync.RWMutex
	delegateWindows = make(map[pureobjc.ID]*Window)
)

// Window implements core.Window backed by macOS NSWindow + WKWebView.
type Window struct {
	id         string
	app        *App
	disableIPC bool
	// dragDropEnabled mirrors Tauri's dragDropEnabled: when false the web view
	// keeps WebKit's own drag-and-drop and no tauri://drag-* events are emitted.
	dragDropEnabled      bool
	acceptFirstMouse     bool
	hasIPCResponseScheme bool
	transparent          bool

	mu               sync.Mutex
	closed           bool
	nsWindow         pureobjc.ID
	contentView      pureobjc.ID
	webView          pureobjc.ID
	ucc              pureobjc.ID
	msgHandler       pureobjc.ID
	winDelegate      pureobjc.ID
	navDelegate      pureobjc.ID
	uiDelegate       pureobjc.ID
	bgActivityToken  pureobjc.ID
	lastNavURL       string
	trafficLightPos  *objc.NSPoint
	hasCustomBG      bool
	bgColor          [4]float64
	jsCloseListener  atomic.Bool
	destroyedEmitted atomic.Bool
	lastTheme        string // guarded by mu; last theme reported via tauri://theme-changed
	// notMaximizable mirrors tao's maximizable ivar for windows without a zoom
	// button (undecorated). Guarded by mu.
	notMaximizable bool

	// Fullscreen state, guarded by mu and only changed on the main thread
	// (mirrors tao's in_fullscreen_transition / target_fullscreen / saved_style).
	// fsSavedMask and fsSavedLevel hold the style mask and level to apply when
	// fullscreen ends. They are the desired state, not a snapshot: SetResizable,
	// SetDecorations and SetAlwaysOnTop update them while the window is
	// fullscreen or animating, as tao defers resizable/decorations changes.
	fsTransition bool
	fsTarget     *bool
	fsSavedMask  uintptr
	fsHasSaved   bool
	fsSavedLevel uintptr
	fsLevelSaved bool
	// fsSettled counts finished fullscreen transitions (entered, exited or failed).
	fsSettled atomic.Uint64
}

// fullscreenDeferLocked reports whether style mask and level changes must wait
// until fullscreen ends: the window is fullscreen, animating, or carries state
// to restore. Caller holds w.mu.
func (w *Window) fullscreenDeferLocked(mask uintptr) bool {
	return mask&nsWindowStyleMaskFullScreen != 0 || w.fsTransition || w.fsHasSaved || w.fsLevelSaved
}

// deferMaskChangeLocked records set/clear bits in the mask restored when
// fullscreen ends. Caller holds w.mu.
func (w *Window) deferMaskChangeLocked(mask, set, clear uintptr) {
	saved := mask &^ nsWindowStyleMaskFullScreen
	if w.fsHasSaved {
		saved = w.fsSavedMask
	}
	w.fsSavedMask = (saved | set) &^ clear
	w.fsHasSaved = true
}

// appearanceThemeOnMain returns "dark" or "light" for view's effective appearance.
func appearanceThemeOnMain(view pureobjc.ID) string {
	appearance := view.Send(objc.Sel("effectiveAppearance"))
	if appearance == 0 {
		return "light"
	}
	names := objc.NSArray(objc.NSString("NSAppearanceNameAqua"), objc.NSString("NSAppearanceNameDarkAqua"))
	best := objc.GoString(appearance.Send(objc.Sel("bestMatchFromAppearancesWithNames:"), names))
	if best == "NSAppearanceNameDarkAqua" {
		return "dark"
	}
	return "light"
}

// noteEffectiveAppearanceOnMain emits tauri://theme-changed when the web view's
// effective appearance switches between light and dark.
func (w *Window) noteEffectiveAppearanceOnMain(view pureobjc.ID) {
	theme := appearanceThemeOnMain(view)
	w.mu.Lock()
	if w.closed || theme == w.lastTheme {
		w.mu.Unlock()
		return
	}
	w.lastTheme = theme
	w.mu.Unlock()
	w.emitEvent("tauri://theme-changed", theme)
}

func (w *Window) hasUIDelegate() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	has := w.uiDelegate != 0
	w.mu.Unlock()
	return has
}

func (w *Window) setLastNavURL(rawURL string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.lastNavURL = rawURL
	w.mu.Unlock()
}

func (w *Window) getLastNavURL() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	u := w.lastNavURL
	w.mu.Unlock()
	return u
}

// ID returns the window label/identifier.
func (w *Window) ID() string {
	return w.id
}

// NativeHandle returns the container NSView* pointer as uintptr (0 if closed).
func (w *Window) NativeHandle() uintptr {
	return w.NSView()
}

// NSView returns the container NSView* pointer as uintptr (0 if closed).
func (w *Window) NSView() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.contentView)
}

// NSWindow returns the native NSWindow* pointer as uintptr (0 if closed).
func (w *Window) NSWindow() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.nsWindow)
}

// WKWebView returns the native WKWebView* pointer as uintptr (0 if closed).
func (w *Window) WKWebView() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return uintptr(w.webView)
}

// AttachChildView attaches childNSView to the window's container NSView positioned
// below (core.NativeZOrderBelow) or above (core.NativeZOrderAbove) the WKWebView.
func (w *Window) AttachChildView(childNSView uintptr, zOrder core.NativeZOrder) error {
	if childNSView == 0 {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return w.onMainSync(func(_, wv pureobjc.ID) {
		w.mu.Lock()
		cv := w.contentView
		w.mu.Unlock()
		if cv == 0 || wv == 0 {
			return
		}
		// Ensure layer-backed compositing so CALayer sublayer order mirrors NSView
		// subview order when hosting native child surfaces below or above WKWebView.
		cv.Send(objc.Sel("setWantsLayer:"), true)
		child := pureobjc.ID(childNSView)
		pos := uintptr(1) // NSWindowAbove
		if zOrder == core.NativeZOrderBelow {
			pos = ^uintptr(0) // NSWindowBelow (-1)
		}
		cv.Send(objc.Sel("addSubview:positioned:relativeTo:"), child, pos, wv)
	})
}

// DetachChildView removes childNSView from its superview on the main thread.
func (w *Window) DetachChildView(childNSView uintptr) error {
	if childNSView == 0 {
		return errors.New("darwin: child NSView handle must not be zero")
	}
	return w.onMainSync(func(_, _ pureobjc.ID) {
		pureobjc.ID(childNSView).Send(objc.Sel("removeFromSuperview"))
	})
}

// Reload reloads the active document in the WKWebView.
func (w *Window) Reload() error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		wv.Send(objc.Sel("reload"))
	})
}

// liveHandlesOnMain returns the window's native handles if the window is still
// open. It must be called on the main thread: closing a window releases the handles
// in a later turn of the main queue (cleanupWindowObjects), so a handle read here
// stays valid until the calling main-thread closure returns, even if a hook that
// AppKit runs inside one of its calls closes the window. Such a window must not be
// ordered in again, so check isClosed before a call that would do that.
func (w *Window) liveHandlesOnMain() (nsWin, webView pureobjc.ID, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.nsWindow == 0 {
		return 0, 0, false
	}
	return w.nsWindow, w.webView, true
}

func (w *Window) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed || w.nsWindow == 0
}

// onMainSync runs fn on the main thread with the live native handles and waits for
// it. Handles are read on the main thread, never captured on the calling goroutine,
// because a concurrent Close can release them between the read and the dispatch.
func (w *Window) onMainSync(fn func(nsWin, webView pureobjc.ID)) error {
	if w.isClosed() {
		return ErrWindowClosed
	}
	err := ErrWindowClosed
	objc.DispatchMainSync(func() {
		nsWin, wv, ok := w.liveHandlesOnMain()
		if !ok {
			return
		}
		err = nil
		withRetained(nsWin, wv, fn)
	})
	return err
}

// onMainAsync is the fire-and-forget variant of onMainSync. It returns
// ErrWindowClosed if the window was already closed when called; a close that races
// with the queued closure makes the closure a no-op.
func (w *Window) onMainAsync(fn func(nsWin, webView pureobjc.ID)) error {
	if w.isClosed() {
		return ErrWindowClosed
	}
	w.runOnMain(func() { w.withLiveHandlesOnMain(fn) })
	return nil
}

// onMainNextTurn is onMainAsync, except that fn never runs before it returns.
func (w *Window) onMainNextTurn(fn func(nsWin, webView pureobjc.ID)) error {
	if w.isClosed() {
		return ErrWindowClosed
	}
	objc.DispatchMainAsync(func() { w.withLiveHandlesOnMain(fn) })
	return nil
}

// withLiveHandlesOnMain runs fn with retained handles, or not at all if the window is
// closed by now.
func (w *Window) withLiveHandlesOnMain(fn func(nsWin, webView pureobjc.ID)) {
	if nsWin, wv, ok := w.liveHandlesOnMain(); ok {
		withRetained(nsWin, wv, fn)
	}
}

// withRetained keeps the handles alive while fn runs. A native call in fn may run a
// nested event loop, which also drains the main queue and with it a deferred release.
func withRetained(nsWin, wv pureobjc.ID, fn func(nsWin, webView pureobjc.ID)) {
	objc.Retain(nsWin)
	objc.Retain(wv)
	defer objc.Release(nsWin)
	defer objc.Release(wv)
	fn(nsWin, wv)
}

// SetTitle updates the native NSWindow title on the main thread.
func (w *Window) SetTitle(title string) {
	_ = w.onMainAsync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("setTitle:"), objc.NSString(title))
		// AppKit resets standard window buttons after title updates (tao set_title).
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetSize resizes the content area to width x height physical pixels, converted
// with the window's current backing scale factor (tao set_inner_size).
func (w *Window) SetSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	_ = w.onMainAsync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		nsWin.Send(objc.Sel("setContentSize:"), objc.NSMakeSize(float64(width)/scale, float64(height)/scale))
	})
}

// windowScaleOnMain returns the window's backing scale factor (1 if unknown).
func windowScaleOnMain(nsWin pureobjc.ID) float64 {
	if scale := objc.SendFloat64(nsWin, objc.Sel("backingScaleFactor")); scale > 0 {
		return scale
	}
	return 1
}

// toPhysical converts a logical (point) value to physical pixels like dpi's
// LogicalUnit::to_physical (round half away from zero).
func toPhysical(v, scale float64) int {
	return int(math.Round(v * scale))
}

// Show makes the native NSWindow visible in front of the application's other windows.
// Like tao's set_visible it does not activate the application; Focus does.
func (w *Window) Show() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
		w.reapplyTrafficLightPositionOnMain()
	})
}

// Focus makes the native NSWindow key, orders it to front, and activates the
// application. Like tao's set_focus it does nothing while the window is hidden or
// minimized: call Show and Unminimize first.
func (w *Window) Focus() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if objc.SendBool(nsWin, objc.Sel("isMiniaturized")) || !objc.SendBool(nsWin, objc.Sel("isVisible")) {
			return
		}
		nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
		w.reapplyTrafficLightPositionOnMain()
		if w.app != nil && !w.app.smokeTest {
			nsApp := w.app.nsApp
			if nsApp == 0 {
				nsApp = sharedApplication()
			}
			if nsApp != 0 {
				nsApp.Send(objc.Sel("activateIgnoringOtherApps:"), true)
			}
		}
	})
}

// Hide removes the native NSWindow from the screen window list on the main thread.
func (w *Window) Hide() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("orderOut:"), pureobjc.ID(0))
	})
}

// IsVisible reports whether the native NSWindow is currently visible on screen.
func (w *Window) IsVisible() bool {
	var visible bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		visible = objc.SendBool(nsWin, objc.Sel("isVisible"))
	})
	return visible
}

// primaryScreenHeightOnMain returns the height of the primary (menu bar) screen,
// whose bottom-left corner is the origin of AppKit's global coordinate space.
func primaryScreenHeightOnMain() (float64, bool) {
	screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
	if screens == 0 || objc.SendUintptr(screens, objc.Sel("count")) == 0 {
		return 0, false
	}
	primary := screens.Send(objc.Sel("objectAtIndex:"), uintptr(0))
	if primary == 0 {
		return 0, false
	}
	return objc.SendRect(primary, objc.Sel("frame")).Size.Height, true
}

// topLeftYOnMain converts the bottom-left based AppKit rect r into the top-left
// based y coordinate used by Tauri and the other Gouri runtimes.
func topLeftYOnMain(r objc.NSRect) float64 {
	if h, ok := primaryScreenHeightOnMain(); ok {
		return h - (r.Origin.Y + r.Size.Height)
	}
	return r.Origin.Y
}

// SetPosition moves the window so its outer top-left corner is at (x, y) physical
// pixels, measured from the top-left corner of the primary screen and converted
// with the window's current scale factor (tao set_outer_position).
func (w *Window) SetPosition(x, y int) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		setLogicalPositionOnMain(nsWin, float64(x)/scale, float64(y)/scale)
	})
}

// setLogicalPositionOnMain puts the outer top-left corner at a logical position
// with the origin at the top left of the primary screen. Main thread.
func setLogicalPositionOnMain(nsWin pureobjc.ID, x, y float64) {
	topY := y
	if h, ok := primaryScreenHeightOnMain(); ok {
		topY = h - y
	}
	nsWin.Send(objc.Sel("setFrameTopLeftPoint:"), objc.NSMakePoint(x, topY))
}

// StartDragging initiates a native macOS window drag using the current AppKit NSEvent.
func (w *Window) StartDragging() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsApp := sharedApplication()
		if nsApp == 0 {
			return
		}
		event := nsApp.Send(objc.Sel("currentEvent"))
		if event != 0 {
			nsWin.Send(objc.Sel("performWindowDragWithEvent:"), event)
		}
	})
}

// ToggleMaximize toggles the native NSWindow zoomed/maximized state on the main thread.
func (w *Window) ToggleMaximize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
	})
}

// Minimize miniaturizes the native NSWindow on the main thread.
func (w *Window) Minimize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("miniaturize:"), pureobjc.ID(0))
	})
}

// Unminimize deminiaturizes the native NSWindow on the main thread.
func (w *Window) Unminimize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("deminiaturize:"), pureobjc.ID(0))
		w.reapplyTrafficLightPositionOnMain()
	})
}

// Maximize zooms/maximizes the native NSWindow if it is not already zoomed.
func (w *Window) Maximize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if !objc.SendBool(nsWin, objc.Sel("isZoomed")) {
			nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
		}
	})
}

// Unmaximize un-zooms the native NSWindow if it is currently zoomed.
func (w *Window) Unmaximize() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		if objc.SendBool(nsWin, objc.Sel("isZoomed")) {
			nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
		}
	})
}

// IsMaximized reports whether the native NSWindow is currently zoomed/maximized.
func (w *Window) IsMaximized() bool {
	var zoomed bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		zoomed = objc.SendBool(nsWin, objc.Sel("isZoomed"))
	})
	return zoomed
}

// IsMinimized reports whether the native NSWindow is currently miniaturized.
func (w *Window) IsMinimized() bool {
	var minimized bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		minimized = objc.SendBool(nsWin, objc.Sel("isMiniaturized"))
	})
	return minimized
}

// IsFullscreen reports whether the native NSWindow is currently in macOS full screen mode.
func (w *Window) IsFullscreen() bool {
	var fs bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		fs = (mask & nsWindowStyleMaskFullScreen) != 0
	})
	return fs
}

// SetFullscreen enters or exits macOS full screen mode if the current state differs.
func (w *Window) SetFullscreen(fullscreen bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		w.setFullscreenOnMain(nsWin, fullscreen)
	})
}

// setFullscreenOnMain follows tao's set_fullscreen/toggle_full_screen_async:
//   - AppKit ignores toggleFullScreen: while a transition animation runs, so a
//     request made then is remembered and applied when the transition ends;
//   - toggleFullScreen: does nothing without Titled|Resizable (undecorated
//     windows), so those bits are added and the original mask is restored when
//     fullscreen ends;
//   - a floating (always-on-top) level blocks fullscreen, so the level is
//     reset and restored afterwards.
func (w *Window) setFullscreenOnMain(nsWin pureobjc.ID, fullscreen bool) {
	w.mu.Lock()
	if w.fsTransition {
		target := fullscreen
		w.fsTarget = &target
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
	if ((mask & nsWindowStyleMaskFullScreen) != 0) == fullscreen {
		return
	}
	if fullscreen {
		required := nsWindowStyleMaskTitled | nsWindowStyleMaskResizable
		w.mu.Lock()
		if mask&required != required && !w.fsHasSaved {
			w.fsSavedMask = mask
			w.fsHasSaved = true
		}
		level := objc.SendUintptr(nsWin, objc.Sel("level"))
		if level != nsNormalWindowLevel && !w.fsLevelSaved {
			w.fsSavedLevel = level
			w.fsLevelSaved = true
		}
		w.mu.Unlock()
		if mask&required != required {
			nsWin.Send(objc.Sel("setStyleMask:"), mask|required)
			if w.isClosed() { // by a hook
				return
			}
		}
		if level != nsNormalWindowLevel {
			nsWin.Send(objc.Sel("setLevel:"), nsNormalWindowLevel)
		}
		if w.isClosed() {
			return // by a hook; going fullscreen would show the window again
		}
	}
	nsWin.Send(objc.Sel("toggleFullScreen:"), pureobjc.ID(0))
}

// fullscreenTransitionOnMain records that a fullscreen animation started.
func (w *Window) fullscreenTransitionOnMain() {
	w.mu.Lock()
	w.fsTransition = true
	w.mu.Unlock()
}

// fullscreenSettledOnMain ends a transition. When the window left (or failed to
// enter) fullscreen the saved style mask and level are restored. A request made
// during the transition is then applied.
func (w *Window) fullscreenSettledOnMain(nsWin pureobjc.ID, restore bool) {
	w.mu.Lock()
	w.fsTransition = false
	target := w.fsTarget
	w.fsTarget = nil
	var mask, level uintptr
	hasMask, hasLevel := false, false
	if restore {
		mask, hasMask = w.fsSavedMask, w.fsHasSaved
		level, hasLevel = w.fsSavedLevel, w.fsLevelSaved
		w.fsHasSaved, w.fsLevelSaved = false, false
	}
	w.mu.Unlock()

	objc.Retain(nsWin)
	defer objc.Release(nsWin)
	if hasMask {
		nsWin.Send(objc.Sel("setStyleMask:"), mask&^nsWindowStyleMaskFullScreen)
	}
	if hasLevel && !w.isClosed() {
		nsWin.Send(objc.Sel("setLevel:"), level)
	}
	w.fsSettled.Add(1)
	if target != nil && !w.isClosed() {
		// AppKit ignores toggleFullScreen: from inside the did-enter/did-exit
		// callbacks; apply it on the next main-queue turn (tao dispatches the
		// toggle asynchronously for the same reason).
		want := *target
		_ = w.onMainNextTurn(func(nsWin, _ pureobjc.ID) { w.setFullscreenOnMain(nsWin, want) })
	}
}

// IsFocused reports whether the native NSWindow is currently the key window.
func (w *Window) IsFocused() bool {
	var focused bool
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		focused = objc.SendBool(nsWin, objc.Sel("isKeyWindow"))
	})
	return focused
}

// InnerSize returns the content area size in physical pixels (tao inner_size).
func (w *Window) InnerSize() (int, int) {
	var width, height int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		width, height = windowContentSizeOnMain(nsWin)
	})
	return width, height
}

// OuterSize returns the window frame size in physical pixels (tao outer_size).
func (w *Window) OuterSize() (int, int) {
	var width, height int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		frame := objc.SendRect(nsWin, objc.Sel("frame"))
		scale := windowScaleOnMain(nsWin)
		width = toPhysical(frame.Size.Width, scale)
		height = toPhysical(frame.Size.Height, scale)
	})
	return width, height
}

// InnerPosition returns the top-left corner of the content area in physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) InnerPosition() (int, int) {
	var x, y int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		x, y = windowInnerPositionOnMain(nsWin)
	})
	return x, y
}

// OuterPosition returns the top-left corner of the window frame in physical
// pixels, measured from the top-left corner of the primary screen.
func (w *Window) OuterPosition() (int, int) {
	var x, y int
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		x, y = windowOuterPositionOnMain(nsWin)
	})
	return x, y
}

func windowOuterPositionOnMain(nsWin pureobjc.ID) (int, int) {
	frame := objc.SendRect(nsWin, objc.Sel("frame"))
	scale := windowScaleOnMain(nsWin)
	return toPhysical(frame.Origin.X, scale), toPhysical(topLeftYOnMain(frame), scale)
}

func windowInnerPositionOnMain(nsWin pureobjc.ID) (int, int) {
	frame := objc.SendRect(nsWin, objc.Sel("frame"))
	content := objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), frame)
	scale := windowScaleOnMain(nsWin)
	return toPhysical(content.Origin.X, scale), toPhysical(topLeftYOnMain(content), scale)
}

// ScaleFactor returns the display backing scale factor for the native NSWindow.
func (w *Window) ScaleFactor() float64 {
	var scale float64
	_ = w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale = objc.SendFloat64(nsWin, objc.Sel("backingScaleFactor"))
	})
	if scale <= 0 {
		return 1.0
	}
	return scale
}

// Center centers the native NSWindow on its screen.
func (w *Window) Center() error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		nsWin.Send(objc.Sel("center"))
	})
}

// SetResizable enables or disables user resizing of the native NSWindow.
// In fullscreen the change is applied when fullscreen ends (as tao does).
func (w *Window) SetResizable(resizable bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			if resizable {
				w.deferMaskChangeLocked(mask, nsWindowStyleMaskResizable, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, nsWindowStyleMaskResizable)
			}
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if resizable {
			mask |= nsWindowStyleMaskResizable
		} else {
			mask &^= nsWindowStyleMaskResizable
		}
		nsWin.Send(objc.Sel("setStyleMask:"), mask)
	})
}

// SetTheme sets the NSWindow appearance to dark ("dark"), light ("light"), or system default ("").
func (w *Window) SetTheme(theme string) error {
	normalized := strings.ToLower(strings.TrimSpace(theme))
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		setWindowThemeOnMain(nsWin, normalized)
		w.mu.Lock()
		hasCustomBG := w.hasCustomBG
		bg := w.bgColor
		transparent := w.transparent
		w.mu.Unlock()
		if hasCustomBG {
			applyNSBackgroundColorOnMain(nsWin, bg[0], bg[1], bg[2], bg[3], transparent)
		}
		w.reapplyTrafficLightPositionOnMain()
	})
}

func normalizeRGBAFloat(r, g, b, a float64) ([4]float64, error) {
	vals := [4]float64{r, g, b, a}
	for i, ch := range vals {
		if math.IsNaN(ch) || math.IsInf(ch, 0) {
			return [4]float64{}, fmt.Errorf("darwin: background color channels must be finite (got %v, %v, %v, %v)", r, g, b, a)
		}
		if ch < 0 {
			vals[i] = 0
		} else if ch > 1 {
			vals[i] = 1
		}
	}
	return vals, nil
}

func applyNSBackgroundColorOnMain(nsWin pureobjc.ID, r, g, b, a float64, transparent bool) {
	if nsWin == 0 {
		return
	}
	objc.AutoreleasePool(func() {
		color := objc.NSColorSRGB(r, g, b, a)
		if color == 0 {
			return
		}
		if a < 1.0 || transparent {
			nsWin.Send(objc.Sel("setOpaque:"), false)
		}
		nsWin.Send(objc.Sel("setBackgroundColor:"), color)
	})
}

// SetBackgroundColor sets the NSWindow native backdrop color using normalized
// sRGB RGBA channels in [0, 1] on the main thread.
func (w *Window) SetBackgroundColor(r, g, b, a float64) error {
	rgba, err := normalizeRGBAFloat(r, g, b, a)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed || w.nsWindow == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.hasCustomBG = true
	w.bgColor = rgba
	transparent := w.transparent
	w.mu.Unlock()

	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		applyNSBackgroundColorOnMain(nsWin, rgba[0], rgba[1], rgba[2], rgba[3], transparent)
	})
}

func setWindowThemeOnMain(nsWin pureobjc.ID, normalized string) {
	objc.AutoreleasePool(func() {
		var appearance pureobjc.ID
		switch normalized {
		case "dark":
			if cls := objc.Class("NSAppearance"); cls != 0 {
				appearance = pureobjc.ID(cls).Send(objc.Sel("appearanceNamed:"), objc.NSString("NSAppearanceNameDarkAqua"))
			}
		case "light":
			if cls := objc.Class("NSAppearance"); cls != 0 {
				appearance = pureobjc.ID(cls).Send(objc.Sel("appearanceNamed:"), objc.NSString("NSAppearanceNameAqua"))
			}
		default:
			appearance = 0
		}
		nsWin.Send(objc.Sel("setAppearance:"), appearance)
	})
}

// SetMinSize sets the minimum content area size in physical pixels, converted with
// the window's current scale factor (tao set_min_inner_size).
// Passing 0, 0 removes any minimum size constraint.
func (w *Window) SetMinSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("darwin: min size must be non-negative (%d, %d)", width, height)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		scale := windowScaleOnMain(nsWin)
		nsWin.Send(objc.Sel("setContentMinSize:"), objc.NSMakeSize(float64(width)/scale, float64(height)/scale))
	})
}

const (
	nsNormalWindowLevel   = uintptr(0)
	nsFloatingWindowLevel = uintptr(3)
)

// SetAlwaysOnTop sets whether the native NSWindow floats above standard windows.
// A floating level blocks fullscreen, so while the window is fullscreen the
// level is applied when fullscreen ends.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	level := nsNormalWindowLevel
	if alwaysOnTop {
		level = nsFloatingWindowLevel
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			w.fsSavedLevel, w.fsLevelSaved = level, true
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		nsWin.Send(objc.Sel("setLevel:"), level)
	})
}

// SetDecorations enables or disables native macOS title bar chrome on the NSWindow.
// In fullscreen the change is applied when fullscreen ends (as tao does).
func (w *Window) SetDecorations(decorations bool) error {
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		w.mu.Lock()
		if w.fullscreenDeferLocked(mask) {
			if decorations {
				w.deferMaskChangeLocked(mask, nsWindowStyleMaskTitled, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, nsWindowStyleMaskTitled)
			}
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()
		if decorations {
			mask |= nsWindowStyleMaskTitled
		} else {
			mask &^= nsWindowStyleMaskTitled
		}
		nsWin.Send(objc.Sel("setStyleMask:"), mask)
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetTitleBarStyle configures the macOS title bar appearance ("visible",
// "transparent", or "overlay") and preserves any configured traffic light inset.
func (w *Window) SetTitleBarStyle(style string) error {
	normalized := strings.ToLower(strings.TrimSpace(style))
	switch normalized {
	case "", "visible", "transparent", "overlay":
	default:
		return fmt.Errorf("darwin: invalid titleBarStyle %q (want \"visible\", \"transparent\", or \"overlay\")", style)
	}
	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		mask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
		overlay := normalized == "overlay"
		transparentBar := overlay || normalized == "transparent"
		w.mu.Lock()
		deferred := w.fullscreenDeferLocked(mask)
		if deferred {
			if overlay {
				w.deferMaskChangeLocked(mask, nsWindowStyleMaskFullSizeContentView, 0)
			} else {
				w.deferMaskChangeLocked(mask, 0, nsWindowStyleMaskFullSizeContentView)
			}
		}
		w.mu.Unlock()
		if !deferred {
			if overlay {
				mask |= nsWindowStyleMaskFullSizeContentView
			} else {
				mask &^= nsWindowStyleMaskFullSizeContentView
			}
			nsWin.Send(objc.Sel("setStyleMask:"), mask)
		}
		nsWin.Send(objc.Sel("setTitlebarAppearsTransparent:"), transparentBar)
		w.reapplyTrafficLightPositionOnMain()
	})
}

// SetTrafficLightPosition positions the standard macOS window buttons (close,
// miniaturize, zoom) at custom titlebar coordinates (x, y from top-left).
func (w *Window) SetTrafficLightPosition(x, y float64) error {
	pos := objc.NSMakePoint(x, y)
	w.mu.Lock()
	if w.closed || w.nsWindow == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.trafficLightPos = &pos
	w.mu.Unlock()

	return w.onMainSync(func(nsWin, _ pureobjc.ID) {
		applyTrafficLightPositionOnMain(nsWin, pos)
	})
}

// SetZoom sets the WKWebView page zoom scale factor (macOS 11+ setPageZoom:).
func (w *Window) SetZoom(factor float64) error {
	if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return fmt.Errorf("darwin: zoom factor must be positive and finite (got %v)", factor)
	}
	return w.onMainSync(func(_, wv pureobjc.ID) {
		sel := objc.Sel("setPageZoom:")
		if wv != 0 && objc.RespondsToSelector(wv, sel) {
			objc.SendVoidWithFloat64(wv, sel, factor)
		}
	})
}

// trafficLightLayout holds the NSTitlebarContainerView frame and horizontal
// origins for the three standard macOS window buttons (close, miniaturize, zoom).
type trafficLightLayout struct {
	TitleBarFrame objc.NSRect
	ButtonX       [3]float64
}

// computeTrafficLightLayout mirrors upstream tao's inset_traffic_lights:
// resize NSTitlebarContainerView to height (closeHeight + pos.Y) pinned to the
// top of the window (origin.y = windowHeight - titleBarHeight) so AppKit
// vertically centers the buttons inside it, and position each button's origin.x
// at pos.X + i*spacing.
func computeTrafficLightLayout(windowFrame, titleBarFrame, closeFrame objc.NSRect, spacing float64, pos objc.NSPoint) trafficLightLayout {
	if spacing <= 0 {
		spacing = 20.0
	}
	titleBarHeight := closeFrame.Size.Height + pos.Y
	nextTitleBar := titleBarFrame
	nextTitleBar.Size.Height = titleBarHeight
	nextTitleBar.Origin.Y = windowFrame.Size.Height - titleBarHeight
	return trafficLightLayout{
		TitleBarFrame: nextTitleBar,
		ButtonX: [3]float64{
			pos.X,
			pos.X + spacing,
			pos.X + 2*spacing,
		},
	}
}

func applyTrafficLightPositionOnMain(nsWin pureobjc.ID, pos objc.NSPoint) {
	if nsWin == 0 {
		return
	}
	stdBtnSel := objc.Sel("standardWindowButton:")
	closeBtn := nsWin.Send(stdBtnSel, nsWindowCloseButton)
	minBtn := nsWin.Send(stdBtnSel, nsWindowMiniaturizeButton)
	zoomBtn := nsWin.Send(stdBtnSel, nsWindowZoomButton)
	if closeBtn == 0 {
		return
	}

	frameSel := objc.Sel("frame")
	closeFrame := objc.SendRect(closeBtn, frameSel)
	spacing := 20.0
	if minBtn != 0 {
		minFrame := objc.SendRect(minBtn, frameSel)
		if diff := minFrame.Origin.X - closeFrame.Origin.X; diff > 0 {
			spacing = diff
		}
	}

	superviewSel := objc.Sel("superview")
	var titleBarContainer pureobjc.ID
	if titleBarView := closeBtn.Send(superviewSel); titleBarView != 0 {
		titleBarContainer = titleBarView.Send(superviewSel)
	}

	var layout trafficLightLayout
	if titleBarContainer != 0 {
		windowFrame := objc.SendRect(nsWin, frameSel)
		titleBarFrame := objc.SendRect(titleBarContainer, frameSel)
		layout = computeTrafficLightLayout(windowFrame, titleBarFrame, closeFrame, spacing, pos)
		titleBarContainer.Send(objc.Sel("setFrame:"), layout.TitleBarFrame)
	} else {
		layout = computeTrafficLightLayout(objc.NSRect{}, objc.NSRect{}, closeFrame, spacing, pos)
	}

	buttons := [3]pureobjc.ID{closeBtn, minBtn, zoomBtn}
	setOriginSel := objc.Sel("setFrameOrigin:")
	for i, btn := range buttons {
		if btn == 0 {
			continue
		}
		btnFrame := objc.SendRect(btn, frameSel)
		btnFrame.Origin.X = layout.ButtonX[i]
		btn.Send(setOriginSel, btnFrame.Origin)
	}
}

func windowContentSizeOnMain(nsWin pureobjc.ID) (int, int) {
	if nsWin == 0 {
		return 0, 0
	}
	frame := objc.SendRect(nsWin, objc.Sel("frame"))
	content := objc.SendRectWithRect(nsWin, objc.Sel("contentRectForFrameRect:"), frame)
	scale := windowScaleOnMain(nsWin)
	return toPhysical(content.Size.Width, scale), toPhysical(content.Size.Height, scale)
}

// callerWebview is the window as pkg/ipc needs it.
func (w *Window) callerWebview() ipc.CallerWebview {
	c := ipc.CallerWebview{Label: w.id, Eval: func(js string) error {
		if err := w.Eval(js); err != nil && !errors.Is(err, ErrWindowClosed) {
			return err
		}
		return nil
	}}
	if w.app != nil {
		c.Events = &w.app.events
	}
	return c
}

// emitEvent sends an event about this window: to the listeners for it, in any
// window, and as a DOM event to its own page.
func (w *Window) emitEvent(event string, payload any) {
	w.emitNativeEvent(event, payload, payload)
}

// emitNativeEvent is emitEvent for events whose Tauri payload is not what Gouri
// has always put into the DOM event.
func (w *Window) emitNativeEvent(event string, payload, domPayload any) {
	if w == nil {
		return
	}
	if w.app == nil {
		if js, err := buildEmitJS(event, domPayload); err == nil {
			_ = w.Eval(js)
		}
		return
	}
	_ = w.app.emit(event, payload, domPayload, []*Window{w}, ipc.EventFilterForNative(event, w.id))
}

func (w *Window) reapplyTrafficLightPositionOnMain() {
	w.mu.Lock()
	if w.closed || w.nsWindow == 0 || w.trafficLightPos == nil {
		w.mu.Unlock()
		return
	}
	nsWin := w.nsWindow
	pos := *w.trafficLightPos
	w.mu.Unlock()
	applyTrafficLightPositionOnMain(nsWin, pos)
}

// Eval evaluates JavaScript inside the window's WKWebView on the main thread.
func (w *Window) Eval(js string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		wv.Send(objc.Sel("evaluateJavaScript:completionHandler:"), objc.NSString(js), pureobjc.ID(0))
	})
}

// LoadURL navigates the WKWebView to rawURL (supports http://, https://, gouri://, about:, file://).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		nsURL := objc.NSURL(rawURL)
		if nsURL == 0 {
			w.app.logger.Error("load_url_invalid", "window", w.id, "url", rawURL)
			return
		}
		req := pureobjc.ID(objc.Class("NSURLRequest")).Send(objc.Sel("requestWithURL:"), nsURL)
		wv.Send(objc.Sel("loadRequest:"), req)
	})
}

// LoadHTML loads an inline HTML string into the WKWebView with an optional baseURL.
func (w *Window) LoadHTML(html, baseURL string) error {
	return w.onMainAsync(func(_, wv pureobjc.ID) {
		if wv == 0 {
			return
		}
		var baseNS pureobjc.ID
		if baseURL != "" {
			baseNS = objc.NSURL(baseURL)
		}
		wv.Send(objc.Sel("loadHTMLString:baseURL:"), objc.NSString(html), baseNS)
	})
}

func (w *Window) emitDestroyed() {
	if w == nil || !w.destroyedEmitted.CompareAndSwap(false, true) {
		return
	}
	if w.app != nil {
		if cb := w.app.getOnWindowDestroyed(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_window_destroyed_panic", func() {
				cb(w.id)
			})
		}
		// The DOM event goes to every page with the label; listeners get null and
		// tell windows apart by the target they registered with.
		_ = w.app.emit("tauri://destroyed", nil, map[string]any{"label": w.id}, w.app.windowList(), ipc.EventFilterForNative("tauri://destroyed", w.id))
		w.app.events.RemoveWebview(w.id)
	}
}

// closeRequested runs the close-requested flow shared by the native close
// button and App.CloseWindow (Tauri on_close_requested): the Go
// OnWindowCloseRequested hook may block the close, tauri://close-requested is
// emitted, and an active JS onCloseRequested listener takes over (it calls
// destroy unless preventDefault was used). It reports whether the window may
// close now.
func (w *Window) closeRequested() bool {
	if w.app != nil {
		if cb := w.app.getOnWindowCloseRequested(); cb != nil {
			allow := callBoolCallbackSafe(w.app.Logger(), "on_window_close_requested_panic", true, func() bool {
				return cb(w.id)
			})
			if !allow {
				w.emitEvent("tauri://close-requested", map[string]any{"blocked": true})
				return false
			}
		}
	}
	w.emitEvent("tauri://close-requested", nil)
	return !w.jsCloseListener.Load()
}

// Close removes the WKScriptMessageHandler, closes the NSWindow, and releases Objective-C resources.
func (w *Window) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	nsWin := w.nsWindow
	cv := w.contentView
	wv := w.webView
	ucc := w.ucc
	mh := w.msgHandler
	del := w.winDelegate
	navDel := w.navDelegate
	uiDel := w.uiDelegate
	bgAct := w.bgActivityToken
	w.nsWindow = 0
	w.contentView = 0
	w.webView = 0
	w.ucc = 0
	w.msgHandler = 0
	w.winDelegate = 0
	w.navDelegate = 0
	w.uiDelegate = 0
	w.bgActivityToken = 0
	w.mu.Unlock()

	remaining := w.app.removeWindow(w)

	w.runOnMain(func() {
		cleanupWindowObjects(nsWin, cv, wv, ucc, mh, del, navDel, uiDel, bgAct, true)
	})
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
	return nil
}

func (w *Window) cleanupFromDelegate() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	nsWin := w.nsWindow
	cv := w.contentView
	wv := w.webView
	ucc := w.ucc
	mh := w.msgHandler
	del := w.winDelegate
	navDel := w.navDelegate
	uiDel := w.uiDelegate
	bgAct := w.bgActivityToken
	w.nsWindow = 0
	w.contentView = 0
	w.webView = 0
	w.ucc = 0
	w.msgHandler = 0
	w.winDelegate = 0
	w.navDelegate = 0
	w.uiDelegate = 0
	w.bgActivityToken = 0
	w.mu.Unlock()

	remaining := w.app.removeWindow(w)
	cleanupWindowObjects(nsWin, cv, wv, ucc, mh, del, navDel, uiDel, bgAct, false)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}

func cleanupWindowObjects(nsWin, cv, wv, ucc, mh, del, navDel, uiDel, bgAct pureobjc.ID, closeWindow bool) {
	if bgAct != 0 {
		if procInfoCls := objc.Class("NSProcessInfo"); procInfoCls != 0 {
			procInfo := pureobjc.ID(procInfoCls).Send(objc.Sel("processInfo"))
			if procInfo != 0 && objc.RespondsToSelector(procInfo, objc.Sel("endActivity:")) {
				procInfo.Send(objc.Sel("endActivity:"), bgAct)
			}
		}
		objc.Release(bgAct)
	}
	if ucc != 0 {
		ucc.Send(objc.Sel("removeScriptMessageHandlerForName:"), objc.NSString(gouriMessageHandlerName))
	}
	if mh != 0 {
		msgHandlerMu.Lock()
		delete(msgHandlerWindows, mh)
		msgHandlerMu.Unlock()
	}
	if del != 0 {
		winDelegateMu.Lock()
		delete(delegateWindows, del)
		winDelegateMu.Unlock()
	}
	if navDel != 0 {
		navDelegateMu.Lock()
		delete(navDelegateWindows, navDel)
		navDelegateMu.Unlock()
	}
	if uiDel != 0 {
		uiDelegateMu.Lock()
		delete(uiDelegateWindows, uiDel)
		uiDelegateMu.Unlock()
	}
	if nsWin != 0 {
		nonFocusableWindows.Delete(nsWin)
		nsWin.Send(objc.Sel("setDelegate:"), pureobjc.ID(0))
		if closeWindow {
			nsWin.Send(objc.Sel("close"))
		}
		nsWin.Send(objc.Sel("setContentView:"), pureobjc.ID(0))
	}
	if wv != 0 {
		wv.Send(objc.Sel("setNavigationDelegate:"), pureobjc.ID(0))
		wv.Send(objc.Sel("setUIDelegate:"), pureobjc.ID(0))
		unregisterDragView(wv)
		wv.Send(objc.Sel("removeFromSuperview"))
	}
	// A hook can close the window from inside a native call that a caller further up
	// this stack is making with these objects, so release them when it has returned.
	objc.DispatchMainAsync(func() {
		for _, id := range []pureobjc.ID{ucc, mh, del, navDel, uiDel, wv, cv, nsWin} {
			objc.Release(id)
		}
	})
}

func (w *Window) runOnMain(fn func()) {
	if objc.IsMainThread() {
		objc.AutoreleasePool(fn)
		return
	}
	objc.DispatchMainAsync(fn)
}

func (w *Window) extractIPCWindowLabel(raw []byte) string {
	var envelope struct {
		WindowLabel string `json:"windowLabel"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		if trimmed := strings.TrimSpace(envelope.WindowLabel); trimmed != "" {
			return trimmed
		}
	}
	if trimmed := strings.TrimSpace(w.id); trimmed != "" {
		return trimmed
	}
	return core.DefaultWindowLabel
}

func (w *Window) authorizeNativeIPC(raw []byte, origin, pageURL string) (core.InvokeRequest, error) {
	var req core.InvokeRequest
	_ = json.Unmarshal(raw, &req)

	if w.disableIPC {
		return req, fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	// AuthorizeNative rejects remote (non-app) origins unless a capability
	// trusts them explicitly, then applies the capability policy.
	if err := pol.AuthorizeNative(w.id, origin, pageURL, req.Cmd); err != nil {
		return req, fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return req, nil
}

func (w *Window) handleIPCMessage(raw []byte) {
	ctx := ipc.WithWindowLabel(context.Background(), w.extractIPCWindowLabel(raw))
	if w.disableIPC || (w.app != nil && w.app.getIPCPolicy().IsActive()) {
		if req, authErr := w.authorizeNativeIPC(raw, "", ""); authErr != nil {
			if req.ID != "" {
				w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
			}
			return
		}
		ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) handleNativeIPCMessage(raw []byte, origin, pageURL string) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	if req, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		if req.ID != "" {
			w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		}
		return
	}

	ctx := ipc.WithNativeWindowLabel(context.Background(), w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) dispatchIPCMessage(ctx context.Context, raw []byte) {
	ctx = ipc.WithCallerWebview(ctx, w.callerWebview())
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	var respStore *ipc.ResponseStore
	if w.hasIPCResponseScheme && w.app != nil && w.app.ipcResponses != nil &&
		ipc.CanUseIPCResponseScheme(ipc.OriginFromContext(ctx), ipc.PageURLFromContext(ctx)) {
		respStore = w.app.ipcResponses
		ctx = ipc.WithResponseStore(ctx, respStore)
	}

	if w.app != nil && w.app.directInflight != nil && w.app.directInflight.HasActive() {
		var meta struct {
			ID  string `json:"id"`
			Cmd string `json:"cmd"`
		}
		if json.Unmarshal(raw, &meta) == nil && meta.ID != "" && meta.Cmd != "" {
			if inflight, claimed := w.app.directInflight.Claim(w.id, meta.ID, meta.Cmd); claimed {
				if entry, ok := inflight.Wait(ctx); ok {
					evalJS := ipc.FormatResolveEntryJSWithStore(meta.ID, entry, respStore)
					if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
						w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", meta.Cmd, "error", evalErr.Error())
					}
				}
				return
			}
		}
	}

	if directIPC := w.app.getDirectIPC(); directIPC != nil {
		var envelope struct {
			ID      string            `json:"id"`
			Cmd     string            `json:"cmd"`
			Args    json.RawMessage   `json:"args,omitempty"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
			return
		}
		if len(envelope.Headers) > 0 {
			ctx = ipc.WithHeaders(ctx, envelope.Headers)
		}
		resp := directIPC(ctx, core.InvokeRequest{
			ID:   envelope.ID,
			Cmd:  envelope.Cmd,
			Args: envelope.Args,
		})
		evalJS, err := ipc.FormatResolveJSWithStore(resp, respStore)
		if err != nil {
			w.app.logger.Error("ipc_encode_error", "window", w.id, "cmd", envelope.Cmd, "error", err.Error())
			fallback, _ := json.Marshal(core.NewInvokeErrorResponse(envelope.ID, err))
			evalJS = resolveEvalJS(fallback)
		}
		if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
			w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", envelope.Cmd, "error", err.Error())
		}
		return
	}

	if router := w.app.getRouter(); router != nil {
		evalJS, err := router(ctx, raw)
		if err != nil {
			w.app.logger.Error("ipc_router_error", "window", w.id, "error", err.Error())
			if evalJS == "" {
				var req core.InvokeRequest
				if json.Unmarshal(raw, &req) == nil && req.ID != "" {
					if respBytes, mErr := json.Marshal(core.NewInvokeErrorResponse(req.ID, err)); mErr == nil {
						evalJS = resolveEvalJS(respBytes)
					}
				}
			}
		}
		if evalJS != "" {
			evalJS = ipc.MaybeOffloadResolveJS(evalJS, respStore)
			if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
				w.app.logger.Error("ipc_eval_error", "window", w.id, "error", evalErr.Error())
			}
		}
		return
	}

	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
		return
	}

	var resp core.InvokeResponse
	handler := w.app.lookupHandler(req.Cmd)
	if handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, ipc.NormalizeNilSlices(data))
		}
	} else if handledResp, handled := w.app.handleBuiltinWindowCommand(w, req); handled {
		resp = handledResp
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	evalJS, err := ipc.FormatResolveJSWithStore(resp, respStore)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "cmd", req.Cmd, "error", err.Error())
		fallback, _ := json.Marshal(core.NewInvokeErrorResponse(req.ID, err))
		evalJS = resolveEvalJS(fallback)
	}

	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", req.Cmd, "error", err.Error())
	}
}

func (w *Window) authorizeDirectIPC(cmd, origin, pageURL string) error {
	if w.disableIPC {
		return fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	if err := pol.AuthorizeNative(w.id, origin, pageURL, cmd); err != nil {
		return fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return nil
}

func directErrorEntry(errMsg string) ipc.ResponseEntry {
	if errMsg == "" {
		errMsg = "ERR_UNKNOWN: IPC call failed"
	}
	return ipc.ResponseEntry{
		Data:        []byte(errMsg),
		ContentType: "text/plain; charset=utf-8",
		OK:          false,
	}
}

func (w *Window) handleDirectIPCEntry(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if w.app != nil {
				w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	if authErr := w.authorizeDirectIPC(parsed.Cmd, origin, pageURL); authErr != nil {
		if w.app != nil {
			w.app.Logger().Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", parsed.Cmd, "error", authErr.Error())
		}
		return directErrorEntry(authErr.Error())
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return w.app.dispatchDirectIPCEntry(ctx, w, parsed)
}

func (a *App) handleDirectIPCEntry(ctx context.Context, winLabel, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if a != nil && a.logger != nil {
				a.logger.Error("ipc_panic", "window", winLabel, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	label := strings.TrimSpace(winLabel)
	if label == "" {
		label = parsed.WindowLabel
	}
	if label == "" {
		label = core.DefaultWindowLabel
	}
	if pol := a.getIPCPolicy(); pol != nil {
		if err := pol.AuthorizeNative(label, origin, pageURL, parsed.Cmd); err != nil {
			return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
		}
	} else {
		var nilPol *ipc.IPCPolicy
		if err := nilPol.AuthorizeNative(label, origin, pageURL, parsed.Cmd); err != nil {
			return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if winLabel != "" {
		ctx = ipc.WithNativeWindowLabel(ctx, winLabel)
	} else {
		ctx = ipc.WithWindowLabel(ctx, label)
	}
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return a.dispatchDirectIPCEntry(ctx, nil, parsed)
}

func (a *App) dispatchDirectIPCEntry(ctx context.Context, w *Window, parsed ipc.DirectIPCRequest) ipc.ResponseEntry {
	caller := w
	if caller == nil {
		caller, _ = a.WindowByLabel(ipc.NativeWindowLabelFromContext(ctx))
	}
	if caller != nil {
		ctx = ipc.WithCallerWebview(ctx, caller.callerWebview())
	}
	req := core.InvokeRequest{
		ID:   parsed.ID,
		Cmd:  parsed.Cmd,
		Args: parsed.Args,
	}

	if directIPC := a.getDirectIPC(); directIPC != nil {
		resp := directIPC(ctx, req)
		entry, encErr := ipc.EncodeDirectResponseEntry(resp)
		if encErr != nil {
			return directErrorEntry(encErr.Error())
		}
		return entry
	}

	if router := a.getRouter(); router != nil {
		var capture func() (ipc.ResponseEntry, bool)
		ctx, capture = ipc.WithDirectResponseCapture(ctx)
		if a.ipcResponses != nil {
			ctx = ipc.WithResponseStore(ctx, a.ipcResponses)
		}
		winLabel := ipc.WindowLabelFromContext(ctx)
		raw := ipc.BuildRawRequestEnvelope(req.ID, req.Cmd, req.Args, winLabel)
		evalJS, err := router(ctx, raw)
		if entry, captured := capture(); captured {
			return entry
		}
		if err != nil {
			a.logger.Error("ipc_router_error", "window", winLabel, "error", err.Error())
			return directErrorEntry(err.Error())
		}
		if evalJS != "" {
			if entry, ok := ipc.DecodeEvalJSResponse(evalJS, a.ipcResponses); ok {
				return entry
			}
			return directErrorEntry(ipc.ErrCodeInternal + ": unsupported router response on direct IPC")
		}
		return ipc.ResponseEntry{
			Data:        []byte("null"),
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}
	}

	var resp core.InvokeResponse
	if handler := a.lookupHandler(req.Cmd); handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, ipc.NormalizeNilSlices(data))
		}
	} else if w != nil {
		if handledResp, handled := a.handleBuiltinWindowCommand(w, req); handled {
			resp = handledResp
		} else {
			resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
		}
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	entry, encErr := ipc.EncodeDirectResponseEntry(resp)
	if encErr != nil {
		return directErrorEntry(encErr.Error())
	}
	return entry
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	if resp.ID == "" {
		return
	}
	if resp.OK && resp.Data != nil {
		resp.Data = ipc.NormalizeNilSlices(resp.Data)
	}
	respBytes, err := json.Marshal(resp)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "error", err.Error())
		return
	}
	evalJS := resolveEvalJS(respBytes)
	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
	}
}

// tryHandleMainThreadWindowIPC fast-paths window drag/zoom commands synchronously
// on the main thread inside WKScriptMessageHandler while [NSApp currentEvent]
// is still the live mouse-down NSEvent.
func (w *Window) tryHandleMainThreadWindowIPC(raw []byte) bool {
	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return false
	}
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging",
		"plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize", "__gouri_internal_toggle_maximize":
	default:
		return false
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func invokeWithRecover(ctx context.Context, handler core.InvokeHandler, args json.RawMessage) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	return handler(ctx, args)
}

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	delCls, err := ensureWindowDelegateClass()
	if err != nil {
		return nil, err
	}
	navDelCls, err := ensureNavDelegateClass()
	if err != nil {
		return nil, err
	}
	uiDelCls, err := ensureUIDelegateClass()
	if err != nil {
		return nil, err
	}

	wvCls, err := ensureDragWebViewClass()
	if err != nil {
		return nil, err
	}
	nsWinCls, err := ensureNSWindowClass()
	if err != nil {
		return nil, err
	}

	policy := a.getIPCPolicy()
	ipcDisabled := opts.DisableIPC || (policy != nil && !policy.ShouldInjectBridge(opts.Label))

	var mhCls pureobjc.Class
	if !ipcDisabled {
		mhCls, err = ensureMsgHandlerClass()
		if err != nil {
			return nil, err
		}
	}

	cfg := pureobjc.ID(objc.Class("WKWebViewConfiguration")).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	if cfg == 0 {
		return nil, errors.New("create WKWebViewConfiguration failed")
	}
	defer objc.Release(cfg)
	setMediaSel := objc.Sel("setMediaTypesRequiringUserActionForPlayback:")
	if objc.RespondsToSelector(cfg, setMediaSel) {
		// WKAudiovisualMediaTypeNone (0) allows <video>/<audio> playback without user gesture restrictions.
		cfg.Send(setMediaSel, uintptr(0))
	}

	// Attach registered WKURLSchemeHandlers BEFORE WKWebView instantiation.
	a.mu.Lock()
	goSchemes := make(map[string]SchemeHandler, len(a.schemeHandlers))
	for k, v := range a.schemeHandlers {
		goSchemes[k] = v
	}
	objcSchemes := make(map[string]pureobjc.ID, len(a.objcSchemeHandlers))
	for k, v := range a.objcSchemeHandlers {
		objcSchemes[k] = v
	}
	initScripts := ipc.PrependGlobalTauri(a.cfg.App.WithGlobalTauri, a.initScripts)
	defaultUA := a.userAgent
	macPrivateAPI := a.cfg.App.MacOSPrivateApi
	highRefreshRate := a.highRefreshRate
	devtools := a.devMode || isTruthy(os.Getenv("GOURI_DEV")) || strings.TrimSpace(os.Getenv("GOURI_DEV_URL")) != ""
	a.mu.Unlock()

	hasIPCResponseScheme := false
	if _, overridden := objcSchemes["gouri"]; !overridden && a.ipcResponses != nil {
		goSchemes["gouri"] = &ipcResponseSchemeHandler{
			app:   a,
			store: a.ipcResponses,
			next:  goSchemes["gouri"],
		}
		hasIPCResponseScheme = true
	}

	setSchemeSel := objc.Sel("setURLSchemeHandler:forURLScheme:")
	for scheme, handler := range goSchemes {
		if _, overridden := objcSchemes[scheme]; overridden {
			continue
		}
		hID, err := newObjCSchemeHandler(handler)
		if err != nil {
			return nil, fmt.Errorf("scheme handler %q: %w", scheme, err)
		}
		a.mu.Lock()
		a.ownedSchemeIDs = append(a.ownedSchemeIDs, hID)
		a.mu.Unlock()
		cfg.Send(setSchemeSel, hID, objc.NSString(scheme))
	}
	for scheme, hID := range objcSchemes {
		cfg.Send(setSchemeSel, hID, objc.NSString(scheme))
	}

	ucc := cfg.Send(objc.Sel("userContentController"))
	if ucc == 0 {
		return nil, errors.New("WKWebViewConfiguration userContentController is nil")
	}

	var mh pureobjc.ID
	if !ipcDisabled {
		mh = pureobjc.ID(mhCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if mh == 0 {
			return nil, errors.New("alloc GouriScriptMessageHandler failed")
		}
		ucc.Send(objc.Sel("addScriptMessageHandler:name:"), mh, objc.NSString(gouriMessageHandlerName))
	}

	// User init scripts are installed even without IPC; only the bridge depends on it.
	docStart := ipc.DocumentStartScripts(policy, opts.Label, ipcDisabled, buildWindowInitScripts(opts.Label, initScripts), initScripts)
	for _, source := range docStart {
		script := pureobjc.ID(objc.Class("WKUserScript")).Send(objc.Sel("alloc")).Send(
			objc.Sel("initWithSource:injectionTime:forMainFrameOnly:"),
			objc.NSString(source),
			wkUserScriptInjectionTimeAtDocumentStart,
			true,
		)
		if script != 0 {
			ucc.Send(objc.Sel("addUserScript:"), script)
			objc.Release(script)
		}
	}

	styleMask := computeWindowStyleMask(opts)

	rect := objc.NSMakeRect(0, 0, float64(opts.Width), float64(opts.Height))
	nsWin := pureobjc.ID(nsWinCls).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithContentRect:styleMask:backing:defer:"),
		rect,
		styleMask,
		nsBackingStoreBuffered,
		false,
	)
	if nsWin == 0 {
		objc.Release(mh)
		return nil, errors.New("create NSWindow failed")
	}
	// Prevent Cocoa from releasing nsWin on close since Window owns a +1 reference.
	nsWin.Send(objc.Sel("setReleasedWhenClosed:"), false)
	// The window label doubles as the NSWindow identifier so AppKit-side plugins (for
	// example a menu popup aimed at a specific window) can find the window by label.
	if opts.Label != "" {
		nsWin.Send(objc.Sel("setIdentifier:"), objc.NSString(opts.Label))
	}

	containerView := pureobjc.ID(objc.Class("NSView")).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithFrame:"),
		rect,
	)
	if containerView == 0 {
		nsWin.Send(objc.Sel("close"))
		objc.Release(nsWin)
		objc.Release(mh)
		return nil, errors.New("create container NSView failed")
	}
	containerView.Send(objc.Sel("setAutoresizingMask:"), nsViewWidthSizable|nsViewHeightSizable)

	webView := pureobjc.ID(wvCls).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithFrame:configuration:"),
		rect,
		cfg,
	)
	if webView == 0 {
		objc.Release(containerView)
		nsWin.Send(objc.Sel("close"))
		objc.Release(nsWin)
		objc.Release(mh)
		return nil, errors.New("create WKWebView failed")
	}
	webView.Send(objc.Sel("setAutoresizingMask:"), nsViewWidthSizable|nsViewHeightSizable)

	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = strings.TrimSpace(defaultUA)
	}
	if ua != "" {
		uaSel := objc.Sel("setCustomUserAgent:")
		if objc.RespondsToSelector(webView, uaSel) {
			webView.Send(uaSel, objc.NSString(ua))
		}
	}

	if devtools {
		enableWebInspectorOnMain(webView)
	}
	bgPolicy := strings.ToLower(strings.TrimSpace(opts.BackgroundThrottling))
	if bgPolicy == "disabled" && macPrivateAPI {
		disableWebKitBackgroundThrottlingOnMain(webView)
	}
	if highRefreshRate {
		disableWebKit60FPSCapOnMain(webView)
	}
	var bgActivity pureobjc.ID
	if bgPolicy == "disabled" {
		bgActivity = beginNonThrottledActivityOnMain("Window backgroundThrottling=disabled")
	}

	// Retain the actual WKUserContentController owned by the instantiated WKWebView.
	actualUCC := objc.Retain(webView.Send(objc.Sel("configuration")).Send(objc.Sel("userContentController")))

	winDel := pureobjc.ID(delCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	navDel := pureobjc.ID(navDelCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	uiDel := pureobjc.ID(uiDelCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))

	w := &Window{
		id:                   opts.Label,
		app:                  a,
		disableIPC:           ipcDisabled,
		dragDropEnabled:      opts.IsDragDropEnabled(),
		acceptFirstMouse:     opts.AcceptFirstMouse,
		hasIPCResponseScheme: hasIPCResponseScheme,
		transparent:          opts.Transparent,
		nsWindow:         nsWin,
		contentView:      containerView,
		webView:          webView,
		ucc:              actualUCC,
		msgHandler:       mh,
		winDelegate:      winDel,
		navDelegate:      navDel,
		uiDelegate:       uiDel,
		bgActivityToken:  bgActivity,
		lastTheme:        appearanceThemeOnMain(webView),
	}

	// From here on AppKit can call hooks of the application, and those can close w.
	for _, id := range []pureobjc.ID{nsWin, webView, containerView} {
		objc.Retain(id)
		defer objc.Release(id)
	}

	if mh != 0 {
		msgHandlerMu.Lock()
		msgHandlerWindows[mh] = w
		msgHandlerMu.Unlock()
	}

	registerDragView(webView, w)

	if winDel != 0 {
		winDelegateMu.Lock()
		delegateWindows[winDel] = w
		winDelegateMu.Unlock()
		nsWin.Send(objc.Sel("setDelegate:"), winDel)
	}
	if navDel != 0 {
		navDelegateMu.Lock()
		navDelegateWindows[navDel] = w
		navDelegateMu.Unlock()
		webView.Send(objc.Sel("setNavigationDelegate:"), navDel)
	}
	if uiDel != 0 {
		uiDelegateMu.Lock()
		uiDelegateWindows[uiDel] = w
		uiDelegateMu.Unlock()
		webView.Send(objc.Sel("setUIDelegate:"), uiDel)
	}

	containerView.Send(objc.Sel("addSubview:"), webView)
	nsWin.Send(objc.Sel("setContentView:"), containerView)
	w.lastTheme = appearanceThemeOnMain(webView)
	nsWin.Send(objc.Sel("setTitle:"), objc.NSString(opts.Title))
	nsWin.Send(objc.Sel("setMovable:"), true)
	nsWin.Send(objc.Sel("setMovableByWindowBackground:"), false)

	if opts.MinWidth > 0 || opts.MinHeight > 0 {
		nsWin.Send(objc.Sel("setContentMinSize:"), objc.NSMakeSize(float64(opts.MinWidth), float64(opts.MinHeight)))
	}

	titleBarStyle := strings.ToLower(strings.TrimSpace(opts.TitleBarStyle))
	if titleBarStyle == "overlay" || titleBarStyle == "transparent" {
		nsWin.Send(objc.Sel("setTitlebarAppearsTransparent:"), true)
	}
	if opts.HiddenTitle {
		nsWin.Send(objc.Sel("setTitleVisibility:"), nsWindowTitleHidden)
	}

	bgColorID, bgAlpha, hasBGColor := resolveNSBackgroundColorOnMain(opts.BackgroundColor)
	if hasBGColor {
		if r8, g8, b8, a8, ok := core.ParseHexColor(opts.BackgroundColor); ok {
			w.hasCustomBG = true
			w.bgColor = [4]float64{float64(r8) / 255.0, float64(g8) / 255.0, float64(b8) / 255.0, float64(a8) / 255.0}
		}
	}
	if opts.Transparent {
		nsWin.Send(objc.Sel("setOpaque:"), false)
		if hasBGColor && bgColorID != 0 {
			// Non-opaque window with an explicit solid or translucent backdrop color
			// (e.g. dark backdrop behind transparent WKWebView + Below-Z child views).
			nsWin.Send(objc.Sel("setBackgroundColor:"), bgColorID)
		} else if nsColorCls := objc.Class("NSColor"); nsColorCls != 0 {
			clearColor := pureobjc.ID(nsColorCls).Send(objc.Sel("clearColor"))
			if clearColor != 0 {
				nsWin.Send(objc.Sel("setBackgroundColor:"), clearColor)
			}
		}
		if nsNumberCls := objc.Class("NSNumber"); nsNumberCls != 0 {
			noNum := pureobjc.ID(nsNumberCls).Send(objc.Sel("numberWithBool:"), false)
			if noNum != 0 {
				webView.Send(objc.Sel("setValue:forKey:"), noNum, objc.NSString("drawsBackground"))
			}
		}
	} else if hasBGColor && bgColorID != 0 {
		if bgAlpha < 255 {
			nsWin.Send(objc.Sel("setOpaque:"), false)
		}
		nsWin.Send(objc.Sel("setBackgroundColor:"), bgColorID)
	}

	if opts.Shadow != nil {
		nsWin.Send(objc.Sel("setHasShadow:"), *opts.Shadow)
	}
	if opts.AlwaysOnTop {
		nsWin.Send(objc.Sel("setLevel:"), nsFloatingWindowLevel)
	}
	for _, flag := range createBehaviourFlags(opts) {
		w.setBehaviourFlagOnMain(nsWin, flag.name, flag.value)
	}
	if !opts.IsMaximizable() {
		w.notMaximizable = true
		if zoomBtn := nsWin.Send(objc.Sel("standardWindowButton:"), uintptr(2)); zoomBtn != 0 {
			zoomBtn.Send(objc.Sel("setEnabled:"), false)
		}
	}
	if opts.Theme != "" {
		setWindowThemeOnMain(nsWin, strings.ToLower(strings.TrimSpace(opts.Theme)))
	}
	if opts.TrafficLightPosition != nil {
		pos := objc.NSMakePoint(opts.TrafficLightPosition.X, opts.TrafficLightPosition.Y)
		w.trafficLightPos = &pos
		applyTrafficLightPositionOnMain(nsWin, pos)
	}
	if strings.TrimSpace(opts.Vibrancy) != "" {
		if vevCls := objc.Class("NSVisualEffectView"); vevCls != 0 {
			vev := pureobjc.ID(vevCls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithFrame:"), rect)
			if vev != 0 {
				vev.Send(objc.Sel("setAutoresizingMask:"), nsViewWidthSizable|nsViewHeightSizable)
				// NSVisualEffectBlendingModeBehindWindow = 0, NSVisualEffectStateFollowsWindowActiveState = 0
				vev.Send(objc.Sel("setBlendingMode:"), uintptr(0))
				containerView.Send(objc.Sel("addSubview:positioned:relativeTo:"), vev, ^uintptr(0), webView) // NSWindowBelow (-1)
				objc.Release(vev)
			}
		}
	}

	if pos, ok := opts.Position(); ok {
		setLogicalPositionOnMain(nsWin, pos.X, pos.Y)
	} else {
		nsWin.Send(objc.Sel("center"))
	}

	if w.isClosed() { // showing it would bring it back
		return nil, ErrWindowClosed
	}
	if opts.IsVisible() {
		if a.smokeTest {
			// In smoke-test mode, avoid stealing focus while keeping the window in the window list
			// so WebKit executes JavaScript immediately.
			nsWin.Send(objc.Sel("orderBack:"), pureobjc.ID(0))
		} else if opts.IsFocused() {
			nsWin.Send(objc.Sel("makeKeyAndOrderFront:"), pureobjc.ID(0))
		} else {
			nsWin.Send(objc.Sel("orderFront:"), pureobjc.ID(0))
		}
		w.reapplyTrafficLightPositionOnMain()
		if opts.Fullscreen && !w.isClosed() {
			w.setFullscreenOnMain(nsWin, true)
		}
	}
	if opts.Maximized && !opts.Fullscreen && !w.isClosed() && !objc.SendBool(nsWin, objc.Sel("isZoomed")) {
		nsWin.Send(objc.Sel("zoom:"), pureobjc.ID(0))
	}
	if w.isClosed() {
		return nil, ErrWindowClosed
	}

	return w, nil
}

func resolveNSBackgroundColorOnMain(raw string) (pureobjc.ID, uint8, bool) {
	if strings.TrimSpace(raw) == "" {
		return 0, 0, false
	}
	r, g, b, a, ok := core.ParseHexColor(raw)
	if !ok {
		return 0, 0, false
	}
	color := objc.NSColorSRGB(float64(r)/255.0, float64(g)/255.0, float64(b)/255.0, float64(a)/255.0)
	if color == 0 {
		return 0, 0, false
	}
	return color, a, true
}

const nsActivityUserInitiatedAllowingIdleSystemSleep = uintptr(0x00FFFFFF)

func beginNonThrottledActivityOnMain(reason string) pureobjc.ID {
	procInfoCls := objc.Class("NSProcessInfo")
	if procInfoCls == 0 {
		return 0
	}
	procInfo := pureobjc.ID(procInfoCls).Send(objc.Sel("processInfo"))
	sel := objc.Sel("beginActivityWithOptions:reason:")
	if procInfo == 0 || !objc.RespondsToSelector(procInfo, sel) {
		return 0
	}
	token := procInfo.Send(sel, nsActivityUserInitiatedAllowingIdleSystemSleep, objc.NSString(reason))
	if token == 0 {
		return 0
	}
	return objc.Retain(token)
}

func disableWebKitBackgroundThrottlingOnMain(webView pureobjc.ID) {
	prefs := webView.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	if prefs == 0 {
		return
	}
	for _, selName := range []string{
		"_setPageVisibilityBasedProcessSuppressionEnabled:",
		"_setHiddenPageDOMTimerThrottlingEnabled:",
		"_setHiddenPageDOMTimerThrottlingAutoIncreases:",
	} {
		sel := objc.Sel(selName)
		if objc.RespondsToSelector(prefs, sel) {
			prefs.Send(sel, false)
		}
	}
}

func disableWebKit60FPSCapOnMain(webView pureobjc.ID) {
	prefs := webView.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	prefsCls := objc.Class("WKPreferences")
	if prefs == 0 || prefsCls == 0 {
		return
	}
	featuresSel := objc.Sel("_features")
	setEnabledSel := objc.Sel("_setEnabled:forFeature:")
	if !objc.RespondsToSelector(pureobjc.ID(prefsCls), featuresSel) || !objc.RespondsToSelector(prefs, setEnabledSel) {
		return
	}
	features := pureobjc.ID(prefsCls).Send(featuresSel)
	if features == 0 {
		return
	}
	count := objc.SendUintptr(features, objc.Sel("count"))
	objAtSel := objc.Sel("objectAtIndex:")
	keySel := objc.Sel("key")
	for i := uintptr(0); i < count; i++ {
		feat := features.Send(objAtSel, i)
		if feat == 0 || !objc.RespondsToSelector(feat, keySel) {
			continue
		}
		if objc.GoString(feat.Send(keySel)) == "PreferPageRenderingUpdatesNear60FPSEnabled" {
			prefs.Send(setEnabledSel, false, feat)
			return
		}
	}
}

// enableWebInspectorOnMain turns on the Web Inspector in development, as Tauri
// does for debug builds (wry: setInspectable: on macOS 13.3+ for Safari's remote
// inspector, plus the developerExtrasEnabled preference for "Inspect Element").
func enableWebInspectorOnMain(webView pureobjc.ID) {
	if sel := objc.Sel("setInspectable:"); objc.RespondsToSelector(webView, sel) {
		webView.Send(sel, true)
	}
	prefs := webView.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	if prefs != 0 {
		yes := pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithBool:"), true)
		prefs.Send(objc.Sel("setValue:forKey:"), yes, objc.NSString("developerExtrasEnabled"))
	}
}

func computeWindowStyleMask(opts core.WindowOptions) uintptr {
	var styleMask uintptr
	if opts.HasDecorations() {
		styleMask = nsWindowStyleMaskTitled | nsWindowStyleMaskClosable
	}
	// Undecorated windows keep Miniaturizable (as tao does) so minimize() still
	// works; AppKit ignores miniaturize: on windows without it.
	if opts.IsMinimizable() {
		styleMask |= nsWindowStyleMaskMiniaturizable
	}
	if opts.Resizable {
		styleMask |= nsWindowStyleMaskResizable
	}
	if strings.EqualFold(strings.TrimSpace(opts.TitleBarStyle), "overlay") {
		styleMask |= nsWindowStyleMaskFullSizeContentView
	}
	if !opts.IsClosable() {
		styleMask &^= nsWindowStyleMaskClosable
	}
	return styleMask
}

var (
	nsWindowClsOnce sync.Once
	nsWindowCls     pureobjc.Class
	nsWindowClsErr  error
)

// ensureNSWindowClass registers GouriWindow, an NSWindow subclass that can become
// key and main even without a title bar. Plain NSWindow returns NO from
// canBecomeKeyWindow for borderless windows, so undecorated (custom title bar)
// windows would never receive keyboard input. Mirrors tao's TaoWindow.
// Like tao, both return false for a window made unfocusable with
// setFocusable(false). The overrides never message super, so they are safe on
// isa-swizzled (KVO) instances.
func ensureNSWindowClass() (pureobjc.Class, error) {
	nsWindowClsOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			nsWindowClsErr = err
			return
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWindow",
			pureobjc.GetClass("NSWindow"),
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("canBecomeKeyWindow"),
					Fn: func(self pureobjc.ID, _ pureobjc.SEL) bool {
						return windowFocusable(self)
					},
				},
				{
					Cmd: objc.Sel("canBecomeMainWindow"),
					Fn: func(self pureobjc.ID, _ pureobjc.SEL) bool {
						return windowFocusable(self)
					},
				},
			},
		)
		if err != nil {
			nsWindowClsErr = fmt.Errorf("register GouriWindow: %w", err)
			return
		}
		nsWindowCls = cls
	})
	return nsWindowCls, nsWindowClsErr
}

func ensureMsgHandlerClass() (pureobjc.Class, error) {
	msgHandlerOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			msgHandlerErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("WKScriptMessageHandler"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriScriptMessageHandler",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("userContentController:didReceiveScriptMessage:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _ucc pureobjc.ID, message pureobjc.ID) {
						objc.AutoreleasePool(func() {
							msgHandlerMu.RLock()
							win := msgHandlerWindows[self]
							msgHandlerMu.RUnlock()
							if win == nil || message == 0 || win.disableIPC {
								return
							}

							raw := extractScriptMessageBody(message)
							if len(raw) == 0 {
								return
							}
							origin, pageURL := extractScriptMessageCallerInfo(message)
							if req, authErr := win.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
								if win.app != nil {
									win.app.Logger().Warn("ipc_permission_denied", "window", win.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
								}
								if req.ID != "" {
									win.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
								}
								return
							}
							if win.tryHandleMainThreadWindowIPC(raw) {
								return
							}
							go win.handleNativeIPCMessage(raw, origin, pageURL)
						})
					},
				},
			},
		)
		if err != nil {
			msgHandlerErr = fmt.Errorf("register GouriScriptMessageHandler: %w", err)
			return
		}
		msgHandlerCls = cls
	})
	return msgHandlerCls, msgHandlerErr
}

func extractScriptMessageBody(message pureobjc.ID) []byte {
	body := message.Send(objc.Sel("body"))
	return extractScriptMessageBodyValue(body)
}

func extractScriptMessageBodyValue(body pureobjc.ID) []byte {
	if body == 0 {
		return nil
	}
	if objc.IsKindOfClass(body, objc.Class("NSString")) {
		return []byte(objc.GoString(body))
	}
	jsonCls := pureobjc.ID(objc.Class("NSJSONSerialization"))
	isValidSel := objc.Sel("isValidJSONObject:")
	if objc.RespondsToSelector(jsonCls, isValidSel) && objc.SendBoolWithID(jsonCls, isValidSel, body) {
		data := jsonCls.Send(objc.Sel("dataWithJSONObject:options:error:"), body, uintptr(0), pureobjc.ID(0))
		if data != 0 {
			return objc.GoBytes(data)
		}
	}
	return nil
}

func fullscreenDelegateWindow(self pureobjc.ID) (*Window, pureobjc.ID) {
	winDelegateMu.RLock()
	win := delegateWindows[self]
	winDelegateMu.RUnlock()
	if win == nil {
		return nil, 0
	}
	nsWin, _, ok := win.liveHandlesOnMain()
	if !ok {
		return nil, 0
	}
	return win, nsWin
}

func ensureWindowDelegateClass() (pureobjc.Class, error) {
	winDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			winDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("NSWindowDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWindowDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("windowShouldClose:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) bool {
						allow := true
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							allow = win.closeRequested()
						})
						return allow
					},
				},
				{
					Cmd: objc.Sel("windowWillClose:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.cleanupFromDelegate()
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidBecomeKey:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.reapplyTrafficLightPositionOnMain()
								win.emitNativeEvent("tauri://focus", nil, true)
								if win.app != nil {
									if cb := win.app.getOnWindowFocusChanged(); cb != nil {
										callVoidCallbackSafe(win.app.Logger(), "on_window_focus_changed_panic", func() {
											cb(win.id, true)
										})
									}
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidResignKey:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.emitNativeEvent("tauri://blur", nil, false)
								if win.app != nil {
									if cb := win.app.getOnWindowFocusChanged(); cb != nil {
										callVoidCallbackSafe(win.app.Logger(), "on_window_focus_changed_panic", func() {
											cb(win.id, false)
										})
									}
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidResize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							win.reapplyTrafficLightPositionOnMain()
							width, height := win.InnerSize()
							win.emitEvent("tauri://resize", map[string]int{
								"width":  width,
								"height": height,
							})
							if win.app != nil {
								if cb := win.app.getOnWindowResized(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
										cb(win.id, width, height)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowWillStartLiveResize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil && win.app != nil {
								if cb := win.app.getOnWindowLiveResize(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_live_resize_panic", func() {
										cb(win.id, true)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidEndLiveResize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							win.reapplyTrafficLightPositionOnMain()
							if win.app != nil {
								if cb := win.app.getOnWindowLiveResize(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_live_resize_panic", func() {
										cb(win.id, false)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidDeminiaturize:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win != nil {
								win.reapplyTrafficLightPositionOnMain()
							}
						})
					},
				},
				{
					// Moving to a display with a different scale factor (tao
					// windowDidChangeBackingProperties: -> ScaleFactorChanged).
					Cmd: objc.Sel("windowDidChangeBackingProperties:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							nsWin, _, ok := win.liveHandlesOnMain()
							if !ok {
								return
							}
							scale := windowScaleOnMain(nsWin)
							if notification != 0 {
								if info := notification.Send(objc.Sel("userInfo")); info != 0 {
									if old := info.Send(objc.Sel("objectForKey:"), objc.NSString("NSBackingPropertyOldScaleFactorKey")); old != 0 {
										if objc.SendFloat64(old, objc.Sel("doubleValue")) == scale {
											return // color space change only
										}
									}
								}
							}
							width, height := windowContentSizeOnMain(nsWin)
							win.emitEvent("tauri://scale-change", map[string]any{
								"scaleFactor": scale,
								"size":        map[string]int{"width": width, "height": height},
							})
							if win.app != nil {
								if cb := win.app.getOnWindowDPIChanged(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_dpi_changed_panic", func() {
										cb(win.id, scale)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidMove:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							winDelegateMu.RLock()
							win := delegateWindows[self]
							winDelegateMu.RUnlock()
							if win == nil {
								return
							}
							// Tauri's Moved event carries the outer (frame) position.
							x, y := win.OuterPosition()
							win.emitEvent("tauri://move", map[string]int{
								"x": x,
								"y": y,
							})
						})
					},
				},
				{
					Cmd: objc.Sel("windowWillEnterFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						if win, _ := fullscreenDelegateWindow(self); win != nil {
							win.fullscreenTransitionOnMain()
						}
					},
				},
				{
					Cmd: objc.Sel("windowWillExitFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						if win, _ := fullscreenDelegateWindow(self); win != nil {
							win.fullscreenTransitionOnMain()
						}
					},
				},
				{
					Cmd: objc.Sel("windowDidFailToEnterFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _window pureobjc.ID) {
						objc.AutoreleasePool(func() {
							if win, nsWin := fullscreenDelegateWindow(self); win != nil {
								win.fullscreenSettledOnMain(nsWin, true)
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidFailToExitFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _window pureobjc.ID) {
						objc.AutoreleasePool(func() {
							if win, nsWin := fullscreenDelegateWindow(self); win != nil {
								win.fullscreenSettledOnMain(nsWin, false)
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidEnterFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							win, nsWin := fullscreenDelegateWindow(self)
							if win == nil {
								return
							}
							win.fullscreenSettledOnMain(nsWin, false)
							width, height := win.InnerSize()
							win.emitEvent("tauri://resize", map[string]int{
								"width":  width,
								"height": height,
							})
							if win.app != nil {
								if cb := win.app.getOnWindowResized(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
										cb(win.id, width, height)
									})
								}
							}
						})
					},
				},
				{
					Cmd: objc.Sel("windowDidExitFullScreen:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _notification pureobjc.ID) {
						objc.AutoreleasePool(func() {
							win, nsWin := fullscreenDelegateWindow(self)
							if win == nil {
								return
							}
							win.fullscreenSettledOnMain(nsWin, true)
							win.reapplyTrafficLightPositionOnMain()
							width, height := win.InnerSize()
							win.emitEvent("tauri://resize", map[string]int{
								"width":  width,
								"height": height,
							})
							if win.app != nil {
								if cb := win.app.getOnWindowResized(); cb != nil {
									callVoidCallbackSafe(win.app.Logger(), "on_window_resized_panic", func() {
										cb(win.id, width, height)
									})
								}
							}
						})
					},
				},
			},
		)
		if err != nil {
			winDelegateErr = fmt.Errorf("register GouriWindowDelegate: %w", err)
			return
		}
		winDelegateCls = cls
	})
	return winDelegateCls, winDelegateErr
}
