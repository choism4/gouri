//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Some supplies a Rust Some(value) to a pointer parameter such as a
// badge count. A nil parameter corresponds to None.
func Some[T any](value T) *T { return &value }

// WindowControls are the operations shared by a native Window and a
// WebviewWindow. A child webview can use its current parent via Window().
type WindowControls interface {
	NativeWindowHandles
	EventWindow
	Events
	// OnMenuEvent replaces the menu listener for this label. It runs
	// after the app listeners and can also receive app-wide menu events.
	OnMenuEvent(func(MenuWindow, string))
	// Window menus are native on Windows and Linux. On macOS the app
	// owns the visible menu bar.
	SetMenu(AppMenu) error
	RemoveMenu() error
	HideMenu() error
	ShowMenu() error
	IsMenuVisible() (bool, error)
	RunOnMainThread(func()) error
	// OnWindowEvent listens on this window until it is destroyed.
	OnWindowEvent(func(WindowEvent)) uint32
	// A monitor lookup can succeed with no matching display.
	CurrentMonitor() (*Monitor, error)
	PrimaryMonitor() (*Monitor, error)
	MonitorFromPoint(x, y float64) (*Monitor, error)
	AvailableMonitors() ([]Monitor, error)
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
	SetSizeConstraints(WindowSizeConstraints) error
	SetPosition(WindowPosition) error
	SetBackgroundColor(*WindowColor) error
	Theme() (WindowTheme, error)
	SetTitleBarStyle(TitleBarStyle) error
	SetEffects(*WindowEffectsConfig) error
	SetIcon(WindowIcon) error
	// SetOverlayIcon(nil) removes the Windows taskbar overlay.
	SetOverlayIcon(WindowIcon) error
	SetSimpleFullscreen(bool) error
	SetFullscreenOnMonitor(PhysicalPositionF64) error
	// CursorPosition uses screen coordinates. SetCursorPosition takes
	// a physical or logical position relative to this window.
	CursorPosition() (PhysicalPositionF64, error)
	SetCursorPosition(WindowPosition) error
	SetCursorGrab(bool) error
	SetCursorIcon(CursorIcon) error
	StartDragging() error
	SetBadgeCount(*int64) error
	SetBadgeLabel(*string) error
	SetProgressBar(ProgressBarState) error
	RequestUserAttention(*UserAttentionType) error
}

// WindowSizeConstraints accepts LogicalUnit and PhysicalUnit independently
// on each axis. An omitted field clears that limit.
type WindowSizeConstraints = rt.WindowSizeConstraints
type PixelUnit = dpi.PixelUnit

// LogicalUnit scales with the window's screen.
func LogicalUnit(value float64) PixelUnit {
	return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: value}}
}

// PhysicalUnit specifies a fixed number of physical pixels.
func PhysicalUnit(value int32) PixelUnit {
	return dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: value}}
}

// ProgressBarState leaves an unspecified status or progress up to the
// platform. A progress value of zero is distinct from an absent value.
type ProgressBarState = tauri.ProgressBarState
type ProgressBarStatus = rt.ProgressBarStatus

const (
	ProgressBarStatusNone          = rt.ProgressBarStatusNone
	ProgressBarStatusNormal        = rt.ProgressBarStatusNormal
	ProgressBarStatusIndeterminate = rt.ProgressBarStatusIndeterminate
	ProgressBarStatusPaused        = rt.ProgressBarStatusPaused
	ProgressBarStatusError         = rt.ProgressBarStatusError
)

// UserAttentionType is passed by address. Pass nil to cancel a request.
type UserAttentionType = rt.UserAttentionType

const (
	UserAttentionTypeCritical      = rt.UserAttentionTypeCritical
	UserAttentionTypeInformational = rt.UserAttentionTypeInformational
)

// CursorIcon is the cursor shown over a window.
type CursorIcon = rt.CursorIcon

const (
	CursorIconDefault      = rt.CursorIconDefault
	CursorIconCrosshair    = rt.CursorIconCrosshair
	CursorIconHand         = rt.CursorIconHand
	CursorIconArrow        = rt.CursorIconArrow
	CursorIconMove         = rt.CursorIconMove
	CursorIconText         = rt.CursorIconText
	CursorIconWait         = rt.CursorIconWait
	CursorIconHelp         = rt.CursorIconHelp
	CursorIconProgress     = rt.CursorIconProgress
	CursorIconNotAllowed   = rt.CursorIconNotAllowed
	CursorIconContextMenu  = rt.CursorIconContextMenu
	CursorIconCell         = rt.CursorIconCell
	CursorIconVerticalText = rt.CursorIconVerticalText
	CursorIconAlias        = rt.CursorIconAlias
	CursorIconCopy         = rt.CursorIconCopy
	CursorIconNoDrop       = rt.CursorIconNoDrop
	CursorIconGrab         = rt.CursorIconGrab
	CursorIconGrabbing     = rt.CursorIconGrabbing
	CursorIconAllScroll    = rt.CursorIconAllScroll
	CursorIconZoomIn       = rt.CursorIconZoomIn
	CursorIconZoomOut      = rt.CursorIconZoomOut
	CursorIconEResize      = rt.CursorIconEResize
	CursorIconNResize      = rt.CursorIconNResize
	CursorIconNeResize     = rt.CursorIconNeResize
	CursorIconNwResize     = rt.CursorIconNwResize
	CursorIconSResize      = rt.CursorIconSResize
	CursorIconSeResize     = rt.CursorIconSeResize
	CursorIconSwResize     = rt.CursorIconSwResize
	CursorIconWResize      = rt.CursorIconWResize
	CursorIconEwResize     = rt.CursorIconEwResize
	CursorIconNsResize     = rt.CursorIconNsResize
	CursorIconNeswResize   = rt.CursorIconNeswResize
	CursorIconNwseResize   = rt.CursorIconNwseResize
	CursorIconColResize    = rt.CursorIconColResize
	CursorIconRowResize    = rt.CursorIconRowResize
)

