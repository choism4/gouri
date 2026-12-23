package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// WindowPluginName is the identifier of the built-in window plugin.
	WindowPluginName = "window"
	// CmdWindowExists checks whether a window with the given label exists.
	CmdWindowExists = "plugin:window|exists"
	// CmdWindowList returns all open window labels.
	CmdWindowList = "plugin:window|list"
	// CmdWindowGetAllWindows is a Tauri-compat alias for CmdWindowList.
	CmdWindowGetAllWindows = "plugin:window|get_all_windows"
	// CmdWindowCreate dynamically creates a new window.
	CmdWindowCreate = "plugin:window|create"
	// CmdWindowSetTitle sets the title of the window matching label.
	CmdWindowSetTitle = "plugin:window|set_title"
	// CmdWindowTitle returns the native title of the window matching label.
	CmdWindowTitle = "plugin:window|title"
	// CmdWindowCursorPosition returns the pointer position in physical screen
	// pixels, top-left origin of the primary display (tao cursor_position).
	CmdWindowCursorPosition = "plugin:window|cursor_position"
	// CmdWindowShow shows the window matching label.
	CmdWindowShow = "plugin:window|show"
	// CmdWindowHide hides the window matching label.
	CmdWindowHide = "plugin:window|hide"
	// CmdWindowSetFocus focuses and brings to front the window matching label.
	CmdWindowSetFocus = "plugin:window|set_focus"
	// CmdWindowIsVisible reports whether the window matching label is visible.
	CmdWindowIsVisible = "plugin:window|is_visible"
	// CmdWindowSetSize resizes the window matching label.
	CmdWindowSetSize = "plugin:window|set_size"
	// CmdWindowSetPosition moves the window matching label.
	CmdWindowSetPosition = "plugin:window|set_position"
	// CmdWindowClose closes the window matching label.
	CmdWindowClose = "plugin:window|close"
	// CmdWindowDestroy force-closes the window matching label, bypassing close-requested guards.
	CmdWindowDestroy = "plugin:window|destroy"
	// CmdWindowSetCloseListener registers or clears JS onCloseRequested intercept tracking for label.
	CmdWindowSetCloseListener = "plugin:window|set_close_listener"
	// CmdWindowStartDragging initiates native dragging for the window matching label.
	CmdWindowStartDragging = "plugin:window|start_dragging"
	// CmdWindowToggleMaximize toggles maximize/zoom for the window matching label.
	CmdWindowToggleMaximize = "plugin:window|toggle_maximize"
	// CmdWindowInternalToggleMaximize is the command Tauri's drag-region script
	// sends on double click (granted by core:window:default, unlike
	// toggle_maximize).
	CmdWindowInternalToggleMaximize = "plugin:window|internal_toggle_maximize"
	// CmdWindowEmitTo emits an event to a specific target window (or all windows).
	CmdWindowEmitTo = "plugin:window|emit_to"
	// CmdWindowMinimize minimizes the window matching label.
	CmdWindowMinimize = "plugin:window|minimize"
	// CmdWindowUnminimize restores a minimized window matching label.
	CmdWindowUnminimize = "plugin:window|unminimize"
	// CmdWindowMaximize maximizes the window matching label.
	CmdWindowMaximize = "plugin:window|maximize"
	// CmdWindowUnmaximize unmaximizes the window matching label.
	CmdWindowUnmaximize = "plugin:window|unmaximize"
	// CmdWindowIsMaximized reports whether the window matching label is maximized.
	CmdWindowIsMaximized = "plugin:window|is_maximized"
	// CmdWindowIsMinimized reports whether the window matching label is minimized.
	CmdWindowIsMinimized = "plugin:window|is_minimized"
	// CmdWindowIsFullscreen reports whether the window matching label is fullscreen.
	CmdWindowIsFullscreen = "plugin:window|is_fullscreen"
	// CmdWindowSetFullscreen toggles fullscreen mode for the window matching label.
	CmdWindowSetFullscreen = "plugin:window|set_fullscreen"
	// CmdWindowIsFocused reports whether the window matching label is focused.
	CmdWindowIsFocused = "plugin:window|is_focused"
	// CmdWindowInnerSize returns the inner content size of the window matching label.
	CmdWindowInnerSize = "plugin:window|inner_size"
	// CmdWindowOuterSize returns the outer frame size of the window matching label.
	CmdWindowOuterSize = "plugin:window|outer_size"
	// CmdWindowInnerPosition returns the inner content origin of the window matching label.
	CmdWindowInnerPosition = "plugin:window|inner_position"
	// CmdWindowOuterPosition returns the outer frame origin of the window matching label.
	CmdWindowOuterPosition = "plugin:window|outer_position"
	// CmdWindowScaleFactor returns the display scale factor of the window matching label.
	CmdWindowScaleFactor = "plugin:window|scale_factor"
	// CmdWindowCenter centers the window matching label on screen.
	CmdWindowCenter = "plugin:window|center"
	// CmdWindowSetResizable sets whether the window matching label can be resized.
	CmdWindowSetResizable = "plugin:window|set_resizable"
	// CmdWindowSetMinSize sets the minimum content size of the window matching label.
	CmdWindowSetMinSize = "plugin:window|set_min_size"
	// CmdWindowSetTheme sets the native appearance theme ("dark", "light", or system default) of the window matching label.
	CmdWindowSetTheme = "plugin:window|set_theme"
	// CmdWindowTheme returns the effective appearance theme ("dark" or "light") of the window matching label.
	CmdWindowTheme = "plugin:window|theme"
	// CmdWindowSetAlwaysOnTop sets whether the window matching label stays above other windows.
	CmdWindowSetAlwaysOnTop = "plugin:window|set_always_on_top"
	// CmdWindowSetDecorations enables or disables native title bar and window chrome for the window matching label.
	CmdWindowSetDecorations = "plugin:window|set_decorations"
	// CmdWindowCurrentMonitor returns the display monitor containing the window matching label.
	CmdWindowCurrentMonitor = "plugin:window|current_monitor"
	// CmdWindowPrimaryMonitor returns the system's primary display monitor.
	CmdWindowPrimaryMonitor = "plugin:window|primary_monitor"
	// CmdWindowAvailableMonitors returns all connected display monitors.
	CmdWindowAvailableMonitors = "plugin:window|available_monitors"
	// CmdWindowMonitorFromPoint returns the display monitor containing physical coordinates (x, y).
	CmdWindowMonitorFromPoint = "plugin:window|monitor_from_point"
	// CmdWebviewSetZoom sets the webview page zoom scale factor for the window matching label.
	CmdWebviewSetZoom = "plugin:webview|set_webview_zoom"
)

