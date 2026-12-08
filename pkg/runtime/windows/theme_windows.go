//go:build windows

package windows

import (
	"fmt"
	"unsafe"
)

const (
	wmSettingChange     = 0x001A
	regDWORD            = uint32(4)
	spiGetHighContrast  = 0x0042
	hcfHighContrastOn   = 0x00000001
	personalizeKey      = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	immersiveColorSetLP = "ImmersiveColorSet"
)

var procSystemParametersInfoW = user32DLL.NewProc("SystemParametersInfoW")

type highContrastW struct {
	cbSize            uint32
	dwFlags           uint32
	lpszDefaultScheme uintptr
}

// regQueryDWORD reads a REG_DWORD value; ok is false when it is missing.
func regQueryDWORD(rootKey uintptr, subKey, valueName string) (uint32, bool) {
	var hKey uintptr
	if r1, _, _ := procRegOpenKeyExW.Call(rootKey, uintptr(unsafe.Pointer(utf16Ptr(subKey))), 0, keyRead, uintptr(unsafe.Pointer(&hKey))); r1 != 0 || hKey == 0 {
		return 0, false
	}
	defer procRegCloseKey.Call(hKey)
	var typ, value uint32
	size := uint32(4)
	r1, _, _ := procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(utf16Ptr(valueName))), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&size)))
	if r1 != 0 || typ != regDWORD {
		return 0, false
	}
	return value, true
}

func highContrastOn() bool {
	hc := highContrastW{}
	hc.cbSize = uint32(unsafe.Sizeof(hc))
	ok, _, _ := procSystemParametersInfoW.Call(spiGetHighContrast, uintptr(hc.cbSize), uintptr(unsafe.Pointer(&hc)), 0)
	return ok != 0 && hc.dwFlags&hcfHighContrastOn != 0
}

// effectiveTheme resolves the window's explicit theme against the system's.
func effectiveTheme(explicit string) string {
	light, have := regQueryDWORD(hkeyCurrentUser, personalizeKey, "AppsUseLightTheme")
	return ResolveTheme(explicit, light, have, highContrastOn())
}

// WindowTheme implements plugin.WindowThemeGetter.
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	closed, explicit := w.closed || w.hwnd == 0, w.explicitTheme
	w.mu.Unlock()
	if closed {
		return "", ErrWindowClosed
	}
	return effectiveTheme(explicit), nil
}

// applyTheme sets the DWM title bar for the effective theme and emits
// tauri://theme-changed when it differs from the last one reported. The
// first application (at creation) only records it.
func (w *Window) applyTheme() {
	w.mu.Lock()
	hwnd, explicit, last := w.hwnd, w.explicitTheme, w.lastTheme
	w.mu.Unlock()
	if hwnd == 0 {
		return
	}
	theme := effectiveTheme(explicit)
	dark := uint32(0)
	if theme == "dark" {
		dark = 1
	}
	w.app.dispatchMainSync(func() { setDwmDarkMode(hwnd, dark) })
	w.mu.Lock()
	w.lastTheme = theme
	w.mu.Unlock()
	if last != "" && last != theme {
		w.emitEvent("tauri://theme-changed", theme)
	}
}

// utf16Equals compares the NUL-terminated UTF-16 string at p with an ASCII
// want, reading no further than its terminator or len(want)+1 units.
func utf16Equals(p uintptr, want string) bool {
	for i := 0; i <= len(want); i++ {
		c := *(*uint16)(ptrFromUintptr(p + uintptr(i)*2))
		if i == len(want) {
			return c == 0
		}
		if c != uint16(want[i]) {
			return false
		}
	}
	return false
}

// handleSettingChange follows the system theme on WM_SETTINGCHANGE
// "ImmersiveColorSet" (tao), for windows without an explicit theme.
func (w *Window) handleSettingChange(lParam uintptr) {
	if lParam == 0 {
		return
	}
	if !utf16Equals(lParam, immersiveColorSetLP) {
		return
	}
	w.mu.Lock()
	explicit := w.explicitTheme
	w.mu.Unlock()
	if explicit == "" {
		w.applyTheme()
	}
}
