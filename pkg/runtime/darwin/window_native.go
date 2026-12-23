//go:build darwin && !ios

package darwin

import (
	"fmt"
	"math"
	"strings"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	taomacos "github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/pkg/core"
)

const (
	nsWindowStyleMaskTitled = uintptr(1 << 0)
	nsBackingStoreBuffered  = uintptr(2)

	nsViewWidthSizable  = uintptr(1 << 1)
	nsViewHeightSizable = uintptr(1 << 4)
)

// toPhysical converts a logical (point) value to physical pixels like dpi's
// LogicalUnit::to_physical (round half away from zero).
func toPhysical(v, scale float64) int {
	return int(math.Round(v * scale))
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

// taoTheme maps a theme name. Everything but "dark" and "light" is the system's theme, nil.
func taoTheme(name string) *tao.Theme {
	var theme tao.Theme
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "dark":
		theme = tao.ThemeDark
	case "light":
		theme = tao.ThemeLight
	default:
		return nil
	}
	return &theme
}

// titleBarStyle says what a title bar style means for the window, as WindowBuilderWrapper
// of tauri-runtime-wry 2.12.5 does. A visible title bar has the content below it as well,
// which keeps the developer tools from pushing the page out of the window.
func titleBarStyle(style string) (transparent, fullsizeContentView, ok bool) {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "", "visible":
		return false, true, true
	case "transparent":
		return true, false, true
	case "overlay":
		return true, true, true
	}
	return false, true, false
}

func logicalUnit(v int) dpi.PixelUnit {
	if v <= 0 {
		return nil
	}
	return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: float64(v)}}
}

// windowAttributes translates the options of a window as WindowBuilderWrapper::with_config
// and create_window of tauri-runtime-wry 2.12.5 do.
func windowAttributes(opts core.WindowOptions) (tao.WindowAttributes, taomacos.PlatformSpecificWindowBuilderAttributes) {
	attrs := tao.DefaultWindowAttributes()
	attrs.Title = opts.Title
	attrs.InnerSize = dpi.LogicalSize{Width: float64(opts.Width), Height: float64(opts.Height)}
	attrs.InnerSizeConstraints.MinWidth = logicalUnit(opts.MinWidth)
	attrs.InnerSizeConstraints.MinHeight = logicalUnit(opts.MinHeight)
	attrs.Visible = opts.IsVisible()
	attrs.Resizable = opts.Resizable
	attrs.Decorations = opts.HasDecorations()
	attrs.AlwaysOnTop = opts.AlwaysOnTop
	attrs.Maximizable = opts.IsMaximizable()
	attrs.Minimizable = opts.IsMinimizable()
	attrs.Transparent = opts.Transparent
	attrs.PreferredTheme = taoTheme(opts.Theme)
	if opts.Fullscreen {
		attrs.Fullscreen = &tao.Fullscreen{}
	}
	if r, g, b, a, ok := core.ParseHexColor(opts.BackgroundColor); ok {
		attrs.BackgroundColor = &tao.RGBA{R: r, G: g, B: b, A: a}
	}

	platform := taomacos.DefaultPlatformSpecificWindowBuilderAttributes()
	platform.TitlebarTransparent, platform.FullsizeContentView, _ = titleBarStyle(opts.TitleBarStyle)
	platform.TitleHidden = opts.HiddenTitle
	platform.HasShadow = opts.HasShadow()
	// Without a tabbing identifier, which has no option, tauri-runtime-wry turns tabs off.
	platform.AutomaticTabbing = false
	if p := opts.TrafficLightPosition; p != nil {
		platform.TrafficLightInset = dpi.LogicalPosition{X: p.X, Y: p.Y}
	}
	return attrs, platform
}

