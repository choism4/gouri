//go:build darwin && !ios && !gouri_port

package tray

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/plugin/menu"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsVariableStatusItemLength = float64(-1.0)
	nsEventModifierFlagControl = uintptr(1 << 18)
	// NSViewWidthSizable | NSViewHeightSizable: the target view follows the button.
	nsViewSizable = uintptr(2 | 16)

	// NSTrackingArea options used by tray-icon for Enter/Move/Leave events.
	nsTrackingMouseEnteredAndExited = uintptr(0x01)
	nsTrackingMouseMoved            = uintptr(0x02)
	nsTrackingActiveAlways          = uintptr(0x80)
	nsTrackingInVisibleRect         = uintptr(0x200)
	nsImageLeft                     = uintptr(2)

	// trayMaxIconHeight matches tray-icon's MAX_ICON_HEIGHT (logical points).
	trayMaxIconHeight = 22.0
)

var (
	trayTargetOnce sync.Once
	trayTargetCls  pureobjc.Class
	trayTargetErr  error

	darwinTrayMu     sync.RWMutex
	darwinTrayByTgt  = make(map[pureobjc.ID]*darwinTrayState)
	darwinTrayByItem = make(map[uintptr]*darwinTrayState)
)

type darwinTrayState struct {
	icon       *TrayIcon
	statusItem pureobjc.ID
	// target is the GouriTrayTarget view laid over the status bar button, as tray-icon
	// does: mouse events land on it, so both buttons report Down and Up.
	target pureobjc.ID
	// menu is the retained NSMenu shown on click. It is deliberately not installed as
	// NSStatusItem.menu: a status item with a permanent menu swallows every click, so
	// no tray Click events would ever reach the app and showMenuOnLeftClick=false would
	// be ignored. Like tray-icon, the menu is attached only for the duration of a click.
	// Only touched on the main thread.
	menu pureobjc.ID
	// trackingArea is the retained NSTrackingArea on target that reports
	// Enter/Move/Leave. Only touched on the main thread.
	trackingArea pureobjc.ID
}

type darwinBackend struct{}

func defaultBackend() Backend {
	return &darwinBackend{}
}

func (b *darwinBackend) Create(icon *TrayIcon) (uintptr, error) {
	if icon == nil {
		return 0, fmt.Errorf("tray icon must not be nil")
	}
	if err := objc.LoadFrameworks(); err != nil {
		return 0, err
	}

	var handle uintptr
	var createErr error
	objc.DispatchMainSync(func() {
		statusBarCls := pureobjc.ID(objc.Class("NSStatusBar"))
		if statusBarCls == 0 {
			createErr = fmt.Errorf("AppKit NSStatusBar class unavailable")
			return
		}
		statusBar := statusBarCls.Send(objc.Sel("systemStatusBar"))
		if statusBar == 0 {
			createErr = fmt.Errorf("NSStatusBar.systemStatusBar returned nil")
			return
		}
		statusItem := pureobjc.Send[pureobjc.ID](statusBar, objc.Sel("statusItemWithLength:"), nsVariableStatusItemLength)
		if statusItem == 0 {
			createErr = fmt.Errorf("NSStatusBar.statusItemWithLength: returned nil")
			return
		}
		objc.Retain(statusItem)

		cls, err := ensureTrayTargetClass()
		if err != nil {
			statusBar.Send(objc.Sel("removeStatusItem:"), statusItem)
			objc.Release(statusItem)
			createErr = err
			return
		}
		button := statusItem.Send(objc.Sel("button"))
		if button == 0 {
			statusBar.Send(objc.Sel("removeStatusItem:"), statusItem)
			objc.Release(statusItem)
			createErr = fmt.Errorf("NSStatusItem has no button")
			return
		}
		target := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithFrame:"), objc.SendRect(button, objc.Sel("bounds")))

		state := &darwinTrayState{
			icon:       icon,
			statusItem: statusItem,
			target:     target,
		}
		darwinTrayMu.Lock()
		darwinTrayByTgt[target] = state
		darwinTrayByItem[uintptr(statusItem)] = state
		darwinTrayMu.Unlock()

		if icon.Title() != "" {
			button.Send(objc.Sel("setTitle:"), objc.NSString(icon.Title()))
		}
		if icon.Tooltip() != "" {
			button.Send(objc.Sel("setToolTip:"), objc.NSString(icon.Tooltip()))
		}
		if data := icon.Icon(); len(data) > 0 {
			applyNSButtonImageOnMain(button, data, icon.IsIconAsTemplate())
		}
		target.Send(objc.Sel("setWantsLayer:"), true)
		target.Send(objc.Sel("setAutoresizingMask:"), nsViewSizable)
		button.Send(objc.Sel("addSubview:"), target)
		fitTrayTargetOnMain(state)
		// Mouse clicks land on the target view, but VoiceOver and other assistive apps
		// press the button itself, which only runs its action (as in tray-icon).
		button.Send(objc.Sel("setTarget:"), target)
		button.Send(objc.Sel("setAction:"), objc.Sel("gouriTrayAccessibilityPress:"))
		state.trackingArea = installTrayTrackingAreaOnMain(target)
		statusItem.Send(objc.Sel("setVisible:"), icon.IsVisible())
		handle = uintptr(statusItem)
	})
	if createErr != nil {
		return 0, createErr
	}

	if m := icon.Menu(); m != nil {
		if err := b.SetMenu(handle, m); err != nil {
			_ = b.Remove(handle)
			return 0, fmt.Errorf("attach tray menu: %w", err)
		}
	}
	return handle, nil
}

