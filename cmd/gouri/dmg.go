package main

import (
	"bytes"
	"context"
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

func createTauriDMG(ctx context.Context, appDir, bundle, output, icon string, cfg core.Config, run releaseCommandRunner) error {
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
	if err := createDMGImage(ctx, raw, cfg.ProductName, src, run, waitWithContext); err != nil {
		return err
	}
	volume := dmgVolume{work: work, raw: raw, app: app, background: bg, icon: icon != "", layout: layout}
	if err := volume.finish("/Volumes", run, time.Sleep); err != nil {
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

func waitWithContext(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func dmgBusyMessage(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "resource busy")
}

// hdiutil create can fail transiently with "Resource busy" (exit status 1).
// Share detach's 30s retry schedule, remove any partial file left at the
// build-owned output path before retrying, and stop waiting on cancellation.
func createDMGImage(ctx context.Context, raw, volName, src string, run releaseCommandRunner, wait func(context.Context, time.Duration) error) error {
	var tried []string
	var waited time.Duration
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := dmgCommand(run, "hdiutil", "create", "-volname", volName, "-fs", "HFS+", "-srcfolder", src, "-format", "UDRW", raw)
		if err == nil {
			if attempt > 0 {
				fmt.Fprintf(os.Stderr, "gouri: hdiutil create was busy; succeeded on attempt %d after waiting %s\n", attempt+1, waited)
			}
			return nil
		}
		if !dmgBusyMessage(err) {
			if attempt == 0 {
				return err
			}
			tried = append(tried, fmt.Sprintf("hdiutil create (attempt %d, after %s: %v)", attempt+1, dmgBusyWaits[attempt-1], err))
			return errors.Join(err, fmt.Errorf("tried: %s", strings.Join(tried, "; ")))
		}
		if attempt == 0 {
			tried = append(tried, fmt.Sprintf("hdiutil create (attempt 1: %v)", err))
		} else {
			tried = append(tried, fmt.Sprintf("hdiutil create (attempt %d, after %s: %v)", attempt+1, dmgBusyWaits[attempt-1], err))
		}
		if attempt >= len(dmgBusyWaits) {
			return errors.Join(err, fmt.Errorf("tried: %s", strings.Join(tried, "; ")))
		}
		d := dmgBusyWaits[attempt]
		if waitErr := wait(ctx, d); waitErr != nil {
			return errors.Join(err, waitErr, fmt.Errorf("tried: %s", strings.Join(tried, "; ")))
		}
		waited += d
		if rmErr := os.Remove(raw); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return errors.Join(err, fmt.Errorf("remove partial disk image %s: %w", raw, rmErr), fmt.Errorf("tried: %s", strings.Join(tried, "; ")))
		}
	}
}

// Tauri retries a busy device twice, after two and four seconds. Other
// errors keep the original command output and are reported immediately.
func detachDMG(run releaseCommandRunner, target string, wait func(time.Duration)) error {
	for attempt := 0; ; attempt++ {
		err := dmgCommand(run, "hdiutil", "detach", target)
		if err == nil || attempt >= len(dmgDetachWaits) || !dmgBusy(err) {
			return err
		}
		wait(dmgDetachWaits[attempt])
	}
}

func dmgBusy(err error) bool {
	var exit interface{ ExitCode() int }
	return errors.As(err, &exit) && exit.ExitCode() == 16
}

type dmgDeviceState int

const (
	dmgDeviceUnknown dmgDeviceState = iota
	dmgDeviceGone
	dmgDeviceRecycled
	dmgDeviceMounted
	dmgDeviceUnmounted
)

// Tauri retries a busy detach after 2s and 4s (6s total), and recovery waits
// at most 24s more (30s total). hdiutil create shares this schedule.
var dmgBusyWaits = []time.Duration{
	2 * time.Second,
	4 * time.Second,
	4 * time.Second,
	4 * time.Second,
	4 * time.Second,
	4 * time.Second,
	8 * time.Second,
}

var dmgDetachWaits = dmgBusyWaits[:2]

// Beyond Tauri's 6s detach retry loop, wait at most 24s more (30s total).
var dmgBusyRecoveryWaits = dmgBusyWaits[2:]

func dmgDeviceParent(dev string) string {
	m := dmgDevice.FindStringSubmatch(dev)
	if m == nil {
		return ""
	}
	return m[1]
}

func canonicalDMGPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Clean(path)
}

