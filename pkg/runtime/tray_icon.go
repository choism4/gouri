//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/pkg/core"
)

// TrayIconOptions describes a Tauri tray created by the backend. A nil ID
// asks the native builder for an ID. Nil click options use the native
// defaults. The icon may be omitted, taken from the application, or
// supplied as PNG or ICO bytes.
type TrayIconOptions struct {
	ID                                        *string
	Menu                                      *AppMenu
	DefaultWindowIcon                         bool
	IconData                                  []byte
	IconAsTemplate                            bool
	Title, Tooltip                            *string
	AutosaveName                              *string
	ShowMenuOnLeftClick, ShowMenuOnRightClick *bool
	// As in TrayIconBuilder::on_menu_event, this listens for all menu
	// items in the app. It stays registered when the tray is removed.
	OnMenuEvent MenuEventHandler
	// Only events for this icon are delivered here. Linux does not
	// report tray clicks and pointer movements.
	OnTrayIconEvent TrayIconEventHandler
}

// TrayIconEvent keeps Tauri's event variants and JSON representation.
type TrayIconEvent = tauri.TrayIconEvent

const (
	TrayIconEventClick       = tauri.TrayIconEventClick
	TrayIconEventDoubleClick = tauri.TrayIconEventDoubleClick
	TrayIconEventEnter       = tauri.TrayIconEventEnter
	TrayIconEventMove        = tauri.TrayIconEventMove
	TrayIconEventLeave       = tauri.TrayIconEventLeave
	MouseButtonLeft          = tauri.MouseButtonLeft
	MouseButtonRight         = tauri.MouseButtonRight
	MouseButtonMiddle        = tauri.MouseButtonMiddle
	MouseButtonStateUp       = tauri.MouseButtonStateUp
	MouseButtonStateDown     = tauri.MouseButtonStateDown
)

// AddTrayIcon mirrors TrayIconBuilder::build followed by dropping the
// returned handle. The application still owns the resource. A page can
// find it with TrayIcon.getById and remove it with TrayIcon.removeById.
// Call it from WithSetup to run after configured icons and windows.
func AddTrayIcon(app core.App, opts TrayIconOptions) error {
	h, err := trayAppHandle(app)
	if err != nil {
		return err
	}
	return addTrayIcon(h, opts)
}

func addTrayIcon(h *tauri.AppHandle, opts TrayIconOptions) error {
	var b *tauri.TrayIconBuilder
	if opts.ID != nil {
		b = tauri.NewTrayIconBuilderWithID(*opts.ID)
	} else {
		b = tauri.NewTrayIconBuilder()
	}
	defer b.Close()
	if opts.DefaultWindowIcon {
		if opts.IconData != nil {
			return errors.New("tray icon: choose either DefaultWindowIcon or IconData")
		}
		icon := h.DefaultWindowIcon()
		if icon == nil {
			return errors.New("tray icon: missing default window icon")
		}
		b.Icon(image.New(icon.RGBA, icon.Width, icon.Height))
	} else if opts.IconData != nil {
		icon, err := image.FromBytes(opts.IconData)
		if err != nil {
			return fmt.Errorf("tray icon: %w", err)
		}
		b.Icon(icon)
	}
	b.IconAsTemplate(opts.IconAsTemplate)
	if menu := opts.Menu; menu != nil {
		bar, err := desktopadapter.BuildAppMenu(h, *menu)
		if err != nil {
			return fmt.Errorf("tray menu: %w", err)
		}
		b.Menu(bar)
		bar.Close()
	}
	if s := opts.Title; s != nil {
		b.Title(*s)
	}
	if s := opts.Tooltip; s != nil {
		b.Tooltip(*s)
	}
	if s := opts.AutosaveName; s != nil {
		b.AutosaveName(*s)
	}
	if v := opts.ShowMenuOnLeftClick; v != nil {
		b.ShowMenuOnLeftClick(*v)
	}
	if v := opts.ShowMenuOnRightClick; v != nil {
		b.ShowMenuOnRightClick(*v)
	}
	if fn := opts.OnMenuEvent; fn != nil {
		b.OnMenuEvent(nativeMenuHandler(fn))
	}
	if fn := opts.OnTrayIconEvent; fn != nil {
		b.OnTrayIconEvent(func(icon *tauri.TrayIcon, e tauri.TrayIconEvent) { fn(menuApp{icon.AppHandle()}, e) })
	}
	t, err := b.Build(h)
	if err != nil {
		return fmt.Errorf("tray icon: %w", err)
	}
	t.Close()
	return nil
}

func trayAppHandle(app core.App) (*tauri.AppHandle, error) {
	a, ok := app.(interface{ TauriHandle() any })
	if !ok || a == nil {
		return nil, errors.New("tray icon: expected a desktop application")
	}
	h, _ := a.TauriHandle().(*tauri.AppHandle)
	if h == nil {
		return nil, errors.New("tray icon: application is not running")
	}
	return h, nil
}

func nativeTrayHandler(fn TrayIconEventHandler) func(*tauri.AppHandle, tauri.TrayIconEvent) {
	return func(h *tauri.AppHandle, e tauri.TrayIconEvent) { fn(menuApp{h}, e) }
}

// OnTrayIconEvent registers a global tray listener at the point of the
// call. Listeners added in setup follow the builder's listeners.
func OnTrayIconEvent(app core.App, fn TrayIconEventHandler) error {
	if fn == nil {
		return errors.New("tray event: missing handler")
	}
	h, err := trayAppHandle(app)
	if err != nil {
		return err
	}
	h.OnTrayIconEvent(nativeTrayHandler(fn))
	return nil
}
