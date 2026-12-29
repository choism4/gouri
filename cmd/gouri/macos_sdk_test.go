package main

import (
	"bytes"
	"debug/macho"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMacOSSDKVersion(t *testing.T) {
	for text, want := range map[string]uint32{
		"26.5": 0x001a0500, "15.2.1": 0x000f0201, "26.0": 0x001a0000,
		"26.": 0, "15.2.1.1": 0, "26.0beta": 0, "": 0, "15.256": 0, "-1.0": 0,
	} {
		if got := macOSSDKVersion(text); got != want {
			t.Errorf("%q: got %#x, want %#x", text, got, want)
		}
	}
}

func checkMacOSSDK(t *testing.T, file *macho.File, cpu macho.Cpu, sdk uint32) {
	t.Helper()
	if file.Cpu != cpu {
		t.Fatalf("CPU %v, want %v", file.Cpu, cpu)
	}
	for _, command := range file.Loads {
		data := command.Raw()
		word := file.ByteOrder.Uint32
		if word(data) != 0x32 {
			continue
		}
		if len(data) < 24 || word(data[8:]) != 1 || word(data[12:]) != 12<<16 || word(data[16:]) != sdk {
			t.Fatalf("unexpected LC_BUILD_VERSION %x", data)
		}
		return
	}
	t.Fatal("no LC_BUILD_VERSION")
}

func TestMacOSSDKBuildMetadata(t *testing.T) {
	const sdk = 26<<16 | 5<<8
	for arch, cpu := range map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64} {
		data := macOSSDKObject(arch, sdk)
		f, err := macho.NewFile(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if f.Type != macho.TypeObj || len(f.Sections) != 0 {
			t.Fatal("SDK metadata must contain no code or data sections")
		}
		checkMacOSSDK(t, f, cpu, sdk)
	}
}

func TestMacOSSDKObjectLifetime(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "zz_gouri_sdk_darwin_arm64.syso")
	errBuild := errors.New("build failure")
	for _, tc := range []struct {
		migrated bool
		sdk      uint32
		want     bool
		err      error
	}{
		{false, 26 << 16, false, nil},
		{true, 0, false, nil},
		{true, 11 << 16, false, nil},
		{true, 26 << 16, true, nil},
		{true, 26 << 16, true, errBuild},
	} {
		called := 0
		err := withMacOSSDK(dir, "arm64", tc.migrated, func() uint32 { return tc.sdk }, func() error {
			called++
			_, err := os.Stat(name)
			if (err == nil) != tc.want {
				t.Fatalf("%+v: object present %t", tc, err == nil)
			}
			return tc.err
		})
		if called != 1 || !errors.Is(err, tc.err) {
			t.Fatalf("calls=%d, err=%v", called, err)
		}
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("temporary SDK object was left behind: %v", err)
		}
	}
	writeFiles(t, dir, map[string]string{filepath.Base(name): "supplied"})
	if err := withMacOSSDK(dir, "arm64", true, func() uint32 { return 26 << 16 }, func() error { return errBuild }); err != errBuild {
		t.Fatalf("expected original build error, got %v", err)
	}
	if data, _ := os.ReadFile(name); string(data) != "supplied" {
		t.Fatal("overwrote an existing app object")
	}
}

func TestMacOSSDKInLinkedProgram(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native macOS SDK")
	}
	sdk := activeMacOSSDK()
	if sdk <= macOSDeploymentTarget {
		t.Skip("no newer macOS SDK selected")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"go.mod": "module example.org/desktop\n\ngo 1.25\n", "main.go": "package main\nfunc main(){}\n"})
	bin := filepath.Join(dir, "desktop")
	err := withMacOSSDK(dir, runtime.GOARCH, true, func() uint32 { return sdk }, func() error {
		cmd := exec.Command("go", "build", "-o", bin, ".")
		cmd.Dir = dir
		cmd.Env = append(goEnv(), "GOWORK=off", "GOOS=darwin", "GOARCH="+runtime.GOARCH)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("go build: %s", out)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := macho.Open(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	checkMacOSSDK(t, f, map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64}[runtime.GOARCH], sdk)
}
