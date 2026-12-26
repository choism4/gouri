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
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/executable"
)

// SwapOption configures atomic .app bundle installation and relaunch behavior.
type SwapOption func(*swapConfig)

type swapConfig struct {
	backupSuffix   string
	renameFunc     func(oldpath, newpath string) error
	customRename   bool
	relaunchRunner func(targetApp string, currentPID int) error
	windows        WindowsConfig // installer mode and arguments for InstallAndRelaunch on Windows
	// minisign public key and signature InstallAndRelaunch verifies a Windows or
	// Linux installer artifact against before running it.
	minisignPublicKey string
	minisignSignature string
	versionCheck      *InstallVersionCheck

	// The fields below are fixed in production and replaced by tests.
	swapFunc         func(staged, target string) error
	privilegedRunner func(shellCommand string) error
	swapTool         string   // shell words that swap argv[1] and argv[2], printing swapped/failed
	tempDirs         []string // preferred staging roots, before the target's parent
	homeDir          string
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

// WithRenameFunc injects a custom rename function (defaults to os.Rename). It replaces
// the whole move strategy: the atomic swap is skipped and the bundle is moved with two
// renames. Primarily useful for testing rollback paths cleanly.
func WithRenameFunc(fn func(oldpath, newpath string) error) SwapOption {
	return func(c *swapConfig) {
		if fn != nil {
			c.renameFunc = fn
			c.customRename = true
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

// WithInstallerWindowsConfig sets the Windows install mode and extra installer
// arguments InstallAndRelaunch uses on Windows (see WithWindowsConfig).
func WithInstallerWindowsConfig(cfg WindowsConfig) SwapOption {
	return func(c *swapConfig) {
		c.windows = cfg
	}
}

// WithMinisignPublicKey sets the minisign public key (the updater "pubkey", in any
// form ParseMinisignPublicKey accepts) InstallAndRelaunch verifies Windows and Linux
// installer artifacts with.
func WithMinisignPublicKey(publicKey string) SwapOption {
	return func(c *swapConfig) {
		c.minisignPublicKey = publicKey
	}
}

// WithMinisignSignature sets the artifact's minisign signature (the "signature" of
// the update manifest) for InstallAndRelaunch on Windows and Linux.
// NewBundleInstaller sets it from the update it installs.
func WithMinisignSignature(signature string) SwapOption {
	return func(c *swapConfig) {
		c.minisignSignature = signature
	}
}

// InstallVersionCheck applies Plugin.Download's version rules (#52) to a direct
// install, checked against the version in the verified signature's trusted comment.
// It needs WithMinisignPublicKey and WithMinisignSignature.
type InstallVersionCheck struct {
	// Current is the running app's version. When set, the update's version (the signed
	// one, else Announced) must be accepted over it: newer by default, any other
	// version with AllowDowngrades, or as Comparator decides.
	Current string
	// Announced is the version the update manifest claims. When set, a version recorded
	// in the signature must match it.
	Announced string
	// RequireSignedVersion refuses signatures that record no version
	// (tauri-plugin-updater's requireSignedVersion).
	RequireSignedVersion bool
	// AllowDowngrades accepts older versions (never the running one), like
	// check({ allowDowngrades: true }).
	AllowDowngrades bool
	// Comparator, when set, replaces the newer-only or AllowDowngrades rule.
	Comparator VersionComparator
	// Info is the update as checked (manifest fields for Comparator). The comparator
	// gets it with Version set to the version being installed.
	Info UpdateInfo
}

// WithVersionCheck checks the signed version before installing; see
// InstallVersionCheck. NewBundleInstaller sets it from the plugin.
func WithVersionCheck(check InstallVersionCheck) SwapOption {
	return func(c *swapConfig) {
		c.versionCheck = &check
	}
}

// checkInstallVersion applies check to a signature that has already verified.
func checkInstallVersion(signature string, check InstallVersionCheck) error {
	if check.Announced != "" {
		if err := verifySignedVersion(signature, check.Announced, check.RequireSignedVersion); err != nil {
			return err
		}
	}
	sig, err := ParseMinisignSignature(signature)
	if err != nil {
		return err
	}
	version, signed := SignedVersion(sig.TrustedComment)
	if !signed {
		if check.RequireSignedVersion {
			return fmt.Errorf("%s: signature records no version (re-sign the release with its version)", ErrCodeSignatureInvalid)
		}
		version = check.Announced
	}
	if check.Current == "" {
		return nil
	}
	if version == "" {
		return fmt.Errorf("%s: cannot tell whether the update is newer than %q: its signature records no version and none was announced", ErrCodeVersionRejected, check.Current)
	}
	if err := ValidateVersion(check.Current); err != nil {
		return fmt.Errorf("%s: running version is not valid SemVer: %v", ErrCodeVersionRejected, err)
	}
	if err := ValidateVersion(version); err != nil {
		return fmt.Errorf("%s: update version is not valid SemVer: %v", ErrCodeVersionRejected, err)
	}
	cmp := check.Comparator
	if cmp == nil && check.AllowDowngrades {
		cmp = differentVersion
	}
	if cmp == nil {
		cmp = newerOnly
	}
	update := check.Info
	update.Version = version
	if update.Signature == "" {
		update.Signature = signature
	}
	if !cmp(check.Current, update) {
		return fmt.Errorf("%s: update version %q is not accepted over running version %q (older or equal versions are refused)", ErrCodeVersionRejected, version, check.Current)
	}
	return nil
}

func buildSwapConfig(opts []SwapOption) swapConfig {
	home, _ := os.UserHomeDir()
	cfg := swapConfig{
		backupSuffix:     fmt.Sprintf(".bak.%d", os.Getpid()),
		renameFunc:       os.Rename,
		relaunchRunner:   defaultRelaunchRunner,
		swapFunc:         swapPaths,
		privilegedRunner: runPrivilegedShell,
		swapTool:         "/usr/bin/osascript -l JavaScript -e " + shQuote(swapBundleJXA),
		tempDirs:         []string{os.TempDir()},
		homeDir:          home,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// InstallBundle extracts an update archive (.tar.gz or .zip) containing a macOS .app
// bundle and puts it in place of targetApp the way the Tauri updater does:
//
//  1. The archive is staged on the same volume as targetApp (the system temp dir when it
//     is there, otherwise next to targetApp), so the bundle can be moved with renames.
//  2. The bundles are exchanged atomically (renamex_np RENAME_SWAP) where the file
//     system supports it, else moved with two renames and rolled back on failure.
//  3. If that is not permitted (e.g. /Applications owned by root), the same swap or
//     moves (or, for a first install, the move into place) run with administrator
//     privileges after the system authentication prompt.
//
// If a failed install leaves the previous app away from targetApp, it is kept as
// "<name> (previous version).app" (next to targetApp, or in the home folder) and the
// error says where.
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
	// With a key, a signature or a version check, install only the verified bytes, as
	// the Windows and Linux installers do. Without any, the caller is responsible for
	// the archive's authenticity (Plugin.Install verifies before calling).
	if cfg.minisignPublicKey != "" || cfg.minisignSignature != "" || cfg.versionCheck != nil {
		verified, cleanup, err := verifiedPrivateCopy(cfg, archivePath)
		if err != nil {
			return err
		}
		defer cleanup()
		archivePath = verified
	}
	parentDir := filepath.Dir(targetApp)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return fmt.Errorf("updater: ensure target parent dir %q: %w", parentDir, err)
	}

	hadTarget := false
	if _, err := os.Lstat(targetApp); err == nil {
		hadTarget = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("updater: stat target bundle %q: %w", targetApp, err)
	}

	stagingRoot, err := chooseStagingRoot(targetApp, hadTarget, cfg.tempDirs)
	if err != nil {
		return err
	}
	stagingDir, err := os.MkdirTemp(stagingRoot, ".gouri-update-stage-*")
	if err != nil {
		return fmt.Errorf("updater: create staging dir on the target's volume: %w", err)
	}
	keepStaging := false
	defer func() {
		if !keepStaging {
			_ = os.RemoveAll(stagingDir)
		}
	}()

	if err := extractUpdateArchive(archivePath, stagingDir); err != nil {
		return fmt.Errorf("updater: extract update archive %q: %w", archivePath, err)
	}
	stagedApp, err := findExtractedAppBundle(stagingDir)
	if err != nil {
		return fmt.Errorf("updater: locate .app bundle in archive: %w", err)
	}

	if !hadTarget {
		moveErr := cfg.renameFunc(stagedApp, targetApp)
		if moveErr == nil {
			touchBundle(targetApp)
			return nil
		}
		if !errors.Is(moveErr, fs.ErrPermission) {
			return fmt.Errorf("updater: move staged bundle into %q: %w", targetApp, moveErr)
		}
		// A first install into a folder the user cannot write: move the bundle in
		// with administrator privileges, as an update of an existing app does.
		if err := cfg.privilegedRunner(privilegedNewInstallCommand(targetApp, stagedApp)); err != nil {
			return fmt.Errorf("updater: %q is not writable (%v) and installing with administrator privileges failed: %w", targetApp, moveErr, err)
		}
		touchBundle(targetApp)
		return nil
	}

	var moveErr error
	if !cfg.customRename {
		moveErr = cfg.swapFunc(stagedApp, targetApp)
		if moveErr == nil {
			// stagedApp now holds the previous app; the deferred cleanup removes it.
			touchBundle(targetApp)
			return nil
		}
	}
	if cfg.customRename || !errors.Is(moveErr, fs.ErrPermission) {
		moveErr = replaceBundle(cfg, targetApp, stagedApp, targetApp+cfg.backupSuffix)
		if moveErr == nil {
			touchBundle(targetApp)
			return nil
		}
		if !errors.Is(moveErr, fs.ErrPermission) {
			return moveErr
		}
	}

	// Not permitted: repeat the swap (or the moves) with administrator privileges. The
	// previous app is only deleted once the new one is in place.
	backup := filepath.Join(stagingDir, "previous-"+filepath.Base(targetApp))
	cmd := privilegedInstallCommand(cfg.swapTool, targetApp, stagedApp, backup)
	if err := cfg.privilegedRunner(cmd); err != nil {
		if kept := keepBackupIfNotRestored(targetApp, backup, cfg.homeDir); kept != "" {
			keepStaging = kept == backup
			return fmt.Errorf("updater: installing %q with administrator privileges failed (%v); the previous app was not restored and is kept at %q", targetApp, err, kept)
		}
		return fmt.Errorf("updater: %q is not writable (%v) and installing with administrator privileges failed: %w", targetApp, moveErr, err)
	}
	touchBundle(targetApp)
	return nil
}

// replaceBundle moves staged into target with two renames, keeping target at backup
// until the second rename has succeeded and restoring it if it fails.
func replaceBundle(cfg swapConfig, target, staged, backup string) error {
	if _, err := os.Lstat(backup); err == nil {
		if rmErr := os.RemoveAll(backup); rmErr != nil {
			return fmt.Errorf("updater: clean stale backup %q: %w", backup, rmErr)
		}
	}
	if err := cfg.renameFunc(target, backup); err != nil {
		return fmt.Errorf("updater: move existing bundle to backup %q: %w", backup, err)
	}
	if err := cfg.renameFunc(staged, target); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("updater: swap staged bundle into %q failed (%w); rollback from %q also failed: %v", target, err, backup, restoreErr)
		}
		return fmt.Errorf("updater: swap staged bundle into %q failed (rolled back): %w", target, err)
	}
	_ = os.RemoveAll(backup)
	return nil
}

// chooseStagingRoot picks where to extract the update: the first of tempDirs on the
// same volume as targetApp, else targetApp's parent. Renames only work within one
// volume, so it refuses rather than fail after the current app has been moved away.
func chooseStagingRoot(targetApp string, hadTarget bool, tempDirs []string) (string, error) {
	parent := filepath.Dir(targetApp)
	ref := parent
	if hadTarget {
		ref = targetApp
	}
	dev, ok := deviceOf(ref, !hadTarget)
	if !ok {
		return "", fmt.Errorf("updater: cannot read the volume of %q", ref)
	}
	for _, dir := range append(append([]string(nil), tempDirs...), parent) {
		if dir == "" {
			continue
		}
		if d, ok := deviceOf(dir, true); ok && d == dev {
			return dir, nil
		}
	}
	return "", fmt.Errorf("updater: no staging directory on the same volume as %q", targetApp)
}

// touchBundle updates the bundle's modification time so Launch Services and Finder
// pick up the new version, as the Tauri updater does with touch(1).
func touchBundle(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// keepBackupIfNotRestored returns where the previous app is when a failed install left
// it away from target ("" when target exists or there is no backup). backup usually sits
// in the system temp dir, which macOS empties on its own, so it is moved next to target,
// or into fallbackDir, as "<name> (previous version).app". If neither works, backup is
// returned and must be kept.
func keepBackupIfNotRestored(target, backup, fallbackDir string) string {
	if _, err := os.Lstat(target); err == nil {
		return ""
	}
	if _, err := os.Lstat(backup); err != nil {
		return ""
	}
	ext := filepath.Ext(target)
	name := strings.TrimSuffix(filepath.Base(target), ext) + " (previous version)" + ext
	for _, dir := range []string{filepath.Dir(target), fallbackDir} {
		if dir == "" {
			continue
		}
		kept := filepath.Join(dir, name)
		// rename replaces an empty directory, so never move onto anything already there.
		if _, err := os.Lstat(kept); err == nil {
			continue
		}
		if os.Rename(backup, kept) == nil {
			return kept
		}
	}
	return backup
}

// swapBundleJXA exchanges argv[0] and argv[1] like swapPaths, for the privileged
// install: the shell has no command for the swap, but osascript running JavaScript for
// Automation can call renamex_np (2 is RENAME_SWAP). It prints "swapped" or "failed",
// so a swap that did not happen can be told from an osascript failure.
const swapBundleJXA = `function run(argv) {
  ObjC.import("stdio");
  return $.renamex_np(argv[0], argv[1], 2) === 0 ? "swapped" : "failed";
}`

// privilegedInstallCommand is the shell command run with administrator privileges: the
// swap where the file system supports it, else the moves of replaceBundle, deleting the
// previous app only once the new one is in place. The moves only run once the swap is
// known not to have happened, since after a swap they would put the previous app back.
func privilegedInstallCommand(swapTool, target, staged, backup string) string {
	t, st, b := shQuote(target), shQuote(staged), shQuote(backup)
	return fmt.Sprintf(`case "$(%s %s %s 2>/dev/null)" in swapped) rm -rf %s;; failed) mv -f %s %s && { mv -f %s %s || { mv -f %s %s; exit 1; }; } && rm -rf %s;; *) exit 1;; esac`,
		swapTool, st, t, st, t, b, st, t, b, t, b)
}

// privilegedNewInstallCommand is the shell command run with administrator privileges
// to move a first install into place. It refuses when anything already exists at
// target, since mv would then put the bundle inside it.
func privilegedNewInstallCommand(target, staged string) string {
	t := shQuote(target)
	return fmt.Sprintf(`if [ -e %s ] || [ -L %s ]; then exit 1; fi; mv %s %s`, t, t, shQuote(staged), t)
}

// shQuote quotes s as a single sh word, whatever characters it holds.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// appleScriptString quotes s as an AppleScript string literal.
func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// InstallAndRelaunch installs the update and makes the app start again once the
// current process has exited.
//
// For a ".app" targetApp (and always on macOS) it performs InstallBundle and then
// schedules a detached relaunch of targetApp. Otherwise it installs the way
// tauri-plugin-updater does on the current system, and like Tauri (and Plugin.Install)
// only an artifact whose minisign signature verifies: pass WithMinisignPublicKey and
// WithMinisignSignature. The archive is read once, verified, and the verified bytes
// are what gets installed. Then:
//
//   - Windows: the NSIS or MSI installer (optionally inside a .zip) runs with the
//     restart switches (NSIS /R, MSI AUTOLAUNCHAPP), so the installer starts the app
//     again with the current arguments, and the process exits. targetApp is unused.
//   - Linux: the AppImage at targetApp ($APPIMAGE when empty) is replaced, or a .deb
//     or .rpm is installed; then targetApp (the running executable when empty) is
//     scheduled to start with the current arguments and the process exits.
func InstallAndRelaunch(archivePath, targetApp string, opts ...SwapOption) error {
	cfg := buildSwapConfig(opts)
	relaunchTarget := filepath.Clean(strings.TrimSpace(targetApp))
	if relaunchInstallerAvailable && !strings.HasSuffix(strings.ToLower(relaunchTarget), ".app") {
		verified, err := verifiedBytes(cfg, archivePath)
		if err != nil {
			return err
		}
		target, err := installForRelaunch(cfg, verified, strings.TrimSpace(targetApp))
		if err != nil {
			return err
		}
		if err := scheduleRelaunch(cfg, target); err != nil {
			return err
		}
		exitForRelaunch()
		return nil
	}
	if err := InstallBundle(archivePath, targetApp, opts...); err != nil {
		return err
	}
	return scheduleRelaunch(cfg, relaunchTarget)
}

// verifiedPrivateCopy reads archivePath once, verifies those bytes (verifiedBytes)
// and writes them to a new private temp dir, so the file installed is the one
// verified even if archivePath changes afterwards. cleanup removes the copy.
func verifiedPrivateCopy(cfg swapConfig, archivePath string) (path string, cleanup func(), err error) {
	data, err := verifiedBytes(cfg, archivePath)
	if err != nil {
		return "", nil, err
	}
	return writePrivateCopy(data)
}

// verifiedBytes reads archivePath once and verifies those bytes against the
// configured minisign key and signature (and version check), returning them.
func verifiedBytes(cfg swapConfig, archivePath string) ([]byte, error) {
	name := filepath.Base(archivePath)
	if strings.TrimSpace(cfg.minisignPublicKey) == "" || strings.TrimSpace(cfg.minisignSignature) == "" {
		return nil, fmt.Errorf("%s: updater: refusing to install %q without verifying it: pass WithMinisignPublicKey and WithMinisignSignature (the installer runs with elevated privileges)", ErrCodeSignatureInvalid, name)
	}
	data, err := os.ReadFile(archivePath)
	if err != nil {
		return nil, fmt.Errorf("updater: read update %q: %w", archivePath, err)
	}
	if err := VerifyMinisign(cfg.minisignPublicKey, data, cfg.minisignSignature); err != nil {
		if !strings.Contains(err.Error(), ErrCodeSignatureInvalid) {
			err = fmt.Errorf("%s: %w", ErrCodeSignatureInvalid, err)
		}
		return nil, fmt.Errorf("updater: refusing to install %q: %w", name, err)
	}
	if cfg.versionCheck != nil {
		if err := checkInstallVersion(cfg.minisignSignature, *cfg.versionCheck); err != nil {
			return nil, fmt.Errorf("updater: refusing to install %q: %w", name, err)
		}
	}
	return data, nil
}

// scheduleRelaunch runs the relaunch runner for target; "" means the installer
// relaunches the app itself.
func scheduleRelaunch(cfg swapConfig, target string) error {
	if cfg.relaunchRunner == nil || target == "" {
		return nil
	}
	if err := cfg.relaunchRunner(target, os.Getpid()); err != nil {
		return fmt.Errorf("updater: schedule relaunch for %q: %w", target, err)
	}
	return nil
}

// NewBundleInstaller returns an InstallerFunc that installs the update archive into
// targetApp (InstallBundle) and optionally schedules a relaunch (InstallAndRelaunch).
// Run by Plugin.Install, it also verifies the artifact again with the plugin's public
// key, the update's signature and the plugin's version rules, so the bytes installed
// are the bytes verified; opts given here override them.
func NewBundleInstaller(targetApp string, relaunch bool, opts ...SwapOption) InstallerFunc {
	return func(ctx context.Context, artifactPath string, info UpdateInfo) error {
		var base []SwapOption
		if ic, ok := ctx.Value(installContextKey{}).(installContext); ok && ic.publicKey != "" {
			base = append(base,
				WithMinisignPublicKey(ic.publicKey),
				WithMinisignSignature(info.Signature),
				WithVersionCheck(ic.versionCheck(info)),
			)
		} else if relaunch && info.Signature != "" && !strings.HasSuffix(strings.ToLower(strings.TrimSpace(targetApp)), ".app") {
			// Windows/Linux relaunch always verifies; an embedder that gives the key in
			// opts (downloading without the plugin's verification) needs the signature.
			base = append(base, WithMinisignSignature(info.Signature))
		}
		all := append(base, opts...)
		if relaunch {
			return InstallAndRelaunch(artifactPath, targetApp, all...)
		}
		return InstallBundle(artifactPath, targetApp, all...)
	}
}

// installContext is what Plugin.Install passes its installer through the context:
// the verification key, the version rules and the Windows restart choice.
type installContext struct {
	publicKey            string
	currentVersion       string
	requireSignedVersion bool
	restartAfterInstall  bool
	comparator           VersionComparator
}

type installContextKey struct{}

// versionCheck is the version rule for installing info under ic.
func (ic installContext) versionCheck(info UpdateInfo) InstallVersionCheck {
	return InstallVersionCheck{
		Current:              ic.currentVersion,
		Announced:            info.Version,
		RequireSignedVersion: ic.requireSignedVersion,
		Comparator:           ic.comparator,
		Info:                 info,
	}
}

// verifiedFromInstallContext verifies artifactPath for the built-in installers with the
// key and version rules Plugin.Install passed in ctx, and returns a private copy of the
// verified bytes to install. Without them it refuses.
func verifiedFromInstallContext(ctx context.Context, artifactPath string, info UpdateInfo) (string, func(), error) {
	return verifiedPrivateCopy(installContextConfig(ctx, info), artifactPath)
}

// verifiedBytesFromInstallContext is verifiedFromInstallContext returning the
// verified bytes themselves.
func verifiedBytesFromInstallContext(ctx context.Context, artifactPath string, info UpdateInfo) ([]byte, error) {
	return verifiedBytes(installContextConfig(ctx, info), artifactPath)
}

func installContextConfig(ctx context.Context, info UpdateInfo) swapConfig {
	ic, _ := ctx.Value(installContextKey{}).(installContext)
	check := ic.versionCheck(info)
	return swapConfig{minisignPublicKey: ic.publicKey, minisignSignature: info.Signature, versionCheck: &check}
}

// CurrentAppBundlePath returns the enclosing macOS .app bundle path for the running
// executable (e.g. "/Applications/MyApp.app"), or "" when not running inside a .app bundle.
func CurrentAppBundlePath() string {
	exe, err := executable.Path()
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