func (b *darwinBackend) SetTitle(handle uintptr, title string) error {
	if handle == 0 {
		return nil
	}
	objc.DispatchMainSync(func() {
		button := pureobjc.ID(handle).Send(objc.Sel("button"))
		if button != 0 {
			button.Send(objc.Sel("setTitle:"), objc.NSString(title))
		}
		fitTrayTargetForItemOnMain(handle)
	})
	return nil
}

func (b *darwinBackend) SetTooltip(handle uintptr, tooltip string) error {
	if handle == 0 {
		return nil
	}
	objc.DispatchMainSync(func() {
		button := pureobjc.ID(handle).Send(objc.Sel("button"))
		if button != 0 {
			button.Send(objc.Sel("setToolTip:"), objc.NSString(tooltip))
		}
	})
	return nil
}

func (b *darwinBackend) SetIcon(handle uintptr, pngBytes []byte, template bool) error {
	if handle == 0 {
		return nil
	}
	data := append([]byte(nil), pngBytes...)
	objc.DispatchMainSync(func() {
		button := pureobjc.ID(handle).Send(objc.Sel("button"))
		if button == 0 {
			return
		}
		if len(data) == 0 {
			button.Send(objc.Sel("setImage:"), pureobjc.ID(0))
		} else {
			applyNSButtonImageOnMain(button, data, template)
		}
		fitTrayTargetForItemOnMain(handle)
	})
	return nil
}

func (b *darwinBackend) SetIconAsTemplate(handle uintptr, template bool) error {
	if handle == 0 {
		return nil
	}
	objc.DispatchMainSync(func() {
		button := pureobjc.ID(handle).Send(objc.Sel("button"))
		if button == 0 {
			return
		}
		img := button.Send(objc.Sel("image"))
		if img != 0 {
			img.Send(objc.Sel("setTemplate:"), template)
		}
	})
	return nil
}

func (b *darwinBackend) SetMenu(handle uintptr, m *menu.Menu) error {
	if handle == 0 {
		return nil
	}
	var nsMenuHandle uintptr
	if m != nil {
		var err error
		nsMenuHandle, err = m.NativeHandle()
		if err != nil {
			return err
		}
	}
	darwinTrayMu.RLock()
	state := darwinTrayByItem[handle]
	darwinTrayMu.RUnlock()
	if state == nil {
		return fmt.Errorf("tray status item %#x is not registered", handle)
	}
	objc.DispatchMainSync(func() {
		next := pureobjc.ID(nsMenuHandle)
		if next != 0 {
			objc.Retain(next)
		}
		if state.menu != 0 {
			objc.Release(state.menu)
		}
		state.menu = next
	})
	return nil
}