// WindowController abstracts multi-window lookup and lifecycle control for WindowPlugin.
// *darwin.App implements this interface directly.
type WindowController interface {
	WindowExists(label string) bool
	SetWindowTitle(label, title string) error
	ShowWindow(label string) error
	HideWindow(label string) error
	CloseWindow(label string) error
}

// WindowDragController is an optional extension of WindowController for native
// window dragging and maximize/zoom toggling. *darwin.App implements this interface.
type WindowDragController interface {
	StartDragging(label string) error
	ToggleMaximize(label string) error
}

// WindowListController is an optional extension of WindowController for listing
// all open window labels. *darwin.App implements this interface.
type WindowListController interface {
	ListWindows() []string
}

// WindowCreateController is an optional extension of WindowController for dynamic
// window creation. *darwin.App implements this interface.
type WindowCreateController interface {
	CreateWindow(opts core.WindowOptions) (core.Window, error)
}

// WindowFocusController is an optional extension of WindowController for focusing
// a window. *darwin.App implements this interface.
type WindowFocusController interface {
	FocusWindow(label string) error
}

// WindowVisibilityController is an optional extension of WindowController for
// querying window visibility. *darwin.App implements this interface.
type WindowVisibilityController interface {
	IsWindowVisible(label string) (bool, error)
}

// WindowEventController is an optional extension of WindowController for targeted
// cross-window event dispatch. *darwin.App implements this interface.
type WindowEventController interface {
	EmitTo(label string, event string, payload any) error
}

// WindowGeometryController is an optional extension of WindowController for resizing
// and repositioning windows. *darwin.App implements this interface.
type WindowGeometryController interface {
	SetWindowSize(label string, width, height int) error
	SetWindowPosition(label string, x, y int) error
}

// WindowSize represents integer window dimensions returned by inner_size / outer_size.
type WindowSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// WindowPosition represents integer window coordinates returned by inner_position / outer_position.
type WindowPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// WindowTitleController is an optional extension for reading a window's native
// title (NSWindow title, GetWindowTextW, gtk_window_get_title).
// *darwin.App, *windows.App, and *linux.App implement this interface directly.
type WindowTitleController interface {
	WindowTitle(label string) (string, error)
}

// CursorPositionController is an optional extension for reading the pointer
// position in physical screen pixels with a top-left origin on the primary
// display, like tao's cursor_position. *darwin.App, *windows.App, and
// *linux.App implement this interface directly.
type CursorPositionController interface {
	CursorPosition() (x, y float64, err error)
}

// CursorPosition is the physical (float) pointer position returned by
// cursor_position, serialized like Tauri's PhysicalPosition<f64>.
type CursorPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// WindowStateController is an optional extension of WindowController for minimize,
// maximize, fullscreen, focus state, centering, resizability, and min-size control.
// *darwin.App implements this interface directly.
type WindowStateController interface {
	MinimizeWindow(label string) error
	UnminimizeWindow(label string) error
	MaximizeWindow(label string) error
	UnmaximizeWindow(label string) error
	IsWindowMaximized(label string) (bool, error)
	IsWindowMinimized(label string) (bool, error)
	IsWindowFullscreen(label string) (bool, error)
	SetWindowFullscreen(label string, fullscreen bool) error
	IsWindowFocused(label string) (bool, error)
	CenterWindow(label string) error
	SetWindowResizable(label string, resizable bool) error
	SetWindowMinSize(label string, width, height int) error
}

// WindowMetricsController is an optional extension of WindowController for querying
// window dimensions, position, and display scale factor. *darwin.App implements this interface.
type WindowMetricsController interface {
	WindowInnerSize(label string) (int, int, error)
	WindowOuterSize(label string) (int, int, error)
	WindowInnerPosition(label string) (int, int, error)
	WindowScaleFactor(label string) (float64, error)
}

// WindowOuterPositionController is an optional extension for querying outer window position.
type WindowOuterPositionController interface {
	WindowOuterPosition(label string) (int, int, error)
}

// WindowThemeController is an optional extension for setting a window's native appearance theme
// ("dark", "light", or "" for system default). *darwin.App, *windows.App, and *linux.App implement this interface directly.
type WindowThemeController interface {
	SetWindowTheme(label, theme string) error
}

