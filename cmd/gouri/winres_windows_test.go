//go:build windows

package main

import (
	"bufio"
	"bytes"
	"debug/pe"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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
		ProductName:    "Probe App",
		MainBinaryName: "probe-app",
		Version:        "3.4.5",
		Identifier:     "com.example.probe",
		Bundle: core.BundleConfig{
			Icon:      []string{"icons/icon.png"},
			Copyright: "Copyright 2026 Example",
		},
	}
	t.Setenv("GOOS", "windows")
	exe := filepath.Join(dir, "out", "Probe App.exe")
	if err := withWindowsResources(dir, cfg, resolveTargetArch(), func(string) error {
		return runGoBuild(dir, exe, true, io.Discard)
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
		guitest.LockDesktop(t)
		out, err := exec.Command(exe).Output()
		if err != nil {
			t.Fatalf("launching the stamped exe failed (manifest/activation context?): %v", err)
		}
		if strings.TrimSpace(string(out)) != "probe-ran-with-piped-stdout" {
			t.Fatalf("stdout = %q", out)
		}
	}

	// 2. GetFileVersionInfo reads the version resource.
	for key, want := range map[string]string{
		"ProductName":      "Probe App",
		"FileVersion":      "3.4.5",
		"ProductVersion":   "3.4.5",
		"FileDescription":  "Probe App",
		"OriginalFilename": "probe-app.exe",
		"InternalName":     "probe-app",
		"LegalCopyright":   "Copyright 2026 Example",
	} {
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

// smokeRun launches exe --smoke-test and reports how long it took to print smoke.pass and
// then to exit on its own. Nothing kills the process before the 60s safety limit.
func smokeRun(t *testing.T, exe string) (pass, exit time.Duration) {
	t.Helper()
	cmd := exec.Command(exe, "--smoke-test")
	cmd.Env = append(os.Environ(), "GOURI_SMOKE_TIMEOUT=30s")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	passCh := make(chan time.Duration, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			log.WriteString(sc.Text() + "\n")
			if strings.Contains(sc.Text(), `"smoke.pass"`) {
				passCh <- time.Since(start)
			}
		}
		close(passCh)
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		exit = time.Since(start)
		if err != nil {
			t.Fatalf("%s --smoke-test: %v\n%s", exe, err, log.String())
		}
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("%s --smoke-test did not exit within 60s\n%s", exe, log.String())
	}
	pass, ok := <-passCh
	if !ok {
		t.Fatalf("%s exited without smoke.pass\n%s", exe, log.String())
	}
	return pass, exit
}

// A gouri build exe (GUI subsystem, icon, version info, manifest) must pass --smoke-test and
// exit on its own like a plain go build of the same app. This measures launch -> smoke.pass
// -> exit for both, twice each, so a slowdown from the stamped resources shows up in CI.
func TestWindowsSmokeExitTimingWithAndWithoutResources(t *testing.T) {
	guitest.Require(t)
	repoRoot := repoRootDir(t)
	appDir := filepath.Join(repoRoot, "examples", "smoke-app")
	out := t.TempDir()
	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{"build", "--dir", appDir, "--out", out, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("gouri build: %v\n%s", err, stderr.String())
	}
	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(out, "plain-console.exe")
	build := exec.Command("go", "build", "-o", plain, ".")
	build.Dir = appDir
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	for _, v := range []struct{ name, exe string }{{"gouri build (windowsgui + resources)", report.BinaryPath}, {"plain go build (console, no resources)", plain}} {
		for i := 0; i < 2; i++ {
			pass, exit := smokeRun(t, v.exe)
			t.Logf("%s run %d: smoke.pass after %s, exited after %s (%s after pass)", v.name, i+1, pass.Round(time.Millisecond), exit.Round(time.Millisecond), (exit - pass).Round(time.Millisecond))
			if exit-pass > 10*time.Second {
				t.Errorf("%s took %s to exit after smoke.pass", v.name, exit-pass)
			}
		}
	}
}
