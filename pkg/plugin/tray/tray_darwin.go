//go:build darwin

package tray

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsVariableStatusItemLength = float64(-1.0)
	nsEventMaskLeftMouseUp     = uintptr(1 << 2)
	nsEventMaskRightMouseUp    = uintptr(1 << 4)
	nsEventTypeRightMouseUp    = uintptr(4)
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
	target     pureobjc.ID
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
		target := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))

		state := &darwinTrayState{
			icon:       icon,
			statusItem: statusItem,
			target:     target,
		}
		darwinTrayMu.Lock()
		darwinTrayByTgt[target] = state
		darwinTrayByItem[uintptr(statusItem)] = state
		darwinTrayMu.Unlock()

		button := statusItem.Send(objc.Sel("button"))
		if button != 0 {
			if icon.Title() != "" {
				button.Send(objc.Sel("setTitle:"), objc.NSString(icon.Title()))
			}
			if icon.Tooltip() != "" {
				button.Send(objc.Sel("setToolTip:"), objc.NSString(icon.Tooltip()))
			}
			if data := icon.Icon(); len(data) > 0 {
				applyNSButtonImageOnMain(button, data, icon.IsIconAsTemplate())
			}
			button.Send(objc.Sel("setTarget:"), target)
			button.Send(objc.Sel("setAction:"), objc.Sel("gouriTrayIconClicked:"))
			button.Send(objc.Sel("sendActionOn:"), nsEventMaskLeftMouseUp|nsEventMaskRightMouseUp)
		}
		statusItem.Send(objc.Sel("setVisible:"), icon.IsVisible())
		handle = uintptr(statusItem)
	})
	if createErr != nil {
		return 0, createErr
	}

	if m := icon.Menu(); m != nil {
		_ = b.SetMenu(handle, m)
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
			return
		}
		applyNSButtonImageOnMain(button, data, template)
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
	objc.DispatchMainSync(func() {
		pureobjc.ID(handle).Send(objc.Sel("setMenu:"), pureobjc.ID(nsMenuHandle))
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
	img.Send(objc.Sel("setSize:"), objc.NSMakeSize(18, 18))
	button.Send(objc.Sel("setImage:"), img)
}

func ensureTrayTargetClass() (pureobjc.Class, error) {
	trayTargetOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			trayTargetErr = err
			return
		}
		cls, err := pureobjc.RegisterClass(
			"GouriTrayTarget",
			pureobjc.GetClass("NSObject"),
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("gouriTrayIconClicked:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) {
						objc.AutoreleasePool(func() {
							darwinTrayMu.RLock()
							state := darwinTrayByTgt[self]
							darwinTrayMu.RUnlock()
							if state == nil || state.icon == nil {
								return
							}
							btn := "Left"
							nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
							if nsApp != 0 {
								ev := nsApp.Send(objc.Sel("currentEvent"))
								if ev != 0 && objc.SendUintptr(ev, objc.Sel("type")) == nsEventTypeRightMouseUp {
									btn = "Right"
								}
							}
							go state.icon.DispatchClick(btn, "Up")
						})
					},
				},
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