// WindowThemeGetter is an optional extension for reading a window's effective appearance theme
// ("dark" or "light"). *darwin.App, *windows.App, and *linux.App implement this interface directly.
type WindowThemeGetter interface {
	WindowTheme(label string) (string, error)
}

// WindowChromeController is an optional extension for toggling always-on-top floating level
// and native window decorations. *darwin.App, *windows.App, and *linux.App implement this interface directly.
type WindowChromeController interface {
	SetWindowAlwaysOnTop(label string, alwaysOnTop bool) error
	SetWindowDecorations(label string, decorations bool) error
}

// WebviewZoomController is an optional extension for adjusting the native webview zoom factor.
// *darwin.App implements this interface directly via WKWebView setPageZoom:.
type WebviewZoomController interface {
	SetWebviewZoom(label string, factor float64) error
}

// WindowLifecycleController is an optional extension supporting force-destroy and
// JS onCloseRequested round-trip listener tracking. *darwin.App, *windows.App, and
// *linux.App implement this interface directly.
type WindowLifecycleController interface {
	DestroyWindow(label string) error
	SetCloseRequestedListener(label string, active bool) error
}

// WindowMonitorController is an optional extension for querying display monitor
// geometry and scale factors. *darwin.App, *windows.App, and *linux.App
// implement core.MonitorProvider directly.
type WindowMonitorController = core.MonitorProvider

// FullWindowController combines WindowController with all optional multi-window
// runtime extensions. *darwin.App satisfies FullWindowController directly.
type FullWindowController interface {
	WindowController
	WindowDragController
	WindowListController
	WindowCreateController
	WindowFocusController
	WindowVisibilityController
	WindowEventController
}

// WindowOption configures a WindowPlugin instance.
type WindowOption func(*WindowPlugin)

// WithWindowPluginController injects a WindowController on a WindowPlugin.
func WithWindowPluginController(ctrl WindowController) WindowOption {
	return func(p *WindowPlugin) {
		if ctrl != nil {
			p.controller = ctrl
		}
	}
}

// WindowPlugin exposes multi-window inspection and control commands over Gouri IPC.
type WindowPlugin struct {
	controller WindowController
}

