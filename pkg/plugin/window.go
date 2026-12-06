package plugin

import (
	"context"
	"encoding/json"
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
	// CmdWindowStartDragging initiates native dragging for the window matching label.
	CmdWindowStartDragging = "plugin:window|start_dragging"
	// CmdWindowToggleMaximize toggles maximize/zoom for the window matching label.
	CmdWindowToggleMaximize = "plugin:window|toggle_maximize"
	// CmdWindowEmitTo emits an event to a specific target window (or all windows).
	CmdWindowEmitTo = "plugin:window|emit_to"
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
	b.Bind(CmdWindowShow, p.handleShow)
	b.Bind(CmdWindowHide, p.handleHide)
	b.Bind(CmdWindowSetFocus, p.handleSetFocus)
	b.Bind(CmdWindowIsVisible, p.handleIsVisible)
	b.Bind(CmdWindowSetSize, p.handleSetSize)
	b.Bind(CmdWindowSetPosition, p.handleSetPosition)
	b.Bind(CmdWindowClose, p.handleClose)
	b.Bind(CmdWindowStartDragging, p.handleStartDragging)
	b.Bind(CmdWindowToggleMaximize, p.handleToggleMaximize)
	b.Bind(CmdWindowEmitTo, p.handleEmitTo)
	return nil
}

type windowLabelArgs struct {
	Label string `json:"label"`
}

type windowSetTitleArgs struct {
	Label string  `json:"label"`
	Title *string `json:"title"`
}

type windowCreateArgs struct {
	Label         string `json:"label"`
	Title         string `json:"title"`
	URL           string `json:"url"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	MinWidth      int    `json:"minWidth"`
	MinHeight     int    `json:"minHeight"`
	Visible       *bool  `json:"visible"`
	Resizable     *bool  `json:"resizable"`
	TitleBarStyle string `json:"titleBarStyle"`
	HiddenTitle   bool   `json:"hiddenTitle"`
	Transparent   bool   `json:"transparent"`
}

type windowEmitToArgs struct {
	Target  string `json:"target"`
	Label   string `json:"label"`
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

func decodeWindowLabel(payload json.RawMessage) (string, error) {
	var args windowLabelArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return "", codedErrf(ErrCodeInvalidArgs, "window label options: %v", err)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = core.DefaultWindowLabel
	}
	return label, nil
}

func (p *WindowPlugin) handleExists(_ context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(payload)
	if err != nil {
		return nil, err
	}
	if p.controller == nil {
		return false, nil
	}
	return p.controller.WindowExists(label), nil
}

func (p *WindowPlugin) handleList(_ context.Context, _ json.RawMessage) (any, error) {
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

func (p *WindowPlugin) handleCreate(_ context.Context, payload json.RawMessage) (any, error) {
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

	opts := core.WindowOptions{
		Label:         label,
		Title:         args.Title,
		URL:           args.URL,
		Width:         args.Width,
		Height:        args.Height,
		MinWidth:      args.MinWidth,
		MinHeight:     args.MinHeight,
		Resizable:     resizable,
		Visible:       args.Visible,
		TitleBarStyle: args.TitleBarStyle,
		HiddenTitle:   args.HiddenTitle,
		Transparent:   args.Transparent,
	}

	win, err := createCtrl.CreateWindow(opts)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window create %q: %v", label, err)
	}
	createdLabel := label
	if win != nil && strings.TrimSpace(win.ID()) != "" {
		createdLabel = win.ID()
	}
	return map[string]string{"label": createdLabel}, nil
}

func (p *WindowPlugin) handleSetTitle(_ context.Context, payload json.RawMessage) (any, error) {
	var args windowSetTitleArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_title options: %v", err)
	}
	if args.Title == nil {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_title requires \"title\"")
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = core.DefaultWindowLabel
	}
	if err := p.controller.SetWindowTitle(label, *args.Title); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_title %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleShow(_ context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(payload, "show", func(label string) error {
		return p.controller.ShowWindow(label)
	})
}

func (p *WindowPlugin) handleHide(_ context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(payload, "hide", func(label string) error {
		return p.controller.HideWindow(label)
	})
}

func (p *WindowPlugin) handleSetFocus(_ context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(payload)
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

func (p *WindowPlugin) handleIsVisible(_ context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(payload)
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

type windowSetSizeArgs struct {
	Label  string `json:"label"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   *struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"size"`
}

type windowSetPositionArgs struct {
	Label    string `json:"label"`
	X        int    `json:"x"`
	Y        int    `json:"y"`
	Position *struct {
		X int `json:"x"`
		Y int `json:"y"`
	} `json:"position"`
}

func (p *WindowPlugin) handleSetSize(_ context.Context, payload json.RawMessage) (any, error) {
	var args windowSetSizeArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_size options: %v", err)
	}
	w, h := args.Width, args.Height
	if args.Size != nil {
		w, h = args.Size.Width, args.Size.Height
	}
	if w <= 0 || h <= 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "window set_size requires positive width and height")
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
		label = core.DefaultWindowLabel
	}
	if err := geomCtrl.SetWindowSize(label, w, h); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_size %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleSetPosition(_ context.Context, payload json.RawMessage) (any, error) {
	var args windowSetPositionArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_position options: %v", err)
	}
	x, y := args.X, args.Y
	if args.Position != nil {
		x, y = args.Position.X, args.Position.Y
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
		label = core.DefaultWindowLabel
	}
	if err := geomCtrl.SetWindowPosition(label, x, y); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_position %q: %v", label, err)
	}
	return nil, nil
}

func (p *WindowPlugin) handleClose(_ context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowAction(payload, "close", func(label string) error {
		return p.controller.CloseWindow(label)
	})
}

func (p *WindowPlugin) handleStartDragging(_ context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowDragAction(payload, "start_dragging", func(ctrl WindowDragController, label string) error {
		return ctrl.StartDragging(label)
	})
}

func (p *WindowPlugin) handleToggleMaximize(_ context.Context, payload json.RawMessage) (any, error) {
	return p.handleWindowDragAction(payload, "toggle_maximize", func(ctrl WindowDragController, label string) error {
		return ctrl.ToggleMaximize(label)
	})
}

func (p *WindowPlugin) handleEmitTo(_ context.Context, payload json.RawMessage) (any, error) {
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

func (p *WindowPlugin) handleWindowDragAction(payload json.RawMessage, op string, fn func(ctrl WindowDragController, label string) error) (any, error) {
	label, err := decodeWindowLabel(payload)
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

func (p *WindowPlugin) handleWindowAction(payload json.RawMessage, op string, fn func(label string) error) (any, error) {
	label, err := decodeWindowLabel(payload)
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
