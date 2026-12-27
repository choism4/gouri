package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

//go:embed dmg/layout.applescript
var dmgLayout string

//go:embed dmg/license.xml
var dmgLicense string

// The disk image is a separate artifact from the .app and updater archive.
func tauriDMGName(product, version, arch string) (string, error) {
	switch arch {
	case "amd64":
		arch = "x64"
	case "arm64":
		arch = "aarch64"
	case "universal":
	default:
		return "", fmt.Errorf("unsupported macOS disk image architecture %q", arch)
	}
	if strings.ContainsAny(version, "/\\") {
		return "", fmt.Errorf("invalid macOS disk image version %q", version)
	}
	return sanitizeBundleName(product) + "_" + version + "_" + arch + ".dmg", nil
}

func dmgInput(dir, path string) string {
	path = filepath.FromSlash(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func dmgLayoutArgs(volume, app, background string, cfg tauriutils.DmgConfig) []string {
	pos := tauriutils.Position{X: 10, Y: 60} // create-dmg 1.2.1
	if cfg.WindowPosition != nil {
		pos = *cfg.WindowPosition
	}
	args := []string{volume, app, background}
	for _, n := range []uint32{pos.X, pos.Y, cfg.WindowSize.Width, cfg.WindowSize.Height,
		cfg.AppPosition.X, cfg.AppPosition.Y, cfg.ApplicationFolderPosition.X, cfg.ApplicationFolderPosition.Y} {
		args = append(args, strconv.FormatUint(uint64(n), 10))
	}
	return args
}

// tauri-bundler skips the Finder step on CI, but still packages the background,
// Applications link, custom volume icon and any license.
func dmgUseFinder() bool {
	return os.Getenv("CI") != "true" || os.Getenv("TAURI_BUNDLER_DMG_IGNORE_CI") == "true"
}

func dmgCommand(run releaseCommandRunner, name string, args ...string) error {
	out, err := run(name, args...)
	if err != nil {
		if name == "osascript" && bytes.Contains(out, []byte("(-1743)")) {
			return fmt.Errorf("creating the disk image layout requires permission to control Finder under Privacy & Security > Automation: %w", err)
		}
		return formatReleaseCmdErr(name+" "+args[0], err, out)
	}
	return nil
}

func renderDMGLicense(data []byte) string {
	kind := "TEXT"
	if bytes.HasPrefix(data, []byte(`{\rtf`)) {
		kind = "RTF "
	}
	return strings.NewReplacer("{{format}}", kind, "{{data}}", base64.StdEncoding.EncodeToString(data)).Replace(dmgLicense)
}

func createTauriDMG(appDir, bundle, output, icon string, cfg core.Config, run releaseCommandRunner) error {
	layout := tauriutils.DefaultDmgConfig()
	if mac := cfg.Bundle.MacOS; mac != nil && len(mac.DMG) != 0 {
		var err error
		layout, err = tauriutils.UnmarshalDmgConfigJSON(mac.DMG)
		if err != nil {
			return fmt.Errorf("bundle.macOS.dmg: %w", err)
		}
	}
	work, err := os.MkdirTemp(filepath.Dir(output), "gouri-dmg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	src := filepath.Join(work, "src")
	app := filepath.Base(bundle)
	if err := copyPathPreservingSymlinks(bundle, filepath.Join(src, app)); err != nil {
		return fmt.Errorf("stage .app for DMG: %w", err)
	}
	if err := os.Symlink("/Applications", filepath.Join(src, "Applications")); err != nil {
		return fmt.Errorf("stage Applications link: %w", err)
	}
	var bg string
	if layout.Background != nil {
		path := dmgInput(appDir, *layout.Background)
		bg = filepath.Base(path)
		if err := copyRegularFile(path, filepath.Join(src, ".background", bg)); err != nil {
			return fmt.Errorf("bundle.macOS.dmg.background: %w", err)
		}
	}
	if icon != "" {
		if err := copyRegularFile(icon, filepath.Join(src, ".VolumeIcon.icns")); err != nil {
			return fmt.Errorf("stage DMG icon: %w", err)
		}
	}
	raw := filepath.Join(work, "writable.dmg")
	if err := dmgCommand(run, "hdiutil", "create", "-volname", cfg.ProductName, "-fs", "HFS+", "-srcfolder", src, "-format", "UDRW", raw); err != nil {
		return err
	}
	if err := finishDMGVolume(work, raw, app, bg, icon != "", layout, run); err != nil {
		return err
	}

	final := filepath.Join(work, "final.dmg")
	if err := dmgCommand(run, "hdiutil", "convert", raw, "-format", "UDZO", "-o", final); err != nil {
		return err
	}
	if path := cfg.Bundle.LicenseFile; path != "" {
		data, err := os.ReadFile(dmgInput(appDir, path))
		if err != nil {
			return fmt.Errorf("bundle.licenseFile: %w", err)
		}
		license := filepath.Join(work, "license.xml")
		if err := os.WriteFile(license, []byte(renderDMGLicense(data)), 0600); err != nil {
			return err
		}
		if err := dmgCommand(run, "hdiutil", "udifrez", "-xml", license, "", "-quiet", final); err != nil {
			return err
		}
	}
	return os.Rename(final, output)
}

var dmgDevice = regexp.MustCompile(`^(/dev/disk[0-9]+)(s[0-9]+)*$`)

// Tauri detaches the disk reported by hdiutil for an HFS+ image. Finder
// can stop publishing the mount path before the device is detached. Use
// the parent disk only when attach reported both it and our mounted slice.
func dmgDetachTarget(output []byte, mount string) string {
	info, err := parsePlistXML(output)
	if err != nil {
		return mount
	}
	entities, _ := info["system-entities"].([]any)
	var device, parent string
	for _, entry := range entities {
		node, _ := entry.(map[string]any)
		if node["mount-point"] != mount {
			continue
		}
		path, _ := node["dev-entry"].(string)
		m := dmgDevice.FindStringSubmatch(path)
		if m == nil || device != "" {
			return mount
		}
		device, parent = path, m[1]
	}
	if device == "" {
		return mount
	}
	for _, entry := range entities {
		node, _ := entry.(map[string]any)
		if node["dev-entry"] == parent {
			return parent
		}
	}
	return device
}

// Tauri retries a busy device twice, after two and four seconds. Other
// errors keep the original command output and are reported immediately.
func detachDMG(run releaseCommandRunner, target string, wait func(time.Duration)) error {
	for attempt := 0; ; attempt++ {
		err := dmgCommand(run, "hdiutil", "detach", target)
		var exit interface{ ExitCode() int }
		if err == nil || attempt >= 2 || !errors.As(err, &exit) || exit.ExitCode() != 16 {
			return err
		}
		wait((2 << attempt) * time.Second)
	}
}

// Keep the mount outside the staging tree. A failed detach must never expose
// the mounted directory to cleanup of the temporary files.
func finishDMGVolume(work, raw, app, bg string, icon bool, layout tauriutils.DmgConfig, run releaseCommandRunner) (err error) {
	finder := dmgUseFinder()
	if !icon && !finder {
		return nil
	}
	name := filepath.Base(work)
	mount := filepath.Join("/Volumes", name)
	if _, e := os.Lstat(mount); !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("disk image mount path unavailable: %s", mount)
	}
	attachment, err := run("hdiutil", "attach", "-plist", "-mountpoint", mount, "-readwrite", "-noverify", "-noautoopen", "-nobrowse", raw)
	if err != nil {
		return formatReleaseCmdErr("hdiutil attach", err, attachment)
	}
	target := dmgDetachTarget(attachment, mount)
	defer func() {
		if detach := detachDMG(run, target, time.Sleep); detach != nil {
			err = errors.Join(err, fmt.Errorf("detach disk image %s: %w", target, detach))
		}
	}()
	if icon {
		if err := dmgCommand(run, "SetFile", "-c", "icnC", filepath.Join(mount, ".VolumeIcon.icns")); err != nil {
			return err
		}
		if err := dmgCommand(run, "SetFile", "-a", "C", mount); err != nil {
			return err
		}
	}
	if !finder {
		return nil
	}
	script := filepath.Join(work, "layout.applescript")
	if err := os.WriteFile(script, []byte(dmgLayout), 0600); err != nil {
		return err
	}
	args := append([]string{script}, dmgLayoutArgs(name, app, bg, layout)...)
	if err := dmgCommand(run, "osascript", args...); err != nil {
		return err
	}
	// Wait for Finder to persist the layout before detaching the volume.
	for range 30 {
		if _, err := os.Stat(filepath.Join(mount, ".DS_Store")); err == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return errors.New("Finder did not save the disk image layout")
}
