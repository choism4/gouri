//go:build windows

package plugin

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modShell32        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = modShell32.NewProc("ShellExecuteW")
)

const swShowNormal = 1

func winShellExecuteOpen(target, openWith string) error {
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	var filePtr, paramsPtr *uint16
	if openWith != "" {
		filePtr, err = syscall.UTF16PtrFromString(openWith)
		if err != nil {
			return err
		}
		paramsPtr, err = syscall.UTF16PtrFromString(target)
		if err != nil {
			return err
		}
	} else {
		filePtr, err = syscall.UTF16PtrFromString(target)
		if err != nil {
			return err
		}
	}
	r1, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(paramsPtr)),
		0,
		swShowNormal,
	)
	if r1 <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("ShellExecuteW code=%d: %w", r1, callErr)
		}
		return fmt.Errorf("ShellExecuteW failed with code=%d", r1)
	}
	return nil
}
