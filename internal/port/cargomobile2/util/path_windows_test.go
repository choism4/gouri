//go:build windows

package util

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

var (
	kernel32DLL          = syscall.NewLazyDLL("kernel32.dll")
	procGetShortPathName = kernel32DLL.NewProc("GetShortPathNameW")
)

func shortPathName(t *testing.T, longPath string) (string, bool) {
	t.Helper()
	src, err := syscall.UTF16PtrFromString(longPath)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 1024)
	n, _, _ := procGetShortPathName.Call(
		uintptr(unsafe.Pointer(src)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if n == 0 || n >= uintptr(len(buf)) {
		return "", false
	}
	short := syscall.UTF16ToString(buf[:n])
	return short, short != longPath
}

func TestUnderRootWindowsShortAndLongSpellings(t *testing.T) {
	base := t.TempDir()
	longRoot := filepath.Join(base, "long_app_root_directory_name")
	assets := filepath.Join(longRoot, "assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	shortRoot, hasShort := shortPathName(t, longRoot)
	if !hasShort {
		t.Skip("8.3 short path names are disabled on this volume")
	}
	shortAssets, _ := shortPathName(t, assets)

	if under, err := UnderRoot("assets", shortRoot); err != nil || !under {
		t.Fatalf("UnderRoot(assets, %q) = (%v, %v), want (true, nil)", shortRoot, under, err)
	}
	if under, err := UnderRoot(assets, shortRoot); err != nil || !under {
		t.Fatalf("UnderRoot(longAssets, %q) = (%v, %v), want (true, nil)", shortRoot, under, err)
	}
	if shortAssets != "" {
		if under, err := UnderRoot(shortAssets, longRoot); err != nil || !under {
			t.Fatalf("UnderRoot(shortAssets, %q) = (%v, %v), want (true, nil)", longRoot, under, err)
		}
	}
	if under, err := UnderRoot(`..\outside`, shortRoot); err != nil || under {
		t.Fatalf("UnderRoot(..\\outside, %q) = (%v, %v), want (false, nil)", shortRoot, under, err)
	}
}