// NewWindowPlugin creates a WindowPlugin configured with opts.
func NewWindowPlugin(opts ...WindowOption) *WindowPlugin {
	p := &WindowPlugin{}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("window").
func (p *WindowPlugin) Name() string {
	return WindowPluginName
}

// Register binds all plugin:window|* commands onto app.
func (p *WindowPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	if p.controller == nil {
		if ctrl, ok := app.(WindowController); ok {
			p.controller = ctrl
		}
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:window|* commands onto r.
func (p *WindowPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *WindowPlugin) registerOn(b CommandBinder) error {
	b.Bind(CmdWindowExists, p.handleExists)
	b.Bind(CmdWindowList, p.handleList)
	b.Bind(CmdWindowGetAllWindows, p.handleList)
	b.Bind(CmdWindowCreate, p.handleCreate)
	b.Bind(CmdWindowSetTitle, p.handleSetTitle)
	b.Bind(CmdWindowTitle, p.handleTitle)
	b.Bind(CmdWindowCursorPosition, p.handleCursorPosition)
	b.Bind(CmdWindowShow, p.handleShow)
	b.Bind(CmdWindowHide, p.handleHide)
	b.Bind(CmdWindowSetFocus, p.handleSetFocus)
	b.Bind(CmdWindowIsVisible, p.handleIsVisible)
	b.Bind(CmdWindowSetSize, p.handleSetSize)
	b.Bind(CmdWindowSetPosition, p.handleSetPosition)
	b.Bind(CmdWindowClose, p.handleClose)
	b.Bind(CmdWindowDestroy, p.handleDestroy)
	b.Bind(CmdWindowSetCloseListener, p.handleSetCloseListener)
	b.Bind(CmdWindowStartDragging, p.handleStartDragging)
	b.Bind(CmdWindowToggleMaximize, p.handleToggleMaximize)
	b.Bind(CmdWindowInternalToggleMaximize, p.handleToggleMaximize)
	b.Bind(CmdWindowEmitTo, p.handleEmitTo)
	b.Bind(CmdWindowMinimize, p.handleMinimize)
	b.Bind(CmdWindowUnminimize, p.handleUnminimize)
	b.Bind(CmdWindowMaximize, p.handleMaximize)
	b.Bind(CmdWindowUnmaximize, p.handleUnmaximize)
	b.Bind(CmdWindowIsMaximized, p.handleIsMaximized)
	b.Bind(CmdWindowIsMinimized, p.handleIsMinimized)
	b.Bind(CmdWindowIsFullscreen, p.handleIsFullscreen)
	b.Bind(CmdWindowSetFullscreen, p.handleSetFullscreen)
	b.Bind(CmdWindowIsFocused, p.handleIsFocused)
	b.Bind(CmdWindowInnerSize, p.handleInnerSize)
	b.Bind(CmdWindowOuterSize, p.handleOuterSize)
	b.Bind(CmdWindowInnerPosition, p.handleInnerPosition)
	b.Bind(CmdWindowOuterPosition, p.handleOuterPosition)
	b.Bind(CmdWindowScaleFactor, p.handleScaleFactor)
	b.Bind(CmdWindowCenter, p.handleCenter)
	b.Bind(CmdWindowSetResizable, p.handleSetResizable)
	b.Bind(CmdWindowSetMinSize, p.handleSetMinSize)
	b.Bind(CmdWindowSetTheme, p.handleSetTheme)
	b.Bind(CmdWindowTheme, p.handleTheme)
	b.Bind(CmdWindowSetAlwaysOnTop, p.handleSetAlwaysOnTop)
	b.Bind(CmdWindowSetDecorations, p.handleSetDecorations)
	b.Bind(CmdWindowCurrentMonitor, p.handleCurrentMonitor)
	b.Bind(CmdWindowPrimaryMonitor, p.handlePrimaryMonitor)
	b.Bind(CmdWindowAvailableMonitors, p.handleAvailableMonitors)
	b.Bind(CmdWindowMonitorFromPoint, p.handleMonitorFromPoint)
	b.Bind(CmdWebviewSetZoom, p.handleSetWebviewZoom)
	p.registerFlagCommands(b)
	return nil
}

type windowLabelArgs struct {
	Label string `json:"label"`
}

type windowSetTitleArgs struct {
	Label string  `json:"label"`
	Title *string `json:"title"`
	// Value is the key @tauri-apps/api sends (setter!(set_title, &str)).
	Value *string `json:"value"`
}

type windowCreateArgs struct {
	Label                  string          `json:"label"`
	Title                  string          `json:"title"`
	URL                    string          `json:"url"`
	UserAgent              string          `json:"userAgent"`
	DisableIPC             bool            `json:"disableIpc"`
	X                      *float64        `json:"x"`
	Y                      *float64        `json:"y"`
	Width                  float64         `json:"width"`
	Height                 float64         `json:"height"`
	MinWidth               float64         `json:"minWidth"`
	MinHeight              float64         `json:"minHeight"`
	MaxWidth               *float64        `json:"maxWidth"`
	MaxHeight              *float64        `json:"maxHeight"`
	Visible                *bool           `json:"visible"`
	Resizable              *bool           `json:"resizable"`
	TitleBarStyle          string          `json:"titleBarStyle"`
	HiddenTitle            bool            `json:"hiddenTitle"`
	Transparent            bool            `json:"transparent"`
	BackgroundColor        json.RawMessage `json:"backgroundColor"`
	BackgroundThrottling   string          `json:"backgroundThrottling"`
	Fullscreen             bool            `json:"fullscreen"`
	AcceptFirstMouse       bool            `json:"acceptFirstMouse"`
	Decorations            *bool           `json:"decorations"`
	AlwaysOnTop            bool            `json:"alwaysOnTop"`
	AlwaysOnBottom         bool            `json:"alwaysOnBottom"`
	VisibleOnAllWorkspaces bool            `json:"visibleOnAllWorkspaces"`
	ContentProtected       bool            `json:"contentProtected"`
	SkipTaskbar            bool            `json:"skipTaskbar"`
	Shadow                 *bool           `json:"shadow"`
	Maximizable            *bool           `json:"maximizable"`
	Minimizable            *bool           `json:"minimizable"`
	Closable               *bool           `json:"closable"`
	Focusable              *bool           `json:"focusable"`
	Focus                  *bool           `json:"focus"`
	Maximized              bool            `json:"maximized"`
	Center                 bool            `json:"center"`
	Theme                  string          `json:"theme"`
	TrafficLightPosition   *core.Position  `json:"trafficLightPosition"`
	Vibrancy               string          `json:"vibrancy"`
	DragDropEnabled        *bool           `json:"dragDropEnabled"`
}

type windowEmitToArgs struct {
	Target  string `json:"target"`
	Label   string `json:"label"`
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

type windowSetCloseListenerArgs struct {
	Label   string `json:"label"`
	Enabled *bool  `json:"enabled"`
	Active  *bool  `json:"active"`
}

// callerWindowLabel is the label a window command targets when the payload
// names none. Like Tauri, that is the window whose webview sent the command:
// the runtime-verified label when the runtime recorded one, else the label
// the IPC envelope carried, else core.DefaultWindowLabel.
func callerWindowLabel(ctx context.Context) string {
	if label := strings.TrimSpace(ipc.NativeWindowLabelFromContext(ctx)); label != "" {
		return label
	}
	return ipc.WindowLabelFromContext(ctx)
}

func decodeWindowLabel(ctx context.Context, payload json.RawMessage) (string, error) {
	var args windowLabelArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return "", codedErrf(ErrCodeInvalidArgs, "window label options: %v", err)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	return label, nil
}

func (p *WindowPlugin) handleExists(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return false, nil
	}
	return p.controller.WindowExists(label), nil
}

func (p *WindowPlugin) handleList(ctx context.Context, _ json.RawMessage) (any, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	listCtrl, ok := p.controller.(WindowListController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support list")
	}
	labels := listCtrl.ListWindows()
	if labels == nil {
		labels = []string{}
	}
	return labels, nil
}

func (p *WindowPlugin) handleCreate(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowCreateArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window create options: %v", err)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "window create requires non-empty \"label\"")
	}
	if args.Width < 0 || args.Height < 0 || args.MinWidth < 0 || args.MinHeight < 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "window dimensions must be non-negative")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	if p.controller.WindowExists(label) {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %q already exists", label)
	}
	createCtrl, ok := p.controller.(WindowCreateController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support create")
	}

	resizable := true
	if args.Resizable != nil {
		resizable = *args.Resizable
	}

	// Match upstream tauri src/manager/webview.rs: ignore "index.html" so the root URL serves "/".
	url := args.URL
	if url == "index.html" {
		url = ""
	}

	opts := core.WindowOptions{
		Label:                label,
		Title:                args.Title,
		URL:                  url,
		UserAgent:            args.UserAgent,
		DisableIPC:           args.DisableIPC,
		Width:                int(math.Round(args.Width)),
		Height:               int(math.Round(args.Height)),
		MinWidth:             int(math.Round(args.MinWidth)),
		MinHeight:            int(math.Round(args.MinHeight)),
		Resizable:            resizable,
		Visible:              args.Visible,
		TitleBarStyle:        args.TitleBarStyle,
		HiddenTitle:          args.HiddenTitle,
		Transparent:          args.Transparent,
		BackgroundColor:      normalizeBackgroundColor(args.BackgroundColor),
		BackgroundThrottling: args.BackgroundThrottling,
		Fullscreen:           args.Fullscreen,
		AcceptFirstMouse:     args.AcceptFirstMouse,
		Decorations:          args.Decorations,
		AlwaysOnTop:          args.AlwaysOnTop,
		SkipTaskbar:          args.SkipTaskbar,
		Shadow:               args.Shadow,
		Maximizable:          args.Maximizable,
		Minimizable:          args.Minimizable,
		Center:               args.Center,
		Theme:                args.Theme,
		TrafficLightPosition: args.TrafficLightPosition,
		Vibrancy:             args.Vibrancy,
		DragDropEnabled:      args.DragDropEnabled,
	}

	win, err := createCtrl.CreateWindow(opts)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window create %q: %v", label, err)
	}
	createdLabel := label
	if win != nil && strings.TrimSpace(win.ID()) != "" {
		createdLabel = win.ID()
	}
	p.applyPostCreateOptions(createdLabel, args)
	// Match upstream tauri creation events: webview-created, then window-created.
	if evCtrl, ok := p.controller.(WindowEventController); ok {
		evPayload := map[string]string{"label": createdLabel}
		_ = evCtrl.EmitTo("", "tauri://webview-created", evPayload)
		_ = evCtrl.EmitTo("", "tauri://window-created", evPayload)
	}
	return map[string]string{"label": createdLabel}, nil
}

