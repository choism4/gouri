//go:build windows

package autostart

import (
	"fmt"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	advapi32DLL          = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = advapi32DLL.NewProc("RegOpenKeyExW")
	procRegCreateKeyExW  = advapi32DLL.NewProc("RegCreateKeyExW")
	procRegSetValueExW   = advapi32DLL.NewProc("RegSetValueExW")
	procRegDeleteValueW  = advapi32DLL.NewProc("RegDeleteValueW")
	procRegQueryValueExW = advapi32DLL.NewProc("RegQueryValueExW")
	procRegCloseKey      = advapi32DLL.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser uintptr = 0x80000001
	keyQueryValue   uintptr = 0x0001
	keySetValue     uintptr = 0x0002
	keyRead         uintptr = 0x20019
	regSZ           uintptr = 1

	errFileNotFound uintptr = 2

	windowsRunSubKey = `Software\Microsoft\Windows\CurrentVersion\Run`
)

type windowsBackend struct{}

func defaultBackend() Backend {
	return &windowsBackend{}
}

func (b *windowsBackend) Enable(cfg Config) error {
	var hKey uintptr
	subKeyPtr, err := syscall.UTF16PtrFromString(windowsRunSubKey)
	if err != nil {
		return err
	}
	r1, _, _ := procRegCreateKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		0,
		0,
		keySetValue,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		0,
	)
	if r1 != 0 {
		return fmt.Errorf("RegCreateKeyExW(%s) failed with code %d", windowsRunSubKey, r1)
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr, err := syscall.UTF16PtrFromString(cfg.Identifier)
	if err != nil {
		return err
	}
	cmd := FormatWindowsRunCommand(cfg)
	cmdUTF16 := utf16.Encode([]rune(cmd))
	cmdUTF16 = append(cmdUTF16, 0)
	cbData := uintptr(len(cmdUTF16) * 2)

	r1, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valNamePtr)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&cmdUTF16[0])),
		cbData,
	)
	if r1 != 0 {
		return fmt.Errorf("RegSetValueExW(%s) failed with code %d", cfg.Identifier, r1)
	}
	return nil
}

func (b *windowsBackend) Disable(cfg Config) error {
	var hKey uintptr
	subKeyPtr, err := syscall.UTF16PtrFromString(windowsRunSubKey)
	if err != nil {
		return err
	}
	r1, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		keySetValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 == errFileNotFound {
		return nil
	}
	if r1 != 0 {
		return fmt.Errorf("RegOpenKeyExW(%s) failed with code %d", windowsRunSubKey, r1)
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr, err := syscall.UTF16PtrFromString(cfg.Identifier)
	if err != nil {
		return err
	}
	r1, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valNamePtr)))
	if r1 != 0 && r1 != errFileNotFound {
		return fmt.Errorf("RegDeleteValueW(%s) failed with code %d", cfg.Identifier, r1)
	}
	return nil
}

func (b *windowsBackend) IsEnabled(cfg Config) (bool, error) {
	var hKey uintptr
	subKeyPtr, err := syscall.UTF16PtrFromString(windowsRunSubKey)
	if err != nil {
		return false, err
	}
	r1, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		keyRead|keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 == errFileNotFound {
		return false, nil
	}
	if r1 != 0 {
		return false, fmt.Errorf("RegOpenKeyExW(%s) failed with code %d", windowsRunSubKey, r1)
	}
	defer procRegCloseKey.Call(hKey)

	valNamePtr, err := syscall.UTF16PtrFromString(cfg.Identifier)
	if err != nil {
		return false, err
	}
	var typ uint32
	var cbData uint32
	r1, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valNamePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&cbData)),
	)
	if r1 == errFileNotFound {
		return false, nil
	}
	if r1 != 0 {
		return false, fmt.Errorf("RegQueryValueExW(%s) failed with code %d", cfg.Identifier, r1)
	}
	return cbData > 0, nil
}
