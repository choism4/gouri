package main

import (
	"debug/macho"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// AppKit selects the window chrome and content layout using the SDK the
// executable linked against. Rust links against the active macOS SDK. With
// CGO disabled Go otherwise records the deployment target as the SDK too.
func activeMacOSSDK() uint32 {
	if runtime.GOOS != "darwin" {
		return 0
	}
	// Avoid invoking a developer tool shim on machines without developer tools.
	if err := exec.Command("/usr/bin/xcode-select", "-p").Run(); err != nil {
		return 0
	}
	sdk := os.Getenv("SDKROOT")
	if sdk == "" || sdk == "/" {
		sdk = "macosx"
	}
	output, err := exec.Command("/usr/bin/xcrun", "--sdk", sdk, "--show-sdk-version").Output()
	if err != nil {
		return 0
	}
	return macOSSDKVersion(strings.TrimSpace(string(output)))
}

func macOSSDKVersion(version string) uint32 {
	parts := strings.Split(version, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	var v uint32
	for i, s := range parts {
		bits := 8
		if i == 0 {
			bits = 16
		}
		n, err := strconv.ParseUint(s, 10, bits)
		if err != nil {
			return 0
		}
		v |= uint32(n) << (16 - i*8)
	}
	return v
}

const macOSDeploymentTarget = 12 << 16 // Go linker minimum and LSMinimumSystemVersion

// Go's internal linker copies the platform command from the first Mach-O
// object. Supply just that metadata and an empty segment. There is no native
// code to compile, and the Go linker still generates the final signature.
func macOSSDKObject(arch string, sdk uint32) []byte {
	var cpu macho.Cpu
	var subtype uint32
	switch arch {
	case "arm64":
		cpu = macho.CpuArm64
	case "amd64":
		cpu, subtype = macho.CpuAmd64, 3 // CPU_SUBTYPE_X86_64_ALL
	default:
		return nil
	}
	const (
		buildVersion  = 0x32 // LC_BUILD_VERSION
		platformMacOS = 1
	)
	words := [...]uint32{
		macho.Magic64, uint32(cpu), subtype, uint32(macho.TypeObj), 2, 72 + 24, 0, 0,
		uint32(macho.LoadCmdSegment64), 72, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		buildVersion, 24, platformMacOS, macOSDeploymentTarget, sdk, 0,
	}
	data := make([]byte, 4*len(words))
	for i, word := range words {
		binary.LittleEndian.PutUint32(data[i*4:], word)
	}
	return data
}

func withMacOSSDK(dir, arch string, tauriDefaults bool, sdkVersion func() uint32, build func() error) (err error) {
	if !tauriDefaults {
		return build()
	}
	sdk := sdkVersion()
	if sdk <= macOSDeploymentTarget {
		return build()
	}
	obj := macOSSDKObject(arch, sdk)
	if obj == nil {
		return build()
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		// Respect an app that already supplies a native object.
		if name := entry.Name(); strings.HasSuffix(name, ".syso") && sysoLinksFor(name, "darwin", arch) {
			return build()
		}
	}
	name := filepath.Join(dir, "zz_gouri_sdk_darwin_"+arch+".syso")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create macOS SDK metadata: %w", err)
	}
	defer func() {
		if e := os.Remove(name); e != nil && err == nil {
			err = fmt.Errorf("remove macOS SDK metadata: %w", e)
		}
	}()
	_, err = f.Write(obj)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("write macOS SDK metadata: %w", err)
	}
	return build()
}