// applyPostCreateOptions forwards WindowConfig fields that are not on core.WindowOptions
// through the existing optional controller interfaces.
func (p *WindowPlugin) applyPostCreateOptions(label string, args windowCreateArgs) {
	if !args.Center && (args.X != nil || args.Y != nil) {
		if geomCtrl, ok := p.controller.(WindowGeometryController); ok {
			x := 0.0
			y := 0.0
			if args.X != nil {
				x = *args.X
			}
			if args.Y != nil {
				y = *args.Y
			}
			px, py := int(math.Round(x)), int(math.Round(y))
			if metrics, ok := p.controller.(WindowMetricsController); ok {
				if scale, err := metrics.WindowScaleFactor(label); err == nil && scale > 0 && !math.IsNaN(scale) && !math.IsInf(scale, 0) {
					px = int(math.Round(x * scale))
					py = int(math.Round(y * scale))
				}
			}
			if args.X == nil || args.Y == nil {
				if posCtrl, ok := p.controller.(WindowOuterPositionController); ok {
					if cx, cy, err := posCtrl.WindowOuterPosition(label); err == nil {
						if args.X == nil {
							px = cx
						}
						if args.Y == nil {
							py = cy
						}
					}
				}
			}
			_ = geomCtrl.SetWindowPosition(label, px, py)
		}
	}
	if flagsCtrl, ok := p.controller.(WindowFlagsController); ok {
		applyFlag := func(flag string, val bool) {
			if err := flagsCtrl.SetWindowFlag(label, flag, val); err != nil && !errors.Is(err, errors.ErrUnsupported) {
				// Best-effort post-create application; window was already created.
			}
		}
		if args.Closable != nil && !*args.Closable {
			applyFlag(WindowFlagClosable, false)
		}
		if args.Focusable != nil && !*args.Focusable {
			applyFlag(WindowFlagFocusable, false)
		}
		if args.AlwaysOnBottom {
			applyFlag(WindowFlagAlwaysOnBottom, true)
		}
		if args.VisibleOnAllWorkspaces {
			applyFlag(WindowFlagVisibleOnAllWorkspaces, true)
		}
		if args.ContentProtected {
			applyFlag(WindowFlagContentProtected, true)
		}
	}
	if args.Maximized {
		if stateCtrl, ok := p.controller.(WindowStateController); ok {
			_ = stateCtrl.MaximizeWindow(label)
		}
	}
	visible := args.Visible == nil || *args.Visible
	if visible && args.Focus != nil && *args.Focus {
		if focusCtrl, ok := p.controller.(WindowFocusController); ok {
			_ = focusCtrl.FocusWindow(label)
		}
	}
}