func sameDMGImagePath(want, got string) bool {
	if want == "" || got == "" {
		return false
	}
	if canonicalDMGPath(want) == canonicalDMGPath(got) {
		return true
	}
	wantInfo, err1 := os.Stat(want)
	gotInfo, err2 := os.Stat(got)
	return err1 == nil && err2 == nil && os.SameFile(wantInfo, gotInfo)
}

// Inspect hdiutil info -plist to confirm whether target is still backed by our
// raw image and whether any slice remains mounted. Unlike mount-path checks
// alone, this still works after detach has already unmounted the volume and
// guards against reused device numbers.
func inspectDMGDevice(run releaseCommandRunner, target, rawImage string) (dmgDeviceState, string, error) {
	parent := dmgDeviceParent(target)
	if parent == "" || rawImage == "" {
		return dmgDeviceUnknown, "", fmt.Errorf("cannot verify disk image target %q", target)
	}
	raw, err := run("hdiutil", "info", "-plist")
	if err != nil {
		return dmgDeviceUnknown, "", formatReleaseCmdErr("hdiutil info -plist", err, raw)
	}
	info, err := parsePlistXML(raw)
	if err != nil {
		return dmgDeviceUnknown, "", fmt.Errorf("parse hdiutil info plist: %w", err)
	}
	rawImages, present := info["images"]
	if !present {
		return dmgDeviceUnknown, "", errors.New("hdiutil info plist missing images")
	}
	images, ok := rawImages.([]any)
	if !ok {
		return dmgDeviceUnknown, "", errors.New("hdiutil info plist images is not an array")
	}
	var matched bool
	var mountedAt string
	var otherDevice string
	for _, item := range images {
		img, _ := item.(map[string]any)
		imgPath, _ := img["image-path"].(string)
		entities, _ := img["system-entities"].([]any)
		var claimsTarget bool
		var imgMount string
		var firstDev string
		for _, entry := range entities {
			node, _ := entry.(map[string]any)
			dev, _ := node["dev-entry"].(string)
			if firstDev == "" && dev != "" {
				firstDev = dev
			}
			if dmgDeviceParent(dev) == parent {
				claimsTarget = true
			}
			if mp, _ := node["mount-point"].(string); mp != "" && imgMount == "" {
				imgMount = mp
			}
		}
		if claimsTarget {
			if !sameDMGImagePath(rawImage, imgPath) {
				return dmgDeviceRecycled, "", fmt.Errorf("device %s now belongs to %q, not %q", target, imgPath, rawImage)
			}
			matched = true
			if imgMount != "" && mountedAt == "" {
				mountedAt = imgMount
			}
		} else if otherDevice == "" && sameDMGImagePath(rawImage, imgPath) {
			otherDevice = firstDev
			if otherDevice == "" {
				otherDevice = "<unknown>"
			}
		}
	}
	if !matched {
		if otherDevice != "" {
			return dmgDeviceUnknown, "", fmt.Errorf("image %q is still attached at %s", rawImage, otherDevice)
		}
		return dmgDeviceGone, "", nil
	}
	if mountedAt != "" {
		return dmgDeviceMounted, mountedAt, nil
	}
	return dmgDeviceUnmounted, "", nil
}

