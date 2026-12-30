//go:build darwin

package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

type probeHolder struct {
	cmd  *exec.Cmd
	done chan error
	once sync.Once
}

func startProbeHolder(t *testing.T, target string, holdFor time.Duration) *probeHolder {
	t.Helper()
	// Open the target read-only and sleep while keeping the fd open.
	script := `import os, sys, time
path = sys.argv[1]
dur = float(sys.argv[2])
try:
    fd = os.open(path, os.O_RDONLY)
except Exception as e:
    print(f"OPEN_ERR:{e}", flush=True)
    sys.exit(2)
print(f"OPEN_OK:{path}", flush=True)
time.sleep(dur)
os.close(fd)
print(f"CLOSED:{path}", flush=True)
`
	cmd := exec.Command("python3", "-c", script, target, fmt.Sprintf("%.1f", holdFor.Seconds()))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("holder stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start holder: %v", err)
	}
	h := &probeHolder{cmd: cmd, done: make(chan error, 1)}
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		err := cmd.Wait()
		t.Fatalf("holder exited before opening %s: err=%v stderr=%s", target, err, stderr.String())
	}
	line := scanner.Text()
	t.Logf("[holder] %s", line)
	if !strings.HasPrefix(line, "OPEN_OK:") {
		_ = cmd.Wait()
		t.Fatalf("holder failed to open %s: %s stderr=%s", target, line, stderr.String())
	}
	go func() {
		for scanner.Scan() {
			t.Logf("[holder] %s", scanner.Text())
		}
		h.done <- cmd.Wait()
	}()
	return h
}

func (h *probeHolder) stop() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		_ = h.cmd.Process.Kill()
		<-h.done
	})
}

func realCmdRunner(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

func probeExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func createProbeRawDMG(t *testing.T, work, marker string) string {
	t.Helper()
	src := filepath.Join(work, "src")
	if err := os.MkdirAll(src, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "marker.txt"), []byte(marker), 0644); err != nil {
		t.Fatal(err)
	}
	raw := filepath.Join(work, "writable.dmg")
	out, err := realCmdRunner("hdiutil", "create", "-volname", "BusyProbe", "-fs", "HFS+", "-srcfolder", src, "-format", "UDRW", raw)
	if err != nil {
		t.Fatalf("hdiutil create failed: %v\n%s", err, string(out))
	}
	return raw
}

func cleanupProbeImage(t *testing.T, raw, dev string) {
	t.Helper()
	if dev == "" {
		return
	}
	state, _, _ := inspectProbeAttachment(raw, dev)
	if state == "gone" || state == "recycled" {
		return
	}
	out, err := realCmdRunner("hdiutil", "detach", dev)
	if err != nil {
		t.Logf("[cleanup] hdiutil detach %s failed (%v): %s", dev, err, strings.TrimSpace(string(out)))
		out2, err2 := realCmdRunner("hdiutil", "detach", "-force", dev)
		t.Logf("[cleanup] hdiutil detach -force %s err=%v out=%s", dev, err2, strings.TrimSpace(string(out2)))
	} else {
		t.Logf("[cleanup] detached %s", dev)
	}
}

func inspectProbeAttachment(raw, dev string) (state, infoText string, mounted bool) {
	out, err := realCmdRunner("hdiutil", "info", "-plist")
	if err != nil {
		return "unknown", fmt.Sprintf("hdiutil info err=%v out=%s", err, string(out)), false
	}
	parsed, err := parsePlistXML(out)
	if err != nil {
		return "unknown", fmt.Sprintf("parse err=%v", err), false
	}
	images, _ := parsed["images"].([]any)
	parent := dev
	if m := dmgDevice.FindStringSubmatch(dev); m != nil {
		parent = m[1]
	}
	canonRaw, _ := filepath.EvalSymlinks(raw)
	if canonRaw == "" {
		canonRaw = filepath.Clean(raw)
	}
	for _, item := range images {
		img, _ := item.(map[string]any)
		imgPath, _ := img["image-path"].(string)
		canonImg, _ := filepath.EvalSymlinks(imgPath)
		if canonImg == "" {
			canonImg = filepath.Clean(imgPath)
		}
		entities, _ := img["system-entities"].([]any)
		var claims bool
		var mountPoints []string
		var devs []string
		for _, e := range entities {
			n, _ := e.(map[string]any)
			d, _ := n["dev-entry"].(string)
			if d != "" {
				devs = append(devs, d)
			}
			if dm := dmgDevice.FindStringSubmatch(d); dm != nil && dm[1] == parent {
				claims = true
			}
			if mp, _ := n["mount-point"].(string); mp != "" {
				mountPoints = append(mountPoints, mp)
			}
		}
		if claims {
			if canonImg != canonRaw {
				return "recycled", fmt.Sprintf("image-path=%q devs=%v mounts=%v", imgPath, devs, mountPoints), len(mountPoints) > 0
			}
			return "ours", fmt.Sprintf("image-path=%q devs=%v mounts=%v", imgPath, devs, mountPoints), len(mountPoints) > 0
		}
	}
	return "gone", "not present in hdiutil info -plist", false
}