// centerPosition is calculate_window_center_position of tauri-runtime-wry 2.12.5: the
// middle of the primary monitor's work area.
func centerPosition(size dpi.Size, area core.MonitorInfo) dpi.LogicalPosition {
	window, err := size.ToPhysicalU32(area.ScaleFactor)
	if err != nil {
		return dpi.LogicalPosition{}
	}
	x := (area.WorkArea.Size.Width-int(window.Width))/2 + area.WorkArea.Position.X
	y := (area.WorkArea.Size.Height-int(window.Height))/2 + area.WorkArea.Position.Y
	return dpi.LogicalPosition{X: float64(x) / area.ScaleFactor, Y: float64(y) / area.ScaleFactor}
}

// createWindowOnMain makes the native window, complete with everything the options ask for,
// and then the web view in it.
func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	policy := a.getIPCPolicy()
	w := &Window{
		id:               opts.Label,
		app:              a,
		disableIPC:       opts.DisableIPC || (policy != nil && !policy.ShouldInjectBridge(opts.Label)),
		dragDropEnabled:  opts.IsDragDropEnabled(),
		acceptFirstMouse: opts.AcceptFirstMouse,
		creating:         true,
	}
	if p := opts.TrafficLightPosition; p != nil {
		var pos dpi.Position = dpi.LogicalPosition{X: p.X, Y: p.Y}
		w.trafficLightPos = &pos
	}

	attrs, platform := windowAttributes(opts)
	if opts.Center {
		attrs.Position = centerPosition(attrs.InnerSize, monitorInfoOnMain(taomacos.PrimaryMonitor()))
	}
	if a.smokeTest {
		attrs.Visible = false // shown below, behind other windows
	}
	if err := newTaoWindowOnMain(w, attrs, platform); err != nil {
		return nil, fmt.Errorf("create NSWindow: %w", err)
	}
	nsWin := w.nsWindow

	// From here on AppKit can call hooks of the application, and those can close w.
	objc.Retain(nsWin)
	defer objc.Release(nsWin)

	if attrs.Position != nil && attrs.Fullscreen == nil {
		// At creation the position is that of the content, below the title bar.
		w.tao.SetOuterPosition(attrs.Position)
	}
	// The window label doubles as the NSWindow identifier so AppKit-side plugins (for
	// example a menu popup aimed at a specific window) can find the window by label.
	if opts.Label != "" {
		nsWin.Send(objc.Sel("setIdentifier:"), objc.NSString(opts.Label))
	}
	if err := w.watchLiveResizeOnMain(); err != nil {
		w.abortOnMain()
		return nil, err
	}

	err := w.createWebViewOnMain(opts)
	if err == nil && !w.isClosed() {
		w.addVibrancyOnMain(opts)
		w.reapplyTrafficLightsOnMain()
		if a.smokeTest && opts.IsVisible() {
			// In smoke-test mode, avoid stealing focus while keeping the window in the window list
			// so WebKit executes JavaScript immediately.
			nsWin.Send(objc.Sel("orderBack:"), pureobjc.ID(0))
		}
	}
	w.creating = false
	if w.isClosed() {
		w.closeWebViewOnMain() // left to us by the hook that closed the window
		return nil, ErrWindowClosed
	}
	if err != nil {
		w.abortOnMain()
		return nil, err
	}
	return w, nil
}

// addVibrancyOnMain puts an effect view behind the web view.
func (w *Window) addVibrancyOnMain(opts core.WindowOptions) {
	if strings.TrimSpace(opts.Vibrancy) == "" {
		return
	}
	vevCls := objc.Class("NSVisualEffectView")
	if vevCls == 0 {
		return
	}
	bounds := objc.SendRect(w.contentView, objc.Sel("bounds"))
	vev := pureobjc.ID(vevCls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithFrame:"), bounds)
	if vev == 0 {
		return
	}
	vev.Send(objc.Sel("setAutoresizingMask:"), nsViewWidthSizable|nsViewHeightSizable)
	// NSVisualEffectBlendingModeBehindWindow = 0, NSVisualEffectStateFollowsWindowActiveState = 0
	vev.Send(objc.Sel("setBlendingMode:"), uintptr(0))
	w.contentView.Send(objc.Sel("addSubview:positioned:relativeTo:"), vev, ^uintptr(0), w.webView) // NSWindowBelow (-1)
	objc.Release(vev)
}