// Beyond Tauri's three hdiutil detach attempts, keep retrying on a busy device
// within a bounded window while verifying image ownership via hdiutil info.
// Never force a detach while any slice is mounted (which can lose writes), and
// never act on a device that is no longer proven to be our raw image.
func recoverBusyDMG(run releaseCommandRunner, rawImage, mount, target string, original os.FileInfo, busy error, wait func(time.Duration)) error {
	tried := []string{"hdiutil detach x3 (waited 6s)"}
	fail := func() error {
		return errors.Join(busy, fmt.Errorf("tried: %s", strings.Join(tried, "; ")))
	}
	recovered := func(how string) error {
		fmt.Fprintf(os.Stderr, "gouri: disk image %s was busy after detach retries; recovered via %s\n", target, how)
		return nil
	}
	checkGone := func() bool {
		if state, _, _ := inspectDMGDevice(run, target, rawImage); state == dmgDeviceGone {
			return true
		}
		return false
	}

	ejectTried := false
	state := dmgDeviceUnknown
	for attempt := 0; ; attempt++ {
		var mountedAt string
		var infoErr error
		state, mountedAt, infoErr = inspectDMGDevice(run, target, rawImage)
		switch state {
		case dmgDeviceGone:
			tried = append(tried, "hdiutil info (gone)")
			return recovered("device already detached")
		case dmgDeviceRecycled:
			tried = append(tried, fmt.Sprintf("hdiutil info (recycled: %v)", infoErr))
			return fail()
		case dmgDeviceUnknown:
			tried = append(tried, fmt.Sprintf("hdiutil info (unverified: %v)", infoErr))
			return fail()
		case dmgDeviceMounted:
			if attempt == 0 {
				tried = append(tried, fmt.Sprintf("hdiutil info (mounted at %s)", mountedAt))
			}
			if !ejectTried {
				ejectTried = true
				if mountedAt == mount {
					if err := ejectBusyDMG(run, mount, target, original, busy); err == nil {
						return recovered("diskutil eject " + mount)
					} else {
						tried = append(tried, fmt.Sprintf("diskutil eject %s (%v)", mount, err))
					}
				} else {
					tried = append(tried, fmt.Sprintf("skipped diskutil eject %s (mounted at %s)", mount, mountedAt))
				}
			}
		case dmgDeviceUnmounted:
			if attempt == 0 {
				tried = append(tried, "hdiutil info (unmounted)")
			}
			if !ejectTried {
				ejectTried = true
				if err := dmgCommand(run, "diskutil", "eject", target); err == nil {
					return recovered("diskutil eject " + target)
				} else {
					tried = append(tried, fmt.Sprintf("diskutil eject %s (%v)", target, err))
				}
			}
		}

		if attempt >= len(dmgBusyRecoveryWaits) {
			break
		}
		d := dmgBusyRecoveryWaits[attempt]
		wait(d)

		// Re-verify ownership right after waiting so we never touch a device
		// that disappeared or was recycled during the sleep.
		state, mountedAt, infoErr = inspectDMGDevice(run, target, rawImage)
		switch state {
		case dmgDeviceGone:
			tried = append(tried, fmt.Sprintf("hdiutil info after %s (gone)", d))
			return recovered("device detached during wait")
		case dmgDeviceRecycled:
			tried = append(tried, fmt.Sprintf("hdiutil info after %s (recycled: %v)", d, infoErr))
			return fail()
		case dmgDeviceUnknown:
			tried = append(tried, fmt.Sprintf("hdiutil info after %s (unverified: %v)", d, infoErr))
			return fail()
		}
		err := dmgCommand(run, "hdiutil", "detach", target)
		if err == nil {
			return recovered(fmt.Sprintf("hdiutil detach %s after %s wait", target, d))
		}
		tried = append(tried, fmt.Sprintf("hdiutil detach %s (after %s, %v)", target, d, err))
		if !dmgBusy(err) {
			if checkGone() {
				return recovered("device gone after detach error")
			}
			return fail()
		}
	}

	// Only force-detach as a last resort once a fresh check proves the device
	// is still our raw image with no mounted slice, so no writes can be lost.
	switch state {
	case dmgDeviceMounted:
		tried = append(tried, "skipped hdiutil detach -force (volume still mounted)")
		return fail()
	case dmgDeviceUnmounted:
		if err := dmgCommand(run, "hdiutil", "detach", "-force", target); err == nil {
			return recovered("hdiutil detach -force " + target)
		} else {
			tried = append(tried, fmt.Sprintf("hdiutil detach -force %s (%v)", target, err))
			if checkGone() {
				return recovered("device gone after force detach error")
			}
			return fail()
		}
	default:
		return fail()
	}
}