// normalizeBackgroundColor converts Tauri's Color JSON forms ("#rrggbb", "#rrggbbaa",
// [r,g,b,a], or {red,green,blue,alpha}) to the hex string expected by core.WindowOptions.
func normalizeBackgroundColor(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var arr []int
	if err := json.Unmarshal(trimmed, &arr); err == nil && (len(arr) == 3 || len(arr) == 4) {
		a := 255
		if len(arr) == 4 {
			a = arr[3]
		}
		return fmt.Sprintf("#%02x%02x%02x%02x", clampByte(arr[0]), clampByte(arr[1]), clampByte(arr[2]), clampByte(a))
	}
	var obj struct {
		Red   *int `json:"red"`
		Green *int `json:"green"`
		Blue  *int `json:"blue"`
		Alpha *int `json:"alpha"`
	}
	if err := json.Unmarshal(trimmed, &obj); err == nil && obj.Red != nil && obj.Green != nil && obj.Blue != nil {
		a := 255
		if obj.Alpha != nil {
			a = *obj.Alpha
		}
		return fmt.Sprintf("#%02x%02x%02x%02x", clampByte(*obj.Red), clampByte(*obj.Green), clampByte(*obj.Blue), clampByte(a))
	}
	return ""
}

func clampByte(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func (p *WindowPlugin) handleSetTitle(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetTitleArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_title options: %v", err)
	}
	title := args.Value
	if title == nil {
		title = args.Title
	}
	if title == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_title requires \"value\" (or \"title\")")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := p.controller.SetWindowTitle(label, *title); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_title %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleShow(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(ctx, payload, "show", func(label string) error {
		return p.controller.ShowWindow(label)
	})
}

func (p *WindowPlugin) handleHide(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(ctx, payload, "hide", func(label string) error {
		return p.controller.HideWindow(label)
	})
}

func (p *WindowPlugin) handleSetFocus(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	focusCtrl, ok := p.controller.(WindowFocusController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_focus")
	}
	if err := focusCtrl.FocusWindow(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_focus %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleIsVisible(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	visCtrl, ok := p.controller.(WindowVisibilityController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support is_visible")
	}
	visible, err := visCtrl.IsWindowVisible(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window is_visible %q: %v", label, err)
	}
	return visible, nil
}

func (p *WindowPlugin) handleSetSize(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowDPIArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_size options: %v", err)
	}
	size, ok, err := args.pair(false)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_size: %v", err)
	}
	if !ok {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_size requires a size value")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	geomCtrl, ok := p.controller.(WindowGeometryController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_size")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	w, h, err := p.toPhysical("set_size", label, size)
	if err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_size requires positive width and height")
	}
	if err := geomCtrl.SetWindowSize(label, w, h); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_size %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleSetPosition(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowDPIArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_position options: %v", err)
	}
	pos, ok, err := args.pair(true)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_position: %v", err)
	}
	if !ok {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_position requires a position value")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	geomCtrl, ok := p.controller.(WindowGeometryController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_position")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	x, y, err := p.toPhysical("set_position", label, pos)
	if err != nil {
		return nil, err
	}
	if err := geomCtrl.SetWindowPosition(label, x, y); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_position %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleClose(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(ctx, payload, "close", func(label string) error {
		return p.controller.CloseWindow(label)
	})
}

func (p *WindowPlugin) handleDestroy(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(ctx, payload, "destroy", func(label string) error {
		if lc, ok := p.controller.(WindowLifecycleController); ok {
			return lc.DestroyWindow(label)
		}
		return p.controller.CloseWindow(label)
	})
}

func (p *WindowPlugin) handleSetCloseListener(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetCloseListenerArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_close_listener options: %v", err)
	}
	var active bool
	switch {
	case args.Enabled != nil:
		active = *args.Enabled
	case args.Active != nil:
		active = *args.Active
	default:
		return nil, codedErr(ErrCodeInvalidArgs, "window set_close_listener requires \"enabled\" boolean")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	lc, ok := p.controller.(WindowLifecycleController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_close_listener")
	}
	if err := lc.SetCloseRequestedListener(label, active); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_close_listener %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleStartDragging(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowDragAction(ctx, payload, "start_dragging", func(ctrl WindowDragController, label string) error {
		return ctrl.StartDragging(label)
	})
}

func (p *WindowPlugin) handleToggleMaximize(ctx context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowDragAction(ctx, payload, "toggle_maximize", func(ctrl WindowDragController, label string) error {
		return ctrl.ToggleMaximize(label)
	})
}

func (p *WindowPlugin) handleEmitTo(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowEmitToArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window emit_to options: %v", err)
	}
	event := strings.TrimSpace(args.Event)
	if event == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "window emit_to requires non-empty \"event\"")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	evCtrl, ok := p.controller.(WindowEventController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support emit_to")
	}
	target := strings.TrimSpace(args.Target)
	if target == "" {
		target = strings.TrimSpace(args.Label)
	}
	if err := evCtrl.EmitTo(target, event, args.Payload); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window emit_to %q: %v", target, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleWindowDragAction(ctx context.Context, payload json.RawMessage, op string, fn func(ctrl WindowDragController, label string) error) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	dragCtrl, ok := p.controller.(WindowDragController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	if err := fn(dragCtrl, label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window %s %q: %v", op, label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleWindowAction(ctx context.Context, payload json.RawMessage, op string, fn func(label string) error) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	if err := fn(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window %s %q: %v", op, label, err)
	}
	return nil, nil
}

type windowSetFullscreenArgs struct {
	Label      string `json:"label"`
	Fullscreen *bool  `json:"fullscreen"`
	Value      *bool  `json:"value"`
}

type windowSetResizableArgs struct {
	Label     string `json:"label"`
	Resizable *bool  `json:"resizable"`
	Value     *bool  `json:"value"`
}

func (p *WindowPlugin) requireStateController(op string) (WindowStateController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowStateController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	return ctrl, nil
}

func (p *WindowPlugin) requireMetricsController(op string) (WindowMetricsController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowMetricsController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	return ctrl, nil
}

