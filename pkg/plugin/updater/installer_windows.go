//go:build windows

package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/desktopowner"
)

var (
	shell32           = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)

// shellExecute runs file with parameters via ShellExecuteW("open"), which (unlike
// CreateProcess) shows the UAC prompt an installer manifest asks for. Tests replace it.
var shellExecute = func(file, parameters string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	f, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	params, err := syscall.UTF16PtrFromString(parameters)
	if err != nil {
		return err
	}
	const swShow = 5
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(params)), 0, swShow)
	// ShellExecuteW reports failure as a return value <= 32, not through GetLastError.
	if r <= 32 {
		return fmt.Errorf("ShellExecuteW(%q) failed with code %d", file, r)
	}
	return nil
}

// exitProcess ends the app once the installer is running, as tauri-plugin-updater
// does, so the installer can replace its files. Tests replace it.
var exitProcess = os.Exit

func platformInstaller(p *Plugin) InstallerFunc {
	cfg := p.windows
	return func(ctx context.Context, artifactPath string, info UpdateInfo) error {
		// Run exactly the bytes verified now: they are staged from memory, never
		// read back from a path.
		verified, err := verifiedBytesFromInstallContext(ctx, artifactPath, info)
		if err != nil {
			return err
		}
		ic, _ := ctx.Value(installContextKey{}).(installContext)
		return installWindows(verified, info, cfg, ic.restartAfterInstall, os.Args[1:])
	}
}

// installForRelaunch runs the installer for InstallAndRelaunch on Windows with the
// restart switches: the installer starts the app again, so there is nothing for the
// relaunch runner to do.
func installForRelaunch(cfg swapConfig, verified []byte, _ string) (string, error) {
	if err := installWindows(verified, UpdateInfo{}, cfg.windows, true, os.Args[1:]); err != nil {
		return "", fmt.Errorf("updater: %w", err)
	}
	return "", nil
}

// relaunchInstallerAvailable: InstallAndRelaunch installs non-.app updates itself.
const relaunchInstallerAvailable = true

// exitForRelaunch does nothing: installWindows has already exited.
func exitForRelaunch() {}

// defaultRelaunchRunner is only reached for a .app target, which Windows cannot run.
func defaultRelaunchRunner(targetApp string, _ int) error {
	return fmt.Errorf("cannot relaunch %q: on Windows the installer relaunches the app (pass the NSIS or MSI update to InstallAndRelaunch)", targetApp)
}

// installWindows mirrors tauri-plugin-updater's Windows install: an NSIS setup .exe or
// an .msi (optionally inside a .zip, as v1-compatible artifacts are) given as its
// verified bytes is launched with the install-mode switches, then the app exits.
//
// The installer runs elevated after the UAC prompt, so it is staged (see stage) where
// no process of this user can change it or add files beside it, and rechecked against
// the verified bytes through held handles right before launch. %TEMP% would let any
// process of the user swap it.
//
// beforeExit runs once the installer has started, just before the app exits.
func installWindows(verified []byte, info UpdateInfo, cfg WindowsConfig, restart bool, currentArgs []string, beforeExit ...func()) (err error) {
	if err := cfg.InstallMode.validate(); err != nil {
		return err
	}
	entries, installer, err := installerEntries(verified)
	if err != nil {
		return err
	}
	staged, err := stage("gouri-"+sanitizeFileName(info.Version)+"-updater-", entries)
	if err != nil {
		return err
	}
	// The installer keeps running after the app exits, so the directory stays on
	// success, and the holds last until the process ends.
	defer func() {
		if err != nil {
			staged.remove()
		}
	}()
	installer = filepath.Join(staged.dir, installer)

	file, params := installer, ""
	if strings.EqualFold(filepath.Ext(installer), ".msi") {
		file = "msiexec.exe"
		if root := os.Getenv("SYSTEMROOT"); root != "" {
			file = filepath.Join(root, "System32", "msiexec.exe")
		}
		params = msiParameters(installer, cfg.InstallMode, restart, currentArgs, cfg.InstallerArgs)
	} else {
		params = nsisParameters(cfg.InstallMode, restart, currentArgs, cfg.InstallerArgs)
	}
	if err := staged.verify(); err != nil {
		return err
	}
	if err := shellExecute(file, params); err != nil {
		return err
	}
	for _, fn := range beforeExit {
		if fn != nil {
			fn()
		}
	}
	if svc := desktopowner.ProcessService(); svc != nil {
		svc.Cleanup()
	}
	exitProcess(0)
	// Only reached when exitProcess is replaced (tests).
	staged.release()
	return nil
}

// installerEntries returns what to stage for an update artifact and the relative
// path of the installer to launch: the .exe or .msi itself, or the contents of a .zip
// (whose first top-level .exe or .msi by name is the installer).
func installerEntries(data []byte) ([]stagedEntry, string, error) {
	switch kind := sniffBytes(data); kind {
	case artifactExe:
		// ShellExecute picks the handler by extension, and the download has none.
		return []stagedEntry{{rel: "installer.exe", data: data}}, "installer.exe", nil
	case artifactMSI:
		return []stagedEntry{{rel: "installer.msi", data: data}}, "installer.msi", nil
	case artifactZip:
		entries, installer, err := zipEntries(data)
		if err != nil {
			return nil, "", fmt.Errorf("extract update archive: %w", err)
		}
		if installer == "" {
			return nil, "", fmt.Errorf("update archive contains no .exe or .msi installer")
		}
		return entries, installer, nil
	default:
		return nil, "", fmt.Errorf("update artifact is %s, not an NSIS .exe, .msi or .zip", kind)
	}
}

// zipEntries lists a .zip's directories (parents first) and files, refusing paths
// that escape it, links and duplicates.
func zipEntries(data []byte) ([]stagedEntry, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", fmt.Errorf("open zip archive: %w", err)
	}
	const root = `C:\root`
	dirs := map[string]bool{}
	var files []stagedEntry
	seen := map[string]bool{}
	addDir := func(rel string) {
		for ; rel != "." && rel != ""; rel = filepath.Dir(rel) {
			dirs[rel] = true
		}
	}
	for _, zf := range zr.File {
		if zf.Name == "" || zf.Name == "." || zf.Name == "./" {
			continue
		}
		target, err := safeExtractPath(root, zf.Name)
		if err != nil {
			return nil, "", err
		}
		rel, _ := filepath.Rel(root, target)
		if rel == "." {
			continue
		}
		if zf.FileInfo().IsDir() {
			addDir(rel)
			continue
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("archive entry %q is a link", zf.Name)
		}
		key := strings.ToLower(rel)
		if seen[key] {
			return nil, "", fmt.Errorf("archive entry %q appears twice", zf.Name)
		}
		seen[key] = true
		addDir(filepath.Dir(rel))
		rc, err := zf.Open()
		if err != nil {
			return nil, "", err
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return nil, "", err
		}
		files = append(files, stagedEntry{rel: rel, data: b})
	}
	var entries []stagedEntry
	for d := range dirs {
		if seen[strings.ToLower(d)] {
			return nil, "", fmt.Errorf("archive entry %q is both a file and a directory", d)
		}
		entries = append(entries, stagedEntry{rel: d, dir: true})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel }) // parents sort before children
	entries = append(entries, files...)

	installer := ""
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.rel))
		if !strings.ContainsRune(f.rel, filepath.Separator) && (ext == ".exe" || ext == ".msi") && (installer == "" || f.rel < installer) {
			installer = f.rel
		}
	}
	return entries, installer, nil
}

func sanitizeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, s)
}