// If the ordinary retries still report EBUSY, ask Disk Arbitration to
// coordinate a normal eject. The device name may have been recycled while
// waiting. Check both the original mount and its device before proceeding.
// Never force an eject or follow a replacement mount.
func ejectBusyDMG(run releaseCommandRunner, mount, target string, original os.FileInfo, busy error) error {
	if original == nil || !original.IsDir() || !dmgDevice.MatchString(target) {
		return busy
	}
	info, err := os.Lstat(mount)
	if err != nil || !os.SameFile(original, info) {
		return busy
	}
	raw, err := run("diskutil", "info", "-plist", mount)
	if err != nil {
		return errors.Join(busy, formatReleaseCmdErr("verify busy image", err, raw))
	}
	metadata, err := parsePlistXML(raw)
	if err != nil || metadata["MountPoint"] != mount {
		return busy
	}
	node, _ := metadata["DeviceNode"].(string)
	parts := dmgDevice.FindStringSubmatch(node)
	if parts == nil || target != node && target != parts[1] {
		return busy
	}
	if err := dmgCommand(run, "diskutil", "eject", mount); err != nil {
		return errors.Join(busy, err)
	}
	return nil
}

// Keep the mount outside the staging tree. A failed detach must never expose
// the mounted directory to cleanup of the temporary files.
type dmgVolume struct {
	work, raw, app, background string
	icon                       bool
	layout                     tauriutils.DmgConfig
}

func (v dmgVolume) finish(volumes string, run releaseCommandRunner, wait func(time.Duration)) (err error) {
	name := filepath.Base(v.work)
	mount := filepath.Join(volumes, name)
	if _, e := os.Lstat(mount); !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("disk image mount path unavailable: %s", mount)
	}
	attachment, err := run("hdiutil", "attach", "-plist", "-mountpoint", mount, "-readwrite", "-noverify", "-noautoopen", "-nobrowse", v.raw)
	if err != nil {
		return formatReleaseCmdErr("hdiutil attach", err, attachment)
	}
	target := dmgDetachTarget(attachment, mount)
	info, statErr := os.Lstat(mount)
	defer func() {
		detach := detachDMG(run, target, wait)
		if detach != nil && dmgDevice.MatchString(target) {
			if dmgBusy(detach) {
				detach = recoverBusyDMG(run, v.raw, mount, target, info, detach, wait)
			} else if state, _, _ := inspectDMGDevice(run, target, v.raw); state == dmgDeviceGone {
				fmt.Fprintf(os.Stderr, "gouri: disk image %s was already detached after detach error\n", target)
				detach = nil
			}
		}
		if detach != nil {
			err = errors.Join(err, fmt.Errorf("detach disk image %s: %w", target, detach))
		}
	}()
	if target == mount || statErr != nil || !info.IsDir() {
		return fmt.Errorf("hdiutil did not confirm the disk image mount at %s", mount)
	}
	if v.icon {
		if err := dmgCommand(run, "SetFile", "-c", "icnC", filepath.Join(mount, ".VolumeIcon.icns")); err != nil {
			return err
		}
	}
	if dmgUseFinder() {
		if err := v.writeLayout(mount, run, wait); err != nil {
			return err
		}
	}

	// create-dmg runs this step even when CI skips Finder. Never follow
	// /Applications or links inside the app. Read-only metadata is OK.
	_, _ = run("chmod", "-RfP", "go-w", mount)
	if v.icon {
		if err := dmgCommand(run, "SetFile", "-a", "C", mount); err != nil {
			return err
		}
	}
	// Only remove the transient journal from our newly attached writable
	// image. Close the root before hdiutil attempts to eject the disk.
	if root, err := os.OpenRoot(mount); err == nil {
		_ = root.RemoveAll(".fseventsd")
		_ = root.Close()
	}
	return nil
}

func (v dmgVolume) writeLayout(mount string, run releaseCommandRunner, wait func(time.Duration)) error {
	script := filepath.Join(v.work, "layout.applescript")
	if err := os.WriteFile(script, []byte(dmgLayout), 0600); err != nil {
		return err
	}
	args := append([]string{script}, dmgLayoutArgs(filepath.Base(mount), v.app, v.background, v.layout)...)
	// Match create-dmg's Finder discovery (-1728) and post-save delays.
	wait(2 * time.Second)
	if err := dmgCommand(run, "osascript", args...); err != nil {
		return err
	}
	for range 30 {
		wait(time.Second)
		if info, err := os.Stat(filepath.Join(mount, ".DS_Store")); err == nil && info.Mode().IsRegular() {
			wait(4 * time.Second)
			return nil
		}
	}
	return errors.New("Finder did not save the disk image layout")
}