// ParseCursorIcon follows Tauri's cursor name handling, including the
// default cursor for an unrecognized name.
func ParseCursorIcon(name string) CursorIcon { return rt.ParseCursorIcon(name) }

// ResizeDirection specifies the edge or corner dragged on a native window.
type ResizeDirection = rt.ResizeDirection

const (
	ResizeDirectionEast      = rt.ResizeDirectionEast
	ResizeDirectionNorth     = rt.ResizeDirectionNorth
	ResizeDirectionNorthEast = rt.ResizeDirectionNorthEast
	ResizeDirectionNorthWest = rt.ResizeDirectionNorthWest
	ResizeDirectionSouth     = rt.ResizeDirectionSouth
	ResizeDirectionSouthEast = rt.ResizeDirectionSouthEast
	ResizeDirectionSouthWest = rt.ResizeDirectionSouthWest
	ResizeDirectionWest      = rt.ResizeDirectionWest
)

// WindowEffectsConfig tries the requested effects in order on platforms
// that support them. Use nil to clear previously applied effects.
type WindowEffectsConfig = tauriutils.WindowEffectsConfig
type WindowEffect = tauriutils.WindowEffect
type WindowEffectState = tauriutils.WindowEffectState

const (
	WindowEffectAppearanceBased       = tauriutils.WindowEffectAppearanceBased
	WindowEffectLight                 = tauriutils.WindowEffectLight
	WindowEffectDark                  = tauriutils.WindowEffectDark
	WindowEffectMediumLight           = tauriutils.WindowEffectMediumLight
	WindowEffectUltraDark             = tauriutils.WindowEffectUltraDark
	WindowEffectTitlebar              = tauriutils.WindowEffectTitlebar
	WindowEffectSelection             = tauriutils.WindowEffectSelection
	WindowEffectMenu                  = tauriutils.WindowEffectMenu
	WindowEffectPopover               = tauriutils.WindowEffectPopover
	WindowEffectSidebar               = tauriutils.WindowEffectSidebar
	WindowEffectHeaderView            = tauriutils.WindowEffectHeaderView
	WindowEffectSheet                 = tauriutils.WindowEffectSheet
	WindowEffectWindowBackground      = tauriutils.WindowEffectWindowBackground
	WindowEffectHudWindow             = tauriutils.WindowEffectHudWindow
	WindowEffectFullScreenUI          = tauriutils.WindowEffectFullScreenUI
	WindowEffectTooltip               = tauriutils.WindowEffectTooltip
	WindowEffectContentBackground     = tauriutils.WindowEffectContentBackground
	WindowEffectUnderWindowBackground = tauriutils.WindowEffectUnderWindowBackground
	WindowEffectUnderPageBackground   = tauriutils.WindowEffectUnderPageBackground
	WindowEffectLiquidGlassRegular    = tauriutils.WindowEffectLiquidGlassRegular
	WindowEffectLiquidGlassClear      = tauriutils.WindowEffectLiquidGlassClear
	WindowEffectMica                  = tauriutils.WindowEffectMica
	WindowEffectMicaDark              = tauriutils.WindowEffectMicaDark
	WindowEffectMicaLight             = tauriutils.WindowEffectMicaLight
	WindowEffectTabbed                = tauriutils.WindowEffectTabbed
	WindowEffectTabbedDark            = tauriutils.WindowEffectTabbedDark
	WindowEffectTabbedLight           = tauriutils.WindowEffectTabbedLight
	WindowEffectBlur                  = tauriutils.WindowEffectBlur
	WindowEffectAcrylic               = tauriutils.WindowEffectAcrylic
)

const (
	WindowEffectStateFollowsWindowActiveState = tauriutils.WindowEffectStateFollowsWindowActiveState
	WindowEffectStateActive                   = tauriutils.WindowEffectStateActive
	WindowEffectStateInactive                 = tauriutils.WindowEffectStateInactive
)

// WindowIcon is an RGBA image such as an *Image returned by NewImage.
type WindowIcon = desktopadapter.WindowIcon

// SetWindowIcon updates the icon of the supplied window or a webview's
// parent. The caller retains the image.
func SetWindowIcon(owner any, icon *Image) error {
	w := desktopWindow(owner)
	if w == nil {
		return errors.New("window icon: missing desktop window")
	}
	if icon == nil {
		return errors.New("window icon: missing image")
	}
	return w.SetIcon(icon.native)
}

// SetWindowOverlayIcon sets the taskbar overlay on Windows. Pass nil to
// remove the overlay.
func SetWindowOverlayIcon(owner any, icon *Image) error {
	w := desktopWindow(owner)
	if w == nil {
		return errors.New("window overlay icon: missing desktop window")
	}
	return w.SetOverlayIcon(nativeImage(icon))
}
