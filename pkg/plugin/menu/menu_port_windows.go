//go:build gouri_port

package menu

import "github.com/choism4/gouri/internal/desktopowner"

// nativeCommands is what the backend of the application has for menus that something else shows.
type nativeCommands interface {
	RunCommand(handle, command uintptr) bool
	Hold(handle uintptr, during func())
}

// DispatchNativeCommand routes a command ID returned by TrackPopupMenu on hMenu (a
// handle obtained from Menu.NativeHandle) to the owning menu. It reports whether the
// command belonged to a known menu item.
func DispatchNativeCommand(hMenu, cmdID uintptr) bool {
	b, ok := desktopowner.Menus().(nativeCommands)
	return ok && b.RunCommand(hMenu, cmdID)
}

// TrackNativePopup shows hMenu (a handle from Menu.NativeHandle) with track, which
// must call TrackPopupMenu(TPM_RETURNCMD) and return the chosen command, then
// dispatches that command. While it runs, hMenu is neither changed nor destroyed.
func TrackNativePopup(hMenu uintptr, track func() uintptr) {
	b, ok := desktopowner.Menus().(nativeCommands)
	if !ok {
		track()
		return
	}
	b.Hold(hMenu, func() {
		if command := track(); command != 0 {
			b.RunCommand(hMenu, command)
		}
	})
}
