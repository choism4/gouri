package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/pkg/core"
)

// Like tauri-bundler, add the redistributable only to installer payloads.
// Windows development and the portable directory keep their usual DLLs.
func windowsInstallerPayload(app builtApp, cfg core.Config, arch string) ([]installEntry, error) {
	files, err := windowsPayload(app)
	if err != nil || cfg.Bundle.Windows == nil || !cfg.Bundle.Windows.BundleVCRuntime {
		return files, err
	}
	base, err := vcRedistDir()
	if err != nil {
		return nil, fmt.Errorf("bundle.windows.bundleVCRuntime: %w", err)
	}
	dlls, err := vcRuntimeDLLs(base, arch)
	if err != nil {
		return nil, fmt.Errorf("bundle.windows.bundleVCRuntime: %w", err)
	}
	seen := make(map[string]bool)
	for _, file := range files {
		seen[claimKey(file.rel)] = true
	}
	for _, dll := range dlls {
		name := filepath.Base(dll)
		if seen[claimKey(name)] {
			continue
		}
		seen[claimKey(name)] = true
		files = append(files, installEntry{src: dll, rel: name})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files, nil
}

// VCTOOLS_REDIST_DIR points at the parent of the versioned directories.
// On Windows use the vswhere shipped with the Visual Studio installer.
func vcRedistDir() (string, error) {
	if dir := os.Getenv("VCTOOLS_REDIST_DIR"); dir != "" {
		return dir, nil
	}
	if runtime.GOOS != "windows" {
		return "", errors.New("set VCTOOLS_REDIST_DIR to the Visual C++ redist directory on non-Windows hosts")
	}
	programFiles := os.Getenv("ProgramFiles(x86)")
	if programFiles == "" {
		programFiles = os.Getenv("ProgramFiles")
	}
	if !filepath.IsAbs(programFiles) {
		return "", errors.New("could not locate the Visual Studio installer; set VCTOOLS_REDIST_DIR")
	}
	vswhere := filepath.Join(programFiles, "Microsoft Visual Studio", "Installer", "vswhere.exe")
	const component = "Microsoft.VisualStudio.Component.VC.Redist.14.Latest"
	out, err := exec.Command(vswhere, "-latest", "-prerelease", "-products", "*", "-requires", component,
		"-property", "installationPath", "-format", "value", "-utf8").Output()
	if err != nil {
		return "", fmt.Errorf("locate Visual Studio with %s or set VCTOOLS_REDIST_DIR: %w", component, err)
	}
	dir := strings.TrimSpace(strings.TrimPrefix(string(out), "\uFEFF"))
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("no Visual Studio installation with %s; set VCTOOLS_REDIST_DIR", component)
	}
	return filepath.Join(dir, "VC", "Redist", "MSVC"), nil
}

// tauri-bundler/src/bundle/windows/util.rs selects the highest semver
// directory, then the first Microsoft.VC*.CRT under the target architecture.
func vcRuntimeDLLs(base, arch string) ([]string, error) {
	switch arch {
	case "x64", "x86", "arm64":
	default:
		return nil, fmt.Errorf("unsupported Visual C++ runtime architecture %q", arch)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	var latest semver.Version
	var name string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		v, err := semver.ParseVersion(entry.Name())
		if err == nil && (name == "" || v.Compare(latest) > 0) {
			latest, name = v, entry.Name()
		}
	}
	if name == "" {
		return nil, fmt.Errorf("no Visual C++ runtime versions found in %q", base)
	}
	dir := filepath.Join(base, name, arch)
	entries, err = os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range entries {
		if !d.IsDir() || !strings.HasPrefix(d.Name(), "Microsoft.VC") || !strings.HasSuffix(d.Name(), ".CRT") {
			continue
		}
		crt := filepath.Join(dir, d.Name())
		files, err := os.ReadDir(crt)
		if err != nil {
			return nil, err
		}
		var dlls []string
		for _, f := range files {
			if f.Type().IsRegular() && strings.HasSuffix(f.Name(), ".dll") {
				dlls = append(dlls, filepath.Join(crt, f.Name()))
			}
		}
		if len(dlls) == 0 {
			return nil, fmt.Errorf("no Visual C++ runtime DLLs found in %q", crt)
		}
		return dlls, nil
	}
	return nil, fmt.Errorf("no Visual C++ runtime directory found in %q", dir)
}
