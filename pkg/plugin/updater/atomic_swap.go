package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// SwapOption configures atomic .app bundle installation and relaunch behavior.
type SwapOption func(*swapConfig)

type swapConfig struct {
	backupSuffix   string
	renameFunc     func(oldpath, newpath string) error
	relaunchRunner func(targetApp string, currentPID int) error
}

// WithBackupSuffix overrides the backup suffix appended to targetApp during atomic swap.
// Defaults to ".bak.<pid>".
func WithBackupSuffix(suffix string) SwapOption {
	return func(c *swapConfig) {
		if strings.TrimSpace(suffix) != "" {
			c.backupSuffix = suffix
		}
	}
}

// WithRenameFunc injects a custom rename function (defaults to os.Rename).
// Primarily useful for testing rollback paths cleanly.
func WithRenameFunc(fn func(oldpath, newpath string) error) SwapOption {
	return func(c *swapConfig) {
		if fn != nil {
			c.renameFunc = fn
		}
	}
}

// WithRelaunchRunner injects a custom detached relaunch runner for InstallAndRelaunch.
func WithRelaunchRunner(fn func(targetApp string, currentPID int) error) SwapOption {
	return func(c *swapConfig) {
		if fn != nil {
			c.relaunchRunner = fn
		}
	}
}

