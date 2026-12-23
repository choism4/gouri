//go:build darwin && !ios

package darwin

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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

	nsWindowAbove = uintptr(1) // NSWindowOrderingMode

	nsWindowTitleVisible = uintptr(0)
	nsWindowTitleHidden  = uintptr(1)

	nsWindowCloseButton       = uintptr(0)
	nsWindowMiniaturizeButton = uintptr(1)
	nsWindowZoomButton        = uintptr(2)

	nsViewWidthSizable  = uintptr(1 << 1)
	nsViewHeightSizable = uintptr(1 << 4)
)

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

const (
	nsNormalWindowLevel   = uintptr(0)
	nsFloatingWindowLevel = uintptr(3)
)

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

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	var parent *Window
	if opts.Parent != "" {
		var ok bool
		if parent, ok = a.WindowByLabel(opts.Parent); !ok {
			return nil, fmt.Errorf("darwin: parent of window %q: window not found", opts.Label)
		}
	}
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
	if opts.MaxWidth != nil || opts.MaxHeight != nil {
		limit := objc.NSMakeSize(math.MaxFloat64, math.MaxFloat64)
		if opts.MaxWidth != nil {
			limit.Width = *opts.MaxWidth
		}
		if opts.MaxHeight != nil {
			limit.Height = *opts.MaxHeight
		}
		nsWin.Send(objc.Sel("setContentMaxSize:"), limit)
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
	if parent != nil {
		// Can bring the window on screen, so contentProtected is applied before.
		parent.nsWindow.Send(objc.Sel("addChildWindow:ordered:"), nsWin, nsWindowAbove)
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