func rawDevicePath(dev string) string {
	return strings.Replace(dev, "/dev/disk", "/dev/rdisk", 1)
}

func verifyConvertedDMG(t *testing.T, work, raw, wantMarker string) {
	t.Helper()
	final := filepath.Join(work, "final.dmg")
	out, err := realCmdRunner("hdiutil", "convert", raw, "-format", "UDZO", "-o", final)
	if err != nil {
		t.Fatalf("hdiutil convert failed: %v\n%s", err, string(out))
	}
	t.Logf("[verify] hdiutil convert OK: %s", strings.TrimSpace(string(out)))

	vout, verr := realCmdRunner("hdiutil", "verify", final)
	if verr != nil {
		t.Fatalf("hdiutil verify failed: %v\n%s", verr, string(vout))
	}
	t.Logf("[verify] hdiutil verify OK: %s", strings.TrimSpace(string(vout)))

	mnt := filepath.Join("/Volumes", "gouri-verify-"+filepath.Base(work))
	aout, aerr := realCmdRunner("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mnt, final)
	if aerr != nil {
		t.Fatalf("hdiutil attach final failed: %v\n%s", aerr, string(aout))
	}
	defer func() {
		dout, derr := realCmdRunner("hdiutil", "detach", mnt)
		if derr != nil {
			t.Logf("[verify] detach final err=%v out=%s", derr, strings.TrimSpace(string(dout)))
		}
	}()
	data, err := os.ReadFile(filepath.Join(mnt, "marker.txt"))
	if err != nil {
		t.Fatalf("read marker.txt from converted dmg: %v", err)
	}
	if string(data) != wantMarker {
		t.Fatalf("marker mismatch: got %q want %q", string(data), wantMarker)
	}
	wdata, err := os.ReadFile(filepath.Join(mnt, "written.txt"))
	if err != nil {
		t.Fatalf("read written.txt from converted dmg: %v", err)
	}
	if string(wdata) != wantMarker {
		t.Fatalf("written.txt mismatch: got %q want %q", string(wdata), wantMarker)
	}
	t.Logf("[verify] marker.txt and written.txt verified OK: %q", string(data))
}

func TestRealDMGBusyProbe(t *testing.T) {
	if os.Getenv("GOURI_REAL_DMG_BUSY_PROBE") != "1" {
		t.Skip("set GOURI_REAL_DMG_BUSY_PROBE=1 (GitHub Actions only)")
	}
	t.Setenv("CI", "true")
	t.Setenv("TAURI_BUNDLER_DMG_IGNORE_CI", "")

	mode := os.Getenv("GOURI_PROBE_CASE")
	const marker = "gouri-dmg-busy-probe-content\n"

	// Baseline: confirm plain hdiutil detach gives exit 16 and record mount state.
	if mode == "baseline" {
		work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-base-")
		if err != nil {
			t.Fatal(err)
		}
		raw := createProbeRawDMG(t, work, marker)
		mount := filepath.Join("/Volumes", filepath.Base(work))
		aout, aerr := realCmdRunner("hdiutil", "attach", "-plist", "-mountpoint", mount, "-readwrite", "-noverify", "-noautoopen", "-nobrowse", raw)
		if aerr != nil {
			t.Fatalf("attach failed: %v\n%s", aerr, string(aout))
		}
		target := dmgDetachTarget(aout, mount)
		rawDev := rawDevicePath(target)
		sliceDev := target + "s1"
		rawSlice := rawDevicePath(sliceDev)
		t.Logf("[baseline] target=%s rawDev=%s slice=%s rawSlice=%s mount=%s", target, rawDev, sliceDev, rawSlice, mount)
		lsOut, _ := realCmdRunner("ls", "-la", target, rawDev)
		t.Logf("[baseline] ls: %s", strings.TrimSpace(string(lsOut)))
		if lsSlice, err := realCmdRunner("ls", "-la", sliceDev, rawSlice); err == nil {
			t.Logf("[baseline] ls slice: %s", strings.TrimSpace(string(lsSlice)))
		}

		// Try raw whole-disk device first; if it does not return exit 16, try one other way (slice raw device).
		candidates := []string{rawDev, rawSlice}
		var chosen string
		for i, cand := range candidates {
			if i == 1 {
				t.Logf("[baseline] first candidate did not give exit 16; trying one other way: %s", cand)
				// Re-attach if the previous plain detach succeeded.
				st, _, _ := inspectProbeAttachment(raw, target)
				if st == "gone" {
					aout, aerr = realCmdRunner("hdiutil", "attach", "-plist", "-mountpoint", mount, "-readwrite", "-noverify", "-noautoopen", "-nobrowse", raw)
					if aerr != nil {
						t.Fatalf("re-attach failed: %v\n%s", aerr, string(aout))
					}
					target = dmgDetachTarget(aout, mount)
					cand = rawDevicePath(target + "s1")
					t.Logf("[baseline] re-attached target=%s trying %s", target, cand)
				}
			}
			h := startProbeHolder(t, cand, 30*time.Second)
			dout, derr := realCmdRunner("hdiutil", "detach", target)
			code := probeExitCode(derr)
			st, infoText, isMounted := inspectProbeAttachment(raw, target)
			_, lstatErr := os.Lstat(mount)
			dinfo, dinfoErr := realCmdRunner("diskutil", "info", "-plist", target)
			t.Logf("[baseline] holder=%s hdiutil detach %s -> exit=%d out=%q", cand, target, code, strings.TrimSpace(string(dout)))
			t.Logf("[baseline] after detach: state=%s mounted=%v %s lstatErr=%v", st, isMounted, infoText, lstatErr)
			if dinfoErr == nil {
				if mp, err := parsePlistXML(dinfo); err == nil {
					t.Logf("[baseline] diskutil info MountPoint=%v DeviceNode=%v", mp["MountPoint"], mp["DeviceNode"])
				}
			} else {
				t.Logf("[baseline] diskutil info err=%v out=%q", dinfoErr, strings.TrimSpace(string(dinfo)))
			}
			h.stop()
			if code == 16 {
				chosen = cand
				break
			}
		}
		cleanupProbeImage(t, raw, target)
		if chosen == "" {
			t.Fatalf("neither candidate reproduced exit status 16")
		}
		if envFile := os.Getenv("GITHUB_ENV"); envFile != "" {
			kind := "whole"
			if strings.HasSuffix(chosen, "s1") {
				kind = "slice"
			}
			if f, err := os.OpenFile(envFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); err == nil {
				_, _ = fmt.Fprintf(f, "PROBE_HOLDER_KIND=%s\n", kind)
				_ = f.Close()
			}
		}
		t.Logf("[baseline] reproduced exit 16 using holder kind=%s (%s)", map[bool]string{true: "slice", false: "whole"}[strings.HasSuffix(chosen, "s1")], chosen)
		return
	}

	// Cases a, a-main, b, c.
	holderKind := os.Getenv("PROBE_HOLDER_KIND")
	if holderKind == "" {
		holderKind = "whole"
	}
	var holdDur time.Duration
	var holdFileOnMount bool
	var checkVerify bool
	var expectErr bool
	switch mode {
	case "a", "a-main":
		holdDur = 10 * time.Second
		checkVerify = mode == "a"
	case "b":
		// Longer than the 30s bounded wait (6s + 24s).
		holdDur = 45 * time.Second
		checkVerify = true
	case "c":
		holdDur = 60 * time.Second
		holdFileOnMount = true
		expectErr = true
	default:
		t.Fatalf("unknown GOURI_PROBE_CASE=%q", mode)
	}

	work, err := os.MkdirTemp(t.TempDir(), "gouri-dmg-"+mode+"-")
	if err != nil {
		t.Fatal(err)
	}
	raw := createProbeRawDMG(t, work, marker)
	mount := filepath.Join("/Volumes", filepath.Base(work))
	start := time.Now()
	var target string
	var holder *probeHolder
	var holderStarted bool
	var forceCalled bool
	var cmds []string

	defer func() {
		holder.stop()
		cleanupProbeImage(t, raw, target)
	}()

	run := func(name string, args ...string) ([]byte, error) {
		if name == "hdiutil" && len(args) > 0 && args[0] == "detach" {
			if !holderStarted {
				holderStarted = true
				if werr := os.WriteFile(filepath.Join(mount, "written.txt"), []byte(marker), 0644); werr != nil {
					t.Fatalf("write written.txt on mounted volume: %v", werr)
				}
				htarget := rawDevicePath(target)
				if holderKind == "slice" {
					htarget = rawDevicePath(target + "s1")
				}
				if holdFileOnMount {
					htarget = filepath.Join(mount, "marker.txt")
				}
				t.Logf("[%s +%.2fs] starting holder on %s for %s", mode, time.Since(start).Seconds(), htarget, holdDur)
				holder = startProbeHolder(t, htarget, holdDur)
			}
			if slices.Contains(args, "-force") {
				forceCalled = true
			}
		}
		cmdStr := name + " " + strings.Join(args, " ")
		t0 := time.Since(start).Seconds()
		out, err := realCmdRunner(name, args...)
		t1 := time.Since(start).Seconds()
		if name == "hdiutil" && len(args) > 0 && args[0] == "attach" {
			target = dmgDetachTarget(out, mount)
			t.Logf("[%s +%.2fs->%.2fs] %s -> exit=%d target=%s", mode, t0, t1, cmdStr, probeExitCode(err), target)
		} else if name == "hdiutil" && len(args) > 0 && args[0] == "info" {
			st, infoText, isMounted := inspectProbeAttachment(raw, target)
			t.Logf("[%s +%.2fs->%.2fs] %s -> exit=%d state=%s mounted=%v %s", mode, t0, t1, cmdStr, probeExitCode(err), st, isMounted, infoText)
		} else {
			t.Logf("[%s +%.2fs->%.2fs] %s -> exit=%d out=%q", mode, t0, t1, cmdStr, probeExitCode(err), strings.TrimSpace(string(out)))
		}
		cmds = append(cmds, cmdStr)
		return out, err
	}
	wait := func(d time.Duration) {
		t.Logf("[%s +%.2fs] wait %s", mode, time.Since(start).Seconds(), d)
		time.Sleep(d)
	}

	v := dmgVolume{work: work, raw: raw, app: "Demo.app", layout: tauriutils.DefaultDmgConfig()}
	finishErr := v.finish("/Volumes", run, wait)
	t.Logf("[%s +%.2fs] finishErr=%v forceCalled=%v", mode, time.Since(start).Seconds(), finishErr, forceCalled)

	if mode == "a-main" {
		if finishErr == nil {
			t.Fatalf("[a-main] expected main code to fail, but it succeeded")
		}
		t.Logf("[a-main] confirmed failure on main: %v", finishErr)
		return
	}
	if expectErr {
		if finishErr == nil {
			t.Fatalf("[%s] expected error while file on mounted volume stays open, got nil", mode)
		}
		if forceCalled {
			t.Fatalf("[%s] MUST NOT call -force while volume is mounted", mode)
		}
		return
	}
	if finishErr != nil {
		// For case b, record cleanly even if forced detach itself was rejected by macOS.
		if mode == "b" {
			t.Logf("[b] finish returned error after bounded wait (holder still open): %v", finishErr)
			return
		}
		t.Fatalf("[%s] expected success, got: %v", mode, finishErr)
	}
	if checkVerify {
		verifyConvertedDMG(t, work, raw, marker)
	}
}
