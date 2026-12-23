//go:build windows

package windows

import (
	"fmt"
	"unsafe"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

func init() {
	querySystemDarkMode = syswin32.QueryWindowsAppsUseDarkTheme
}

// loadAppIcons returns the window class icons: the executable's icon resource
// 32512 at the system large/small icon sizes (as tao does for Tauri-bundled exes),
// or the stock application icon when the executable carries none.
func createDCompositionDevice() (*IDCompositionDevice, error) {
	if err := syswin32.ProcDCompositionCreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("dcomp.dll DCompositionCreateDevice unavailable: %w", err)
	}
	iid := IIDDCompositionDevice
	var dev *IDCompositionDevice
	hr, _, _ := syswin32.ProcDCompositionCreateDevice.Call(
		0, // nullptr DXGI device -> system default desktop composition device
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&dev)),
	)
	if !SucceededHRESULT(hr) || dev == nil {
		return nil, fmt.Errorf("DCompositionCreateDevice failed: HRESULT 0x%08x", uint32(hr))
	}
	return dev, nil
}