func buildSwapConfig(opts []SwapOption) swapConfig {
	cfg := swapConfig{
		backupSuffix:   fmt.Sprintf(".bak.%d", os.Getpid()),
		renameFunc:     os.Rename,
		relaunchRunner: defaultRelaunchRunner,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// InstallBundle extracts an update archive (.tar.gz or .zip) containing a macOS .app
// bundle into a staging directory on the same filesystem as targetApp, then performs
// an atomic swap with automatic rollback on failure:
//
//  1. targetApp -> targetApp.bak.<pid>
//  2. staged.app -> targetApp
//  3. on error: restore backup cleanly; on success: remove backup.
func InstallBundle(archivePath, targetApp string, opts ...SwapOption) error {
	archivePath = filepath.Clean(strings.TrimSpace(archivePath))
	targetApp = filepath.Clean(strings.TrimSpace(targetApp))
	if archivePath == "" || archivePath == "." {
		return errors.New("updater: archive path is required")
	}
	if targetApp == "" || targetApp == "." {
		return errors.New("updater: target .app path is required")
	}

	cfg := buildSwapConfig(opts)
	parentDir := filepath.Dir(targetApp)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return fmt.Errorf("updater: ensure target parent dir %q: %w", parentDir, err)
	}

	// Stage on the exact same parent directory/filesystem so os.Rename is atomic.
	stagingDir, err := os.MkdirTemp(parentDir, ".gouri-update-stage-*")
	if err != nil {
		return fmt.Errorf("updater: create same-fs staging dir: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	if err := extractUpdateArchive(archivePath, stagingDir); err != nil {
		return fmt.Errorf("updater: extract update archive %q: %w", archivePath, err)
	}

	stagedApp, err := findExtractedAppBundle(stagingDir)
	if err != nil {
		return fmt.Errorf("updater: locate .app bundle in archive: %w", err)
	}

	backupPath := targetApp + cfg.backupSuffix
	if _, err := os.Lstat(backupPath); err == nil {
		if rmErr := os.RemoveAll(backupPath); rmErr != nil {
			return fmt.Errorf("updater: clean stale backup %q: %w", backupPath, rmErr)
		}
	}

	hadTarget := false
	if _, err := os.Lstat(targetApp); err == nil {
		hadTarget = true
		if err := cfg.renameFunc(targetApp, backupPath); err != nil {
			return fmt.Errorf("updater: move existing bundle to backup %q: %w", backupPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("updater: stat target bundle %q: %w", targetApp, err)
	}

	if err := cfg.renameFunc(stagedApp, targetApp); err != nil {
		if hadTarget {
			if restoreErr := os.Rename(backupPath, targetApp); restoreErr != nil {
				return fmt.Errorf("updater: swap staged bundle into %q failed (%w); rollback from %q also failed: %v", targetApp, err, backupPath, restoreErr)
			}
		}
		return fmt.Errorf("updater: swap staged bundle into %q failed (rolled back): %w", targetApp, err)
	}

	if hadTarget {
		_ = os.RemoveAll(backupPath)
	}
	return nil
}

// InstallAndRelaunch performs InstallBundle followed by scheduling a detached relaunch
// of targetApp after the current process exits.
func InstallAndRelaunch(archivePath, targetApp string, opts ...SwapOption) error {
	if err := InstallBundle(archivePath, targetApp, opts...); err != nil {
		return err
	}
	cfg := buildSwapConfig(opts)
	if cfg.relaunchRunner != nil {
		if err := cfg.relaunchRunner(filepath.Clean(targetApp), os.Getpid()); err != nil {
			return fmt.Errorf("updater: schedule relaunch for %q: %w", targetApp, err)
		}
	}
	return nil
}

// NewBundleInstaller returns an InstallerFunc that atomically swaps targetApp from
// the verified update archive and optionally schedules a detached relaunch.
func NewBundleInstaller(targetApp string, relaunch bool, opts ...SwapOption) InstallerFunc {
	return func(_ context.Context, artifactPath string, _ UpdateInfo) error {
		if relaunch {
			return InstallAndRelaunch(artifactPath, targetApp, opts...)
		}
		return InstallBundle(artifactPath, targetApp, opts...)
	}
}

// CurrentAppBundlePath returns the enclosing macOS .app bundle path for the running
// executable (e.g. "/Applications/MyApp.app"), or "" when not running inside a .app bundle.
func CurrentAppBundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return appBundlePathFromExecutable(exe)
}

func appBundlePathFromExecutable(exePath string) string {
	cur := filepath.Clean(exePath)
	for {
		if strings.HasSuffix(strings.ToLower(cur), ".app") {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func defaultRelaunchRunner(targetApp string, currentPID int) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("detached .app relaunch requires macOS (current OS: %s)", runtime.GOOS)
	}
	// Spawn a detached POSIX helper that waits for currentPID to exit and then runs `open -n <targetApp>`.
	script := `pid="$1"; app="$2"; while kill -0 "$pid" 2>/dev/null; do sleep 0.1; done; open -n "$app"`
	cmd := exec.Command("/bin/sh", "-c", script, "_", strconv.Itoa(currentPID), targetApp)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func extractUpdateArchive(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	var magic [4]byte
	n, _ := io.ReadFull(f, magic[:])
	_ = f.Close()

	lower := strings.ToLower(archivePath)
	switch {
	case n >= 2 && magic[0] == 0x1f && magic[1] == 0x8b:
		return extractTarGz(archivePath, destDir)
	case n >= 4 && bytes.Equal(magic[:4], []byte{'P', 'K', 0x03, 0x04}):
		return extractZip(archivePath, destDir)
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return extractTarGz(archivePath, destDir)
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(archivePath, destDir)
	default:
		return fmt.Errorf("unsupported archive format for %q (expected .tar.gz or .zip)", filepath.Base(archivePath))
	}
}

func extractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip stream: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	cleanDest := filepath.Clean(destDir)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}
		if hdr.Name == "" || hdr.Name == "." || hdr.Name == "./" {
			continue
		}

		targetPath, err := safeExtractPath(cleanDest, hdr.Name)
		if err != nil {
			return err
		}
		if err := ensureNoSymlinkInPath(cleanDest, targetPath); err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			perm := os.FileMode(hdr.Mode).Perm()
			if perm == 0 {
				perm = 0o755
			}
			if err := os.MkdirAll(targetPath, perm); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return err
			}
			if err := validateSymlinkTarget(cleanDest, targetPath, hdr.Linkname); err != nil {
				return err
			}
			_ = os.RemoveAll(targetPath)
			if err := os.Symlink(hdr.Linkname, targetPath); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(hdr.Mode).Perm()
			if perm == 0 {
				perm = 0o644
			}
			out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			_ = os.Chmod(targetPath, perm)
		}
	}
	return nil
}

