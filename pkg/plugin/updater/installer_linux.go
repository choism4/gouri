//go:build linux

package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func platformInstaller(*Plugin) InstallerFunc {
	return func(ctx context.Context, artifactPath string, _ UpdateInfo) error {
		return installLinux(ctx, artifactPath, os.Getenv("APPIMAGE"))
	}
}

// installForRelaunch installs an update for InstallAndRelaunch on Linux: the AppImage
// at target ($APPIMAGE when empty) is replaced, or the .deb/.rpm installed, as Install
// does. It returns what to start again: target, else $APPIMAGE, else the running
// executable.
func installForRelaunch(_ swapConfig, artifactPath, target string) (string, bool, error) {
	if target == "" {
		target = os.Getenv("APPIMAGE")
	}
	if err := installLinux(context.Background(), artifactPath, target); err != nil {
		return "", true, fmt.Errorf("updater: %w", err)
	}
	if target == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", true, fmt.Errorf("updater: installed, but the executable to relaunch is unknown: %w", err)
		}
		target = exe
	}
	return target, true, nil
}

// defaultRelaunchRunner starts targetApp with the current arguments once currentPID
// has exited, as tauri's restart does after an update.
func defaultRelaunchRunner(targetApp string, currentPID int) error {
	return linuxRelaunch(targetApp, currentPID, os.Args[1:])
}

// linuxRelaunch spawns a helper in a new session (so it outlives the app and its
// terminal) that waits for pid to exit and then execs app with args.
func linuxRelaunch(app string, pid int, args []string) error {
	script := `pid="$1"; app="$2"; shift 2; while kill -0 "$pid" 2>/dev/null; do sleep 0.1; done; exec "$app" "$@"`
	cmd := exec.Command("/bin/sh", append([]string{"-c", script, "_", strconv.Itoa(pid), app}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// installLinux mirrors tauri-plugin-updater's Linux install. Tauri picks the installer
// from a bundle-type marker its bundler patches into the binary; Gouri picks it from
// the signed artifact itself: a .deb or .rpm package is installed with dpkg -i or
// rpm -U through pkexec, a graphical sudo prompt, or sudo; an AppImage (raw ELF or
// .tar.gz) replaces the running AppImage named by $APPIMAGE.
func installLinux(ctx context.Context, artifactPath, appImage string) error {
	kind, err := sniffArtifact(artifactPath)
	if err != nil {
		return err
	}
	switch kind {
	case artifactDeb:
		return installPackage(ctx, artifactPath, appImage, "dpkg", "-i", "deb")
	case artifactRPM:
		return installPackage(ctx, artifactPath, appImage, "rpm", "-U", "rpm")
	case artifactELF, artifactGzip:
		if appImage == "" {
			return fmt.Errorf("update is an AppImage but the app is not running from one ($APPIMAGE is unset)")
		}
		return replaceAppImage(appImage, artifactPath, kind == artifactGzip)
	default:
		return fmt.Errorf("update artifact is %s, not an AppImage, .deb or .rpm", kind)
	}
}

// tmpDirLocations are tried in order for temporary install files, as in Tauri: the
// system temp dir, the user cache dir, and the directory holding the app.
func tmpDirLocations(appPath string) []string {
	locs := []string{os.TempDir()}
	if cache, err := os.UserCacheDir(); err == nil {
		locs = append(locs, cache)
	}
	if appPath != "" {
		locs = append(locs, filepath.Dir(appPath))
	}
	return locs
}

// replaceAppImage swaps the running AppImage for the update, keeping a backup in a
// private temp dir on the same filesystem and restoring it if writing fails.
func replaceAppImage(target, artifactPath string, gz bool) error {
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	perm := info.Mode().Perm()
	// Check the payload before touching the current AppImage.
	var payload io.Reader
	if gz {
		data, err := appImageFromTarGz(artifactPath)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(data)
	} else {
		f, err := os.Open(artifactPath)
		if err != nil {
			return err
		}
		defer f.Close()
		payload = f
	}

	for _, loc := range tmpDirLocations(target) {
		dir, err := os.MkdirTemp(loc, "gouri_current_app")
		if err != nil {
			continue
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return err
		}
		backup := filepath.Join(dir, "current_app.AppImage")
		if err := os.Rename(target, backup); err != nil {
			_ = os.RemoveAll(dir)
			if errors.Is(err, syscall.EXDEV) {
				continue
			}
			return err
		}
		if err := writeFileFrom(target, payload, perm); err != nil {
			_ = os.Remove(target)
			if rerr := os.Rename(backup, target); rerr != nil {
				return fmt.Errorf("write update: %v; restoring the previous AppImage also failed: %w", err, rerr)
			}
			_ = os.RemoveAll(dir)
			return fmt.Errorf("write update: %w", err)
		}
		_ = os.RemoveAll(dir)
		return nil
	}
	return fmt.Errorf("no temporary directory on the same filesystem as %s", target)
}

func appImageFromTarGz(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("update archive contains no .AppImage")
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && strings.EqualFold(filepath.Ext(hdr.Name), ".AppImage") {
			return io.ReadAll(tr)
		}
	}
}

func writeFileFrom(path string, r io.Reader, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(path, perm)
}

// installPackage copies the package to a temp dir and installs it with privileges.
func installPackage(ctx context.Context, artifactPath, appPath, cmd, arg, ext string) error {
	for _, loc := range tmpDirLocations(appPath) {
		dir, err := os.MkdirTemp(loc, "gouri_"+ext+"_update")
		if err != nil {
			continue
		}
		pkg := filepath.Join(dir, "package."+ext)
		if err := copyFile(artifactPath, pkg); err != nil {
			_ = os.RemoveAll(dir)
			continue
		}
		// The package manager runs as root and must be able to read the package.
		_ = os.Chmod(dir, 0o755)
		_ = os.Chmod(pkg, 0o644)
		err = installWithPrivileges(ctx, pkg, cmd, arg)
		_ = os.RemoveAll(dir)
		return err
	}
	return fmt.Errorf("no writable temporary directory for the update package")
}

// installWithPrivileges tries pkexec, then a zenity/kdialog password prompt fed to
// sudo -S, then plain sudo, in tauri-plugin-updater's order.
func installWithPrivileges(ctx context.Context, pkg, cmd, arg string) error {
	if exec.CommandContext(ctx, "pkexec", cmd, arg, pkg).Run() == nil {
		return nil
	}
	if password, ok := graphicalPassword(ctx); ok {
		sudo := exec.CommandContext(ctx, "sudo", "-S", cmd, arg, pkg)
		sudo.Stdin = strings.NewReader(password + "\n")
		if sudo.Run() == nil {
			return nil
		}
	}
	sudo := exec.CommandContext(ctx, "sudo", cmd, arg, pkg)
	sudo.Stdin, sudo.Stdout, sudo.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := sudo.Run(); err != nil {
		return fmt.Errorf("%s %s failed with pkexec and sudo: %w", cmd, arg, err)
	}
	return nil
}

func graphicalPassword(ctx context.Context) (string, bool) {
	if out, err := exec.CommandContext(ctx, "zenity", "--password", "--title=Authentication Required", "--text=Enter your password to install the update:").Output(); err == nil {
		return strings.TrimSpace(string(out)), true
	}
	if out, err := exec.CommandContext(ctx, "kdialog", "--password", "Enter your password to install the update:").Output(); err == nil {
		return strings.TrimSpace(string(out)), true
	}
	return "", false
}