func (b *darwinBackend) SetVisible(handle uintptr, visible bool) error {
	if handle == 0 {
		return nil
	}
	objc.DispatchMainSync(func() {
		pureobjc.ID(handle).Send(objc.Sel("setVisible:"), visible)
	})
	return nil
}

func (b *darwinBackend) Remove(handle uintptr) error {
	if handle == 0 {
		return nil
	}
	darwinTrayMu.Lock()
	state := darwinTrayByItem[handle]
	delete(darwinTrayByItem, handle)
	if state != nil && state.target != 0 {
		delete(darwinTrayByTgt, state.target)
	}
	darwinTrayMu.Unlock()

	objc.DispatchMainSync(func() {
		statusBar := pureobjc.ID(objc.Class("NSStatusBar")).Send(objc.Sel("systemStatusBar"))
		if statusBar != 0 {
			statusBar.Send(objc.Sel("removeStatusItem:"), pureobjc.ID(handle))
		}
		if button := pureobjc.ID(handle).Send(objc.Sel("button")); button != 0 {
			button.Send(objc.Sel("setTarget:"), pureobjc.ID(0))
		}
		if state != nil && state.target != 0 {
			if state.trackingArea != 0 {
				// The tracking area's owner is weak; detach it before the target goes.
				state.target.Send(objc.Sel("removeTrackingArea:"), state.trackingArea)
			}
			state.target.Send(objc.Sel("removeFromSuperview"))
		}
		if state != nil && state.trackingArea != 0 {
			objc.Release(state.trackingArea)
			state.trackingArea = 0
		}
		if state != nil && state.menu != 0 {
			objc.Release(state.menu)
			state.menu = 0
		}
		if state != nil && state.target != 0 {
			objc.Release(state.target)
		}
		objc.Release(pureobjc.ID(handle))
	})
	return nil
}

func applyNSButtonImageOnMain(button pureobjc.ID, data []byte, template bool) {
	imgCls := pureobjc.ID(objc.Class("NSImage"))
	if imgCls == 0 || len(data) == 0 {
		return
	}
	nsData := objc.NSData(data)
	img := imgCls.Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), nsData)
	if img == 0 {
		return
	}
	defer objc.Release(img)
	img.Send(objc.Sel("setTemplate:"), template)
	w, h := trayIconSize(objc.SendSize(img, objc.Sel("size")))
	img.Send(objc.Sel("setSize:"), objc.NSMakeSize(w, h))
	button.Send(objc.Sel("setImage:"), img)
	// Keep the image to the left of an optional title, as tray-icon does.
	button.Send(objc.Sel("setImagePosition:"), nsImageLeft)
}

// trayIconSize keeps the image's aspect ratio and only scales it down when it is taller
// than the menu bar allows (tray-icon's to_nsimage with MAX_ICON_HEIGHT).
func trayIconSize(size objc.NSSize) (float64, float64) {
	w, h := size.Width, size.Height
	if w <= 0 || h <= 0 {
		return trayMaxIconHeight, trayMaxIconHeight
	}
	if h > trayMaxIconHeight {
		w /= h / trayMaxIconHeight
		h = trayMaxIconHeight
	}
	return w, h
}

// fitTrayTargetOnMain sizes the target view to the button, which changes size with
// its title and image (tray-icon's update_dimensions).
func fitTrayTargetOnMain(state *darwinTrayState) {
	if state == nil || state.target == 0 {
		return
	}
	if button := state.statusItem.Send(objc.Sel("button")); button != 0 {
		state.target.Send(objc.Sel("setFrame:"), objc.SendRect(button, objc.Sel("bounds")))
	}
}

func fitTrayTargetForItemOnMain(handle uintptr) {
	darwinTrayMu.RLock()
	state := darwinTrayByItem[handle]
	darwinTrayMu.RUnlock()
	fitTrayTargetOnMain(state)
}