func (p *WindowPlugin) handleMinimize(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("minimize")
	if err != nil {
		return nil, err
	}
	if err := ctrl.MinimizeWindow(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window minimize %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleUnminimize(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("unminimize")
	if err != nil {
		return nil, err
	}
	if err := ctrl.UnminimizeWindow(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window unminimize %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleMaximize(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("maximize")
	if err != nil {
		return nil, err
	}
	if err := ctrl.MaximizeWindow(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window maximize %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleUnmaximize(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("unmaximize")
	if err != nil {
		return nil, err
	}
	if err := ctrl.UnmaximizeWindow(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window unmaximize %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleIsMaximized(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("is_maximized")
	if err != nil {
		return nil, err
	}
	v, err := ctrl.IsWindowMaximized(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window is_maximized %q: %v", label, err)
	}
	return v, nil
}

func (p *WindowPlugin) handleIsMinimized(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("is_minimized")
	if err != nil {
		return nil, err
	}
	v, err := ctrl.IsWindowMinimized(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window is_minimized %q: %v", label, err)
	}
	return v, nil
}

func (p *WindowPlugin) handleIsFullscreen(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("is_fullscreen")
	if err != nil {
		return nil, err
	}
	v, err := ctrl.IsWindowFullscreen(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window is_fullscreen %q: %v", label, err)
	}
	return v, nil
}

func (p *WindowPlugin) handleSetFullscreen(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetFullscreenArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_fullscreen options: %v", err)
	}
	valPtr := args.Fullscreen
	if valPtr == nil {
		valPtr = args.Value
	}
	if valPtr == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_fullscreen requires boolean \"fullscreen\" or \"value\"")
	}
	ctrl, err := p.requireStateController("set_fullscreen")
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := ctrl.SetWindowFullscreen(label, *valPtr); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_fullscreen %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleIsFocused(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("is_focused")
	if err != nil {
		return nil, err
	}
	v, err := ctrl.IsWindowFocused(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window is_focused %q: %v", label, err)
	}
	return v, nil
}

func (p *WindowPlugin) handleInnerSize(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireMetricsController("inner_size")
	if err != nil {
		return nil, err
	}
	w, h, err := ctrl.WindowInnerSize(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window inner_size %q: %v", label, err)
	}
	return WindowSize{Width: w, Height: h}, nil
}

func (p *WindowPlugin) handleOuterSize(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireMetricsController("outer_size")
	if err != nil {
		return nil, err
	}
	w, h, err := ctrl.WindowOuterSize(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window outer_size %q: %v", label, err)
	}
	return WindowSize{Width: w, Height: h}, nil
}

func (p *WindowPlugin) handleInnerPosition(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireMetricsController("inner_position")
	if err != nil {
		return nil, err
	}
	x, y, err := ctrl.WindowInnerPosition(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window inner_position %q: %v", label, err)
	}
	return WindowPosition{X: x, Y: y}, nil
}

func (p *WindowPlugin) handleOuterPosition(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowOuterPositionController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support outer_position")
	}
	x, y, err := ctrl.WindowOuterPosition(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window outer_position %q: %v", label, err)
	}
	return WindowPosition{X: x, Y: y}, nil
}

func (p *WindowPlugin) handleTitle(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowTitleController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support title")
	}
	title, err := ctrl.WindowTitle(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window title %q: %v", label, err)
	}
	return title, nil
}

// handleCursorPosition answers plugin:window|cursor_position. Like Tauri, the
// label only selects the window the command runs on; the position is global.
func (p *WindowPlugin) handleCursorPosition(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	if !p.controller.WindowExists(label) {
		return nil, codedErrf(ErrCodeNotFound, "window cursor_position %q: window not found", label)
	}
	ctrl, ok := p.controller.(CursorPositionController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support cursor_position")
	}
	x, y, err := ctrl.CursorPosition()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "cursor_position: %v", err)
	}
	return CursorPosition{X: x, Y: y}, nil
}

func (p *WindowPlugin) handleScaleFactor(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireMetricsController("scale_factor")
	if err != nil {
		return nil, err
	}
	scale, err := ctrl.WindowScaleFactor(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window scale_factor %q: %v", label, err)
	}
	return scale, nil
}

func (p *WindowPlugin) handleCenter(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireStateController("center")
	if err != nil {
		return nil, err
	}
	if err := ctrl.CenterWindow(label); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window center %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleSetResizable(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetResizableArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_resizable options: %v", err)
	}
	valPtr := args.Resizable
	if valPtr == nil {
		valPtr = args.Value
	}
	if valPtr == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_resizable requires boolean \"resizable\" or \"value\"")
	}
	ctrl, err := p.requireStateController("set_resizable")
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := ctrl.SetWindowResizable(label, *valPtr); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_resizable %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleSetMinSize(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowDPIArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_min_size options: %v", err)
	}
	size, ok, err := args.pair(false)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_min_size: %v", err)
	}
	ctrl, err := p.requireStateController("set_min_size")
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	// A null value (Tauri: Option::None) removes the constraint.
	w, h := 0, 0
	if ok {
		if w, h, err = p.toPhysical("set_min_size", label, size); err != nil {
			return nil, err
		}
	}
	if w < 0 || h < 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_min_size requires non-negative width and height")
	}
	if err := ctrl.SetWindowMinSize(label, w, h); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_min_size %q: %v", label, err)
	}
	return nil, nil
}

