//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"context"
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// Window is the native parent of one or more webviews. It has its own
// event target even if a webview shares its label.
type Window interface {
	EventWindow
	RunOnMainThread(func()) error
	OnWindowEvent(func(WindowEvent)) uint32
	Events
	ScaleFactor() (float64, error)
	InnerPosition() (PhysicalPosition, error)
	OuterPosition() (PhysicalPosition, error)
	InnerSize() (PhysicalSize, error)
	OuterSize() (PhysicalSize, error)
	IsFocused() (bool, error)
	IsEnabled() (bool, error)
	IsResizable() (bool, error)
	IsMaximized() (bool, error)
	IsMinimized() (bool, error)
	IsDecorated() (bool, error)
	IsMaximizable() (bool, error)
	IsMinimizable() (bool, error)
	IsClosable() (bool, error)
	IsAlwaysOnTop() (bool, error)
	IsFullscreen() (bool, error)
	SetSize(WindowSize) error
	SetMinSize(WindowSize) error
	SetMaxSize(WindowSize) error
	SetPosition(WindowPosition) error
	SetBackgroundColor(*WindowColor) error
	Theme() (WindowTheme, error)
	SetTheme(*WindowTheme) error
	SetTitleBarStyle(TitleBarStyle) error
	SetSimpleFullscreen(bool) error
	SetCursorGrab(bool) error
	StartDragging() error
	SetBadgeCount(*int64) error
	SetBadgeLabel(*string) error
}

// Webview targets one document host, including a child of a window with
// several webviews. Position and size are in physical pixels.
type Webview interface {
	Events
	Label() string
	WindowLabel() string
	Window() Window
	Reparent(Window) error
	RunOnMainThread(func()) error
	OnWebviewEvent(func(WebviewEvent))
	URL() (string, error)
	ConvertFileSrc(path string, protocol *string) (string, error)
	CursorPosition() (PhysicalPositionF64, error)
	Bounds() (tauricmd.Rect, error)
	SetBounds(tauricmd.Rect) error
	Position() (PhysicalPosition, error)
	Size() (PhysicalSize, error)
	SetPosition(WindowPosition) error
	SetSize(WindowSize) error
	SetAutoResize(bool) error
	SetBackgroundColor(*WindowColor) error
	SetFocus() error
	Show() error
	Hide() error
	SetZoom(float64) error
	Navigate(string) error
	Reload() error
	Print() error
	Eval(string) error
	EvalWithCallback(string, func(string)) error
	ClearAllBrowsingData() error
	Close() error
}

func desktopWindow(owner any) *tauri.Window {
	switch w := desktopManager(owner).(type) {
	case *tauri.Window:
		return w
	case *tauri.WebviewWindow:
		return w.Window
	case *desktopadapter.ManagedWebviewWindow:
		return w.WebviewWindow.Window
	case *tauri.Webview:
		return w.Window()
	case commandWebview:
		return w.Webview.Window()
	}
	return nil
}

type commandWebview struct{ *tauri.Webview }

func (v commandWebview) Window() Window { return v.Webview.Window() }

func (v commandWebview) Reparent(window Window) error {
	target, ok := window.(*tauri.Window)
	if !ok || target == nil || v.Webview.AppHandle() != target.AppHandle() || v.GetWindow(target.Label()) != target {
		return errors.New("reparent: expected a live window of the same application")
	}
	if v.GetWebview(v.Label()) != v.Webview {
		return errors.New("reparent: webview is closed")
	}
	return v.Webview.Reparent(target)
}

func (v commandWebview) URL() (string, error) {
	u, err := v.Webview.URL()
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (v commandWebview) Navigate(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	return v.Webview.Navigate(u)
}

// These handles must be resolved from the command's actual document.
// A label alone may already identify a different window or page.
type commandDocument interface {
	CommandWindow() (*tauri.Window, error)
	CommandWebview() (*tauri.Webview, error)
	CommandWebviewWindow() (*tauri.WebviewWindow, error)
}

func invokingDocument(ctx context.Context) (commandDocument, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc, ok := ipc.ChannelSenderFromContext(ctx).(commandDocument)
	if !ok {
		return nil, errors.New("command has no desktop webview")
	}
	return doc, nil
}

// WindowFromContext resolves a tauri::Window command parameter. A child
// webview supplies its current parent, including after reparenting.
func WindowFromContext(ctx context.Context) (Window, error) {
	d, err := invokingDocument(ctx)
	if err != nil {
		return nil, err
	}
	win, err := d.CommandWindow()
	if err != nil {
		return nil, err
	}
	return win, nil
}

// WebviewFromContext resolves a tauri::Webview command parameter. Calling
// Eval on the returned handle affects only the invoking webview.
func WebviewFromContext(ctx context.Context) (Webview, error) {
	d, err := invokingDocument(ctx)
	if err != nil {
		return nil, err
	}
	view, err := d.CommandWebview()
	if err != nil {
		return nil, err
	}
	return commandWebview{view}, nil
}

// WebviewWindowFromContext resolves a tauri::WebviewWindow parameter.
// It fails if the invoking window contains a group of webviews.
func WebviewWindowFromContext(ctx context.Context) (WebviewWindow, error) {
	d, err := invokingDocument(ctx)
	if err != nil {
		return nil, err
	}
	win, err := d.CommandWebviewWindow()
	if err != nil {
		return nil, err
	}
	return &desktopadapter.ManagedWebviewWindow{WebviewWindow: win}, nil
}