// handleTrayMouseOnMain handles one mouse event on the target view the way
// tray-icon's TrayTarget does: report Click with the button and Down/Up state, and on
// a press either show the tray menu or highlight the button.
func handleTrayMouseOnMain(state *darwinTrayState, event pureobjc.ID, button, buttonState string) {
	nsButton := state.statusItem.Send(objc.Sel("button"))
	if buttonState == "Up" && button == "Left" && nsButton != 0 {
		nsButton.Send(objc.Sel("highlight:"), false)
	}
	pos, rect := trayEventGeometryOnMain(nsButton)
	icon := state.icon
	icon.enqueueEvent(icon.clickEvent(button, buttonState, pos, rect))
	if buttonState != "Down" || button == "Middle" {
		return
	}
	menuButton := button
	if button == "Left" && event != 0 && objc.SendUintptr(event, objc.Sel("modifierFlags"))&nsEventModifierFlagControl != 0 {
		// AppKit treats Control-click as a request for the contextual menu.
		menuButton = "Right"
	}
	wantsMenu := menuButton == "Right" || icon.ShowMenuOnLeftClick()
	if !(wantsMenu && showTrayMenuOnMain(state)) && nsButton != 0 {
		nsButton.Send(objc.Sel("highlight:"), true)
	}
}

// showTrayMenuOnMain opens the tray menu under the icon by attaching it to the status
// item just for one performClick: (tray-icon's show_tray_menu) and reports whether
// there was a menu to show.
func showTrayMenuOnMain(state *darwinTrayState) bool {
	button := state.statusItem.Send(objc.Sel("button"))
	if state.menu == 0 || button == 0 || objc.SendUintptr(state.menu, objc.Sel("numberOfItems")) == 0 {
		return false
	}
	// Hold our own reference: performClick: runs the menu's tracking loop, during
	// which the app may replace or remove the tray menu.
	trayMenu := objc.Retain(state.menu)
	state.statusItem.Send(objc.Sel("setMenu:"), trayMenu)
	button.Send(objc.Sel("performClick:"), pureobjc.ID(0))
	state.statusItem.Send(objc.Sel("setMenu:"), pureobjc.ID(0))
	objc.Release(trayMenu)
	return true
}

// installTrayTrackingAreaOnMain adds the NSTrackingArea that makes AppKit send
// mouseEntered:/mouseMoved:/mouseExited: to the target view, with the same options as
// tray-icon. The returned area is retained.
func installTrayTrackingAreaOnMain(target pureobjc.ID) pureobjc.ID {
	cls := pureobjc.ID(objc.Class("NSTrackingArea"))
	if cls == 0 || target == 0 {
		return 0
	}
	opts := nsTrackingMouseEnteredAndExited | nsTrackingMouseMoved | nsTrackingActiveAlways | nsTrackingInVisibleRect
	// NSTrackingInVisibleRect makes AppKit ignore the rect and track the visible bounds.
	area := cls.Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithRect:options:owner:userInfo:"),
		objc.NSRect{}, opts, target, pureobjc.ID(0),
	)
	if area == 0 {
		return 0
	}
	target.Send(objc.Sel("addTrackingArea:"), area)
	return area
}

// handleTrayPointerOnMain reports an Enter/Move/Leave tracking event for the icon.
func handleTrayPointerOnMain(state *darwinTrayState, kind EventType) {
	pos, rect := trayEventGeometryOnMain(state.statusItem.Send(objc.Sel("button")))
	state.icon.enqueueEvent(state.icon.pointerEvent(kind, pos, rect))
}

// trayEventGeometryOnMain returns the cursor position and the icon rectangle in
// physical pixels with a top-left screen origin, matching tray-icon's TrayIconEvent.
func trayEventGeometryOnMain(button pureobjc.ID) (*Position, *Rect) {
	if button == 0 {
		return nil, nil
	}
	win := button.Send(objc.Sel("window"))
	if win == 0 {
		return nil, nil
	}
	scale := objc.SendFloat64(win, objc.Sel("backingScaleFactor"))
	if scale <= 0 {
		scale = 1
	}
	screenHeight := primaryScreenHeightOnMain()
	frame := objc.SendRect(win, objc.Sel("frame"))
	rect := &Rect{
		Position: Position{
			X: frame.Origin.X * scale,
			Y: (screenHeight - frame.Origin.Y - frame.Size.Height) * scale,
		},
		Size: Size{Width: frame.Size.Width * scale, Height: frame.Size.Height * scale},
	}
	var pos *Position
	if nsEventCls := pureobjc.ID(objc.Class("NSEvent")); nsEventCls != 0 {
		loc := objc.SendPoint(nsEventCls, objc.Sel("mouseLocation"))
		pos = &Position{X: loc.X * scale, Y: (screenHeight - loc.Y) * scale}
	}
	return pos, rect
}

