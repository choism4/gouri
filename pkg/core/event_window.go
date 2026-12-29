package core

// EventWindow is the native window that raised an event. An event for a
// destroyed window still has its original label, even if a different window
// now has that label. Window operations can fail after destruction.
type EventWindow interface {
	Label() string
	Title() (string, error)
	IsVisible() (bool, error)
	SetTitle(string) error
	Show() error
	Hide() error
	Center() error
	SetFocus() error
	Maximize() error
	Unmaximize() error
	Minimize() error
	Unminimize() error
	Close() error
	Destroy() error
	SetResizable(bool) error
	SetEnabled(bool) error
	SetDecorations(bool) error
	SetMaximizable(bool) error
	SetMinimizable(bool) error
	SetClosable(bool) error
	SetShadow(bool) error
	SetAlwaysOnTop(bool) error
	SetAlwaysOnBottom(bool) error
	SetVisibleOnAllWorkspaces(bool) error
	SetFullscreen(bool) error
	SetSkipTaskbar(bool) error
	SetContentProtected(bool) error
	SetFocusable(bool) error
	SetIgnoreCursorEvents(bool) error
	SetCursorVisible(bool) error
}

// MenuWindow is the window whose menu listener is being called.
// Emit has the same app-wide scope as Tauri's Emitter::emit.
type MenuWindow interface {
	EventWindow
	Emit(name string, payload any) error
}
