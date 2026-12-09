//go:build windows

package updater

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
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
		// Run exactly the bytes verified now, not the path reopened later; the copy is
		// removed once the installer has started, before the app exits.
		verified, cleanup, err := verifiedFromInstallContext(ctx, artifactPath, info)
		if err != nil {
			return err
		}
		if err := installWindows(verified, info, cfg, true, os.Args[1:], cleanup); err != nil {
			cleanup()
			return err
		}
		return nil
	}
}

// installForRelaunch runs the installer for InstallAndRelaunch on Windows with the
// restart switches: the installer starts the app again, so there is nothing for the
// relaunch runner to do.
func installForRelaunch(cfg swapConfig, artifactPath, _ string, cleanup func()) (string, error) {
	if err := installWindows(artifactPath, UpdateInfo{}, cfg.windows, true, os.Args[1:], cleanup); err != nil {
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
// an .msi (optionally inside a .zip, as v1-compatible artifacts are) is launched with
// the install-mode switches, then the app exits.
//
// beforeExit runs once the installer has started, just before the app exits (the
// installer works from its own copy, so the artifact can go).
func installWindows(artifactPath string, info UpdateInfo, cfg WindowsConfig, restart bool, currentArgs []string, beforeExit ...func()) (err error) {
	if err := cfg.InstallMode.validate(); err != nil {
		return err
	}
	kind, err := sniffArtifact(artifactPath)
	if err != nil {
		return err
	}
	// The installer runs elevated after the UAC prompt, so it is prepared in a
	// directory only this user can access and locked read-only before launch: no
	// process of the user can swap the bytes UAC runs (%TEMP% would let it).
	dir, err := privateDir("gouri-" + sanitizeFileName(info.Version) + "-updater-")
	if err != nil {
		return err
	}
	// The installer keeps running after the app exits, so the directory stays on success.
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	var installer string
	switch kind {
	case artifactExe, artifactMSI:
		ext := ".exe"
		if kind == artifactMSI {
			ext = ".msi"
		}
		// ShellExecute picks the handler by extension, and the download has none.
		installer = filepath.Join(dir, "installer"+ext)
		if err := copyFile(artifactPath, installer); err != nil {
			return err
		}
	case artifactZip:
		if err := extractZip(artifactPath, dir); err != nil {
			return fmt.Errorf("extract update archive: %w", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !e.IsDir() && (ext == ".exe" || ext == ".msi") {
				installer = filepath.Join(dir, e.Name())
				break
			}
		}
		if installer == "" {
			return fmt.Errorf("update archive contains no .exe or .msi installer")
		}
	default:
		return fmt.Errorf("update artifact is %s, not an NSIS .exe, .msi or .zip", kind)
	}

	if err := lockDir(dir); err != nil {
		return err
	}
	// The user keeps delete rights so the directory can be removed if the launch
	// fails, and with them a file could be renamed (one extracted file over another).
	// Holding every file open without delete sharing closes that until this process
	// exits, after the installer has started.
	release, err := holdFiles(dir)
	if err != nil {
		return err
	}
	defer release()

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
	if err := shellExecute(file, params); err != nil {
		return err
	}
	for _, fn := range beforeExit {
		if fn != nil {
			fn()
		}
	}
	exitProcess(0)
	return nil
}

func sanitizeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, s)
}