type windowSetThemeArgs struct {
	Label string `json:"label"`
	// Value is the key upstream @tauri-apps/api sends; Theme is the older
	// Gouri key. Value wins when both are present.
	Value *string `json:"value"`
	Theme *string `json:"theme"`
}

func (p *WindowPlugin) handleSetTheme(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetThemeArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_theme options: %v", err)
	}
	themePtr := args.Value
	if themePtr == nil {
		themePtr = args.Theme
	}
	theme := ""
	if themePtr != nil {
		theme = strings.ToLower(strings.TrimSpace(*themePtr))
		if theme != "" && theme != "dark" && theme != "light" {
			return nil, codedErrf(ErrCodeInvalidArgs, "window set_theme invalid theme %q (want \"dark\", \"light\", or null)", theme)
		}
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	themeCtrl, ok := p.controller.(WindowThemeController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_theme")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := themeCtrl.SetWindowTheme(label, theme); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_theme %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleTheme(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	themeCtrl, ok := p.controller.(WindowThemeGetter)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support theme")
	}
	theme, err := themeCtrl.WindowTheme(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window theme %q: %v", label, err)
	}
	return theme, nil
}

type windowSetAlwaysOnTopArgs struct {
	Label       string `json:"label"`
	AlwaysOnTop *bool  `json:"alwaysOnTop"`
	Value       *bool  `json:"value"`
}

func (p *WindowPlugin) handleSetAlwaysOnTop(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetAlwaysOnTopArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_always_on_top options: %v", err)
	}
	valPtr := args.AlwaysOnTop
	if valPtr == nil {
		valPtr = args.Value
	}
	if valPtr == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_always_on_top requires boolean \"alwaysOnTop\" or \"value\"")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	chromeCtrl, ok := p.controller.(WindowChromeController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_always_on_top")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := chromeCtrl.SetWindowAlwaysOnTop(label, *valPtr); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_always_on_top %q: %v", label, err)
	}
	return nil, nil
}

type windowSetDecorationsArgs struct {
	Label       string `json:"label"`
	Decorations *bool  `json:"decorations"`
	Value       *bool  `json:"value"`
}

func (p *WindowPlugin) handleSetDecorations(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSetDecorationsArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_decorations options: %v", err)
	}
	valPtr := args.Decorations
	if valPtr == nil {
		valPtr = args.Value
	}
	if valPtr == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_decorations requires boolean \"decorations\" or \"value\"")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	chromeCtrl, ok := p.controller.(WindowChromeController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_decorations")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := chromeCtrl.SetWindowDecorations(label, *valPtr); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_decorations %q: %v", label, err)
	}
	return nil, nil
}

type webviewSetZoomArgs struct {
	Label       string   `json:"label"`
	Value       *float64 `json:"value"`
	ScaleFactor *float64 `json:"scaleFactor"`
}

func (p *WindowPlugin) handleSetWebviewZoom(ctx context.Context, payload json.RawMessage) (any, error) {
	var args webviewSetZoomArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "webview set_webview_zoom options: %v", err)
	}
	valPtr := args.Value
	if valPtr == nil {
		valPtr = args.ScaleFactor
	}
	if valPtr == nil || *valPtr <= 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "webview set_webview_zoom requires positive numeric \"value\" or \"scaleFactor\"")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	zoomCtrl, ok := p.controller.(WebviewZoomController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support set_webview_zoom")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := zoomCtrl.SetWebviewZoom(label, *valPtr); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "webview set_webview_zoom %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) requireMonitorController(op string) (WindowMonitorController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowMonitorController)
	if !ok {
		return nil, codedErrf(ErrCodeUnsupported, "window controller does not support %s", op)
	}
	return ctrl, nil
}

func (p *WindowPlugin) handleCurrentMonitor(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireMonitorController("current_monitor")
	if err != nil {
		return nil, err
	}
	mon, err := ctrl.CurrentMonitor(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window current_monitor %q: %v", label, err)
	}
	return mon, nil
}

func (p *WindowPlugin) handlePrimaryMonitor(_ context.Context, _ json.RawMessage) (any, error) {
	ctrl, err := p.requireMonitorController("primary_monitor")
	if err != nil {
		return nil, err
	}
	mon, err := ctrl.PrimaryMonitor()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window primary_monitor: %v", err)
	}
	return mon, nil
}

func (p *WindowPlugin) handleAvailableMonitors(_ context.Context, _ json.RawMessage) (any, error) {
	ctrl, err := p.requireMonitorController("available_monitors")
	if err != nil {
		return nil, err
	}
	monitors, err := ctrl.AvailableMonitors()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window available_monitors: %v", err)
	}
	if monitors == nil {
		return []core.MonitorInfo{}, nil
	}
	return monitors, nil
}

type windowMonitorFromPointArgs struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

func (p *WindowPlugin) handleMonitorFromPoint(_ context.Context, payload json.RawMessage) (any, error) {
	var args windowMonitorFromPointArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window monitor_from_point options: %v", err)
	}
	if args.X == nil || args.Y == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window monitor_from_point requires numeric \"x\" and \"y\"")
	}
	ctrl, err := p.requireMonitorController("monitor_from_point")
	if err != nil {
		return nil, err
	}
	mon, err := ctrl.MonitorFromPoint(*args.X, *args.Y)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window monitor_from_point: %v", err)
	}
	return mon, nil
}
