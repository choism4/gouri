//go:build darwin

package darwin

import (
	"errors"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// ShowApp is @tauri-apps/api/app show(): NSApp unhide: (tao), which shows
// the application's windows again without focusing a particular one.
func (a *App) ShowApp() error {
	objc.DispatchMainSync(func() { sharedApplication().Send(objc.Sel("unhide:"), uintptr(0)) })
	return nil
}

// HideApp is @tauri-apps/api/app hide(): NSApp hide: (tao).
func (a *App) HideApp() error {
	objc.DispatchMainSync(func() { sharedApplication().Send(objc.Sel("hide:"), uintptr(0)) })
	return nil
}

// IsAppHidden reports NSApp isHidden.
func (a *App) IsAppHidden() bool {
	var hidden bool
	objc.DispatchMainSync(func() { hidden = objc.SendBool(sharedApplication(), objc.Sel("isHidden")) })
	return hidden
}

// SetDockVisibility is setDockVisibility: the Dock icon follows the
// activation policy, regular when visible and accessory when hidden, as
// tao does.
func (a *App) SetDockVisibility(visible bool) error {
	policy := ActivationPolicyAccessory
	if visible {
		policy = ActivationPolicyRegular
	}
	if !a.SetActivationPolicy(policy) {
		return errors.New("darwin: NSApp setActivationPolicy: was refused")
	}
	return nil
}
