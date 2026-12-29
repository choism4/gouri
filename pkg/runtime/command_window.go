//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"context"
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// Window is the native parent of one or more webviews. It has its own
// event target even if a webview shares its label.
type Window interface {
	WindowControls
	SetTheme(*WindowTheme) error
	StartResizeDragging(ResizeDirection) error
}

// WebviewInspector controls the native developer tools for one webview.
// These operations are enabled in development and for applications built
// with the Tauri devtools feature. Otherwise the operations do nothing and
// IsDevtoolsOpen returns false.
type WebviewInspector interface {
	OpenDevtools()
	CloseDevtools()
	IsDevtoolsOpen() bool
}

// Webview targets one document host, including a child of a window with
// several webviews. Position and size are in physical pixels.
type Webview interface {
	NativeWebview
	WebviewCookies
	Events
	WebviewInspector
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

func windowHandle(w *tauri.Window) Window {
	if w == nil {
		return nil
	}
	return desktopadapter.WrapWindow(w)
}

func desktopWindow(owner any) *tauri.Window {
	switch w := desktopManager(owner).(type) {
	case desktopadapter.ManagedWindow:
		return w.Window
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

func (v commandWebview) Window() Window { return windowHandle(v.Webview.Window()) }

func (v commandWebview) Reparent(window Window) error {
	target := desktopWindow(window)
	if target == nil || v.Webview.AppHandle() != target.AppHandle() || v.GetWindow(target.Label()) != target {
		return errors.New("reparent: expected a live window of the same application")
	}
	if v.GetWebview(v.Label()) != v.Webview {
		return errors.New("reparent: webview is closed")
	}
	// Standalone Go hosts use the native child API and have no source
	// Cargo features. Preserve it when there is no imported application.
	if v.HasTauriConfig() {
		return v.Webview.ReparentForApp(target)
	}
	return v.Webview.Reparent(target)
}

func (v commandWebview) OpenDevtools() {
	if v.DevtoolsEnabled() {
		v.Webview.OpenDevtools()
	}
}
func (v commandWebview) CloseDevtools() {
	if v.DevtoolsEnabled() {
		v.Webview.CloseDevtools()
	}
}
func (v commandWebview) IsDevtoolsOpen() bool {
	return v.DevtoolsEnabled() && v.Webview.IsDevtoolsOpen()
}

func (v commandWebview) URL() (string, error) {
	return desktopadapter.WebviewURL(v.Webview)
}

func (v commandWebview) Navigate(raw string) error {
	return desktopadapter.NavigateWebview(v.Webview, raw)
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
	return windowHandle(win), nil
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