func extractZip(archivePath, destDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip archive: %w", err)
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir)
	for _, zf := range zr.File {
		if zf.Name == "" || zf.Name == "." || zf.Name == "./" {
			continue
		}
		targetPath, err := safeExtractPath(cleanDest, zf.Name)
		if err != nil {
			return err
		}
		if err := ensureNoSymlinkInPath(cleanDest, targetPath); err != nil {
			return err
		}

		mode := zf.Mode()
		if zf.FileInfo().IsDir() {
			perm := mode.Perm()
			if perm == 0 {
				perm = 0o755
			}
			if err := os.MkdirAll(targetPath, perm); err != nil {
				return err
			}
			continue
		}

		if mode&os.ModeSymlink != 0 {
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			linkBytes, readErr := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			if readErr != nil {
				return readErr
			}
			linkTarget := string(linkBytes)
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return err
			}
			if err := validateSymlinkTarget(cleanDest, targetPath, linkTarget); err != nil {
				return err
			}
			_ = os.RemoveAll(targetPath)
			if err := os.Symlink(linkTarget, targetPath); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm|0o600)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		_ = os.Chmod(targetPath, perm)
	}
	return nil
}

func safeExtractPath(destRoot, entryName string) (string, error) {
	cleanedName := filepath.Clean(filepath.FromSlash(entryName))
	if filepath.IsAbs(cleanedName) || strings.HasPrefix(cleanedName, ".."+string(filepath.Separator)) || cleanedName == ".." {
		return "", fmt.Errorf("archive entry %q escapes staging directory", entryName)
	}
	target := filepath.Clean(filepath.Join(destRoot, cleanedName))
	rel, err := filepath.Rel(destRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q escapes staging directory", entryName)
	}
	return target, nil
}

// ensureNoSymlinkInPath rejects an entry whose path inside destRoot runs through a
// symlink that an earlier archive entry created. safeExtractPath and
// validateSymlinkTarget only reason about paths lexically, but the OS follows links:
// with "a" -> "." and "a/b/l" -> "../..", the link is lexically inside the staging
// directory yet physically points above it, and a later "a/b/l/file" entry would be
// written outside. The tar crate used by Tauri's updater guards this the same way
// (unpack_in canonicalizes the parent and checks it stays under the destination).
// A symlink as the final component is also refused, because creating a file or
// directory there would follow it.
func ensureNoSymlinkInPath(destRoot, targetPath string) error {
	rel, err := filepath.Rel(destRoot, targetPath)
	if err != nil || rel == "." {
		return nil
	}
	cur := destRoot
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive entry %q is written through symlink %q", targetPath, cur)
		}
	}
	return nil
}

func validateSymlinkTarget(destRoot, linkPath, linkTarget string) error {
	if filepath.IsAbs(linkTarget) {
		return fmt.Errorf("archive symlink %q has forbidden absolute target %q", linkPath, linkTarget)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), linkTarget))
	rel, err := filepath.Rel(destRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("archive symlink %q -> %q escapes staging directory", linkPath, linkTarget)
	}
	return nil
}

func findExtractedAppBundle(stagingDir string) (string, error) {
	entries, err := os.ReadDir(stagingDir)
	if err != nil {
		return "", err
	}
	// 1. Direct top-level *.app directory.
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".app") {
			return filepath.Join(stagingDir, e.Name()), nil
		}
	}
	// 2. One level down (e.g. archive wrapped in a single release folder).
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "__MACOSX") {
			continue
		}
		subDir := filepath.Join(stagingDir, e.Name())
		subEntries, subErr := os.ReadDir(subDir)
		if subErr != nil {
			continue
		}
		for _, se := range subEntries {
			if se.IsDir() && strings.HasSuffix(strings.ToLower(se.Name()), ".app") {
				return filepath.Join(subDir, se.Name()), nil
			}
		}
	}
	return "", errors.New("no .app bundle found inside update archive")
}
