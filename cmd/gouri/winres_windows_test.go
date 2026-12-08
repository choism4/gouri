//go:build windows

package main

import (
	"debug/pe"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

var (
	modVersion                  = syscall.NewLazyDLL("version.dll")
	procGetFileVersionInfoSizeW = modVersion.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW     = modVersion.NewProc("GetFileVersionInfoW")
	procVerQueryValueW          = modVersion.NewProc("VerQueryValueW")
	modKernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procLoadLibraryExW          = modKernel32.NewProc("LoadLibraryExW")
	procFindResourceW           = modKernel32.NewProc("FindResourceW")
	procFreeLibrary             = modKernel32.NewProc("FreeLibrary")
	modShell32                  = syscall.NewLazyDLL("shell32.dll")
	procExtractIconExW          = modShell32.NewProc("ExtractIconExW")
)

const (
	loadLibraryAsDatafile      = 0x00000002
	loadLibraryAsImageResource = 0x00000020
)

// The Windows loader, not debug/pe, decides whether gouri's hand-built .rsrc works: a bad
// manifest fails process creation (ERROR_SXS_CANT_GEN_ACTCTX) and a bad resource tree hides
// the icon. This builds a GUI-subsystem program with the same .syso gouri build links, runs
// it with redirected stdout, and reads the version and icon back through Win32 APIs. It
// opens no window.
func TestWindowsResourcesLoadInTheRealLoader(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module winres.example/probe\n\ngo 1.25\n")
	writeTestFile(t, filepath.Join(dir, "main.go"), "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"probe-ran-with-piped-stdout\") }\n")
	writeTestPNG(t, filepath.Join(dir, "icons", "icon.png"), 256)
	cfg := core.Config{
		ProductName: "Probe App",
		Version:     "3.4.5",
		Identifier:  "com.example.probe",
		Bundle:      core.BundleConfig{Icon: []string{"icons/icon.png"}},
	}
	t.Setenv("GOOS", "windows")
	exe := filepath.Join(dir, "out", "Probe App.exe")
	if err := withWindowsResources(dir, cfg, resolveTargetArch(), func(string) error {
		return runGoBuild(dir, exe, true)
	}); err != nil {
		t.Fatalf("build: %v", err)
	}
	f, err := pe.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	var subsystem uint16
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		subsystem = oh.Subsystem
	case *pe.OptionalHeader32:
		subsystem = oh.Subsystem
	}
	f.Close()
	if subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		t.Fatalf("subsystem = %d, want WINDOWS_GUI", subsystem)
	}

	// 1. The loader accepts the manifest and the GUI-subsystem exe still writes to a pipe.
	// Launching a built program runs only where GOURI_GUI_TESTS=1 (CI).
	if !guitest.Enabled() {
		t.Log("skipping the launch of the built exe: " + guitest.SkipReason("it"))
	} else {
		out, err := exec.Command(exe).Output()
		if err != nil {
			t.Fatalf("launching the stamped exe failed (manifest/activation context?): %v", err)
		}
		if strings.TrimSpace(string(out)) != "probe-ran-with-piped-stdout" {
			t.Fatalf("stdout = %q", out)
		}
	}

	// 2. GetFileVersionInfo reads the version resource.
	for key, want := range map[string]string{"ProductName": "Probe App", "FileVersion": "3.4.5", "ProductVersion": "3.4.5", "FileDescription": "Probe App"} {
		if got := fileVersionString(t, exe, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	// 3. The icon group 32512 and the manifest are found by the resource loader, and the
	// shell sees one icon (what Explorer and the taskbar show).
	exeW, _ := syscall.UTF16PtrFromString(exe)
	h, _, callErr := procLoadLibraryExW.Call(uintptr(unsafe.Pointer(exeW)), 0, loadLibraryAsDatafile|loadLibraryAsImageResource)
	if h == 0 {
		t.Fatalf("LoadLibraryExW: %v", callErr)
	}
	defer procFreeLibrary.Call(h)
	if r, _, _ := procFindResourceW.Call(h, winAppIconResourceID, rtGroupIcon); r == 0 {
		t.Error("RT_GROUP_ICON 32512 not found by FindResourceW")
	}
	if r, _, _ := procFindResourceW.Call(h, winManifestID, rtManifest); r == 0 {
		t.Error("RT_MANIFEST 1 not found by FindResourceW")
	}
	n, _, _ := procExtractIconExW.Call(uintptr(unsafe.Pointer(exeW)), ^uintptr(0), 0, 0, 0)
	if n != 1 {
		t.Errorf("ExtractIconExW reports %d icons, want 1", n)
	}
}

func fileVersionString(t *testing.T, path, key string) string {
	t.Helper()
	p, _ := syscall.UTF16PtrFromString(path)
	size, _, err := procGetFileVersionInfoSizeW.Call(uintptr(unsafe.Pointer(p)), 0)
	if size == 0 {
		t.Fatalf("GetFileVersionInfoSizeW: %v", err)
	}
	buf := make([]byte, size)
	if r, _, err := procGetFileVersionInfoW.Call(uintptr(unsafe.Pointer(p)), 0, size, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		t.Fatalf("GetFileVersionInfoW: %v", err)
	}
	sub, _ := syscall.UTF16PtrFromString(`\StringFileInfo\040904B0\` + key)
	var val *uint16
	var n uint32
	if r, _, _ := procVerQueryValueW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(sub)), uintptr(unsafe.Pointer(&val)), uintptr(unsafe.Pointer(&n))); r == 0 || n == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(val, n))
}