// primaryScreenHeightOnMain returns the height of the screen holding the menu bar,
// which anchors AppKit's bottom-left global coordinate space.
func primaryScreenHeightOnMain() float64 {
	screens := pureobjc.ID(objc.Class("NSScreen")).Send(objc.Sel("screens"))
	if screens == 0 || objc.SendUintptr(screens, objc.Sel("count")) == 0 {
		return 0
	}
	primary := screens.Send(objc.Sel("objectAtIndex:"), uintptr(0))
	return objc.SendRect(primary, objc.Sel("frame")).Size.Height
}

func trayStateForTarget(self pureobjc.ID) *darwinTrayState {
	darwinTrayMu.RLock()
	state := darwinTrayByTgt[self]
	darwinTrayMu.RUnlock()
	if state == nil || state.icon == nil {
		return nil
	}
	return state
}

// trayPointerMethod builds a GouriTrayTarget method that forwards one NSTrackingArea
// callback as a tray pointer event.
func trayPointerMethod(sel string, kind EventType) pureobjc.MethodDef {
	return pureobjc.MethodDef{
		Cmd: objc.Sel(sel),
		Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _event pureobjc.ID) {
			objc.AutoreleasePool(func() {
				if state := trayStateForTarget(self); state != nil {
					handleTrayPointerOnMain(state, kind)
				}
			})
		},
	}
}

// trayMouseMethod builds a GouriTrayTarget mouse handler. For otherMouseDown:/Up:
// only button number 2 (middle) is reported, as in tray-icon.
func trayMouseMethod(sel, button, buttonState string) pureobjc.MethodDef {
	return pureobjc.MethodDef{
		Cmd: objc.Sel(sel),
		Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, event pureobjc.ID) {
			objc.AutoreleasePool(func() {
				state := trayStateForTarget(self)
				if state == nil {
					return
				}
				if button == "Middle" && (event == 0 || objc.SendUintptr(event, objc.Sel("buttonNumber")) != 2) {
					return
				}
				handleTrayMouseOnMain(state, event, button, buttonState)
			})
		},
	}
}

func ensureTrayTargetClass() (pureobjc.Class, error) {
	trayTargetOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			trayTargetErr = err
			return
		}
		cls, err := pureobjc.RegisterClass(
			"GouriTrayTarget",
			pureobjc.GetClass("NSView"),
			nil,
			nil,
			[]pureobjc.MethodDef{
				trayMouseMethod("mouseDown:", "Left", "Down"),
				trayMouseMethod("mouseUp:", "Left", "Up"),
				trayMouseMethod("rightMouseDown:", "Right", "Down"),
				trayMouseMethod("rightMouseUp:", "Right", "Up"),
				trayMouseMethod("otherMouseDown:", "Middle", "Down"),
				trayMouseMethod("otherMouseUp:", "Middle", "Up"),
				{
					// The button's action, run only by assistive apps pressing it.
					Cmd: objc.Sel("gouriTrayAccessibilityPress:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) {
						objc.AutoreleasePool(func() {
							if state := trayStateForTarget(self); state != nil && state.icon.ShowMenuOnLeftClick() {
								showTrayMenuOnMain(state)
							}
						})
					},
				},
				trayPointerMethod("mouseEntered:", EventEnter),
				trayPointerMethod("mouseMoved:", EventMove),
				trayPointerMethod("mouseExited:", EventLeave),
			},
		)
		if err != nil {
			trayTargetErr = fmt.Errorf("register GouriTrayTarget: %w", err)
			return
		}
		trayTargetCls = cls
	})
	return trayTargetCls, trayTargetErr
}
