package updater

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// shellSwapFailed stands in for the osascript swap in privileged commands run by
// tests: it prints "failed", so the command takes the move path, which plain sh runs.
const shellSwapFailed = `sh -c 'echo failed' sh`

func testSwapOptions(tempDir, home string, runner func(string) error) SwapOption {
	return func(c *swapConfig) {
		c.tempDirs = []string{tempDir}
		c.homeDir = home
		c.swapTool = shellSwapFailed
		c.privilegedRunner = runner
	}
}

// readOnlyParent makes dir unwritable for the rest of the test (restored on cleanup).
func readOnlyParent(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions do not block renames on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func readPlist(t *testing.T, app string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

// The Tauri updater installs into a folder the user cannot write (an app in a
// root-owned /Applications) by repeating the swap with administrator privileges.
// Before the fix InstallBundle staged the update inside that folder and failed with
// "permission denied".
func TestInstallBundleFallsBackToAdministratorPrivileges(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	targetApp := filepath.Join(apps, "DemoApp.app")
	writeExistingAppBundle(t, targetApp, "v1.0.0")
	archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.0.0")
	readOnlyParent(t, apps)

	var commands []string
	runAsAdmin := func(cmd string) error {
		commands = append(commands, cmd)
		// Stand in for root: allow writes while the command runs.
		if err := os.Chmod(apps, 0o755); err != nil {
			return err
		}
		defer func() { _ = os.Chmod(apps, 0o555) }()
		if out, err := exec.Command("/bin/sh", "-c", cmd).CombinedOutput(); err != nil {
			return errors.New(string(out))
		}
		return nil
	}
	stageRoot := t.TempDir()
	if err := InstallBundle(archivePath, targetApp, testSwapOptions(stageRoot, t.TempDir(), runAsAdmin)); err != nil {
		t.Fatalf("InstallBundle into a read-only folder: %v", err)
	}
	if got := readPlist(t, targetApp); got != "v2.0.0" {
		t.Fatalf("installed Info.plist = %q, want v2.0.0", got)
	}
	if len(commands) != 1 {
		t.Fatalf("privileged runner called %d times, want 1", len(commands))
	}
	if left, _ := filepath.Glob(filepath.Join(stageRoot, ".gouri-update-stage-*")); len(left) != 0 {
		t.Errorf("staging dir left behind: %v", left)
	}
	if left, _ := filepath.Glob(filepath.Join(apps, "*")); len(left) != 1 {
		t.Errorf("Applications holds %v, want only the new app", left)
	}
}

// A first install into a folder the user cannot write (no app there yet) must take
// the same administrator path. Before the fix InstallBundle returned the rename's
// "permission denied" without trying it.
func TestInstallBundleNewAppFallsBackToAdministratorPrivileges(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	targetApp := filepath.Join(apps, "DemoApp.app")
	archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.0.0")
	readOnlyParent(t, apps)

	var commands []string
	runAsAdmin := func(cmd string) error {
		commands = append(commands, cmd)
		if err := os.Chmod(apps, 0o755); err != nil {
			return err
		}
		defer func() { _ = os.Chmod(apps, 0o555) }()
		if out, err := exec.Command("/bin/sh", "-c", cmd).CombinedOutput(); err != nil {
			return errors.New(string(out))
		}
		return nil
	}
	stageRoot := t.TempDir()
	if err := InstallBundle(archivePath, targetApp, testSwapOptions(stageRoot, t.TempDir(), runAsAdmin)); err != nil {
		t.Fatalf("InstallBundle of a new app into a read-only folder: %v", err)
	}
	if got := readPlist(t, targetApp); got != "v2.0.0" {
		t.Fatalf("installed Info.plist = %q, want v2.0.0", got)
	}
	if len(commands) != 1 {
		t.Fatalf("privileged runner called %d times, want 1", len(commands))
	}
	if left, _ := filepath.Glob(filepath.Join(stageRoot, ".gouri-update-stage-*")); len(left) != 0 {
		t.Errorf("staging dir left behind: %v", left)
	}

	// A cancelled prompt reports the failure and leaves nothing behind.
	other := filepath.Join(apps, "Other.app")
	cancelled := errors.New("User canceled. (-128)")
	err := InstallBundle(archivePath, other, testSwapOptions(stageRoot, t.TempDir(), func(string) error { return cancelled }))
	if !errors.Is(err, cancelled) || !strings.Contains(err.Error(), "administrator privileges") {
		t.Fatalf("InstallBundle error = %v, want the cancelled privileged install", err)
	}
	if _, err := os.Lstat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled install left %q behind (%v)", other, err)
	}
}

// The command for a new app must not move the bundle into something that appeared
// at the target in the meantime (mv would put it inside a directory).
func TestPrivilegedNewInstallCommandRefusesExistingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the privileged install is a macOS shell command")
	}
	dir := t.TempDir()
	staged := filepath.Join(dir, "stage", "App's.app")
	target := filepath.Join(dir, "App's.app")
	if err := os.MkdirAll(staged, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("/bin/sh", "-c", privilegedNewInstallCommand(target, staged)).Run(); err == nil {
		t.Fatal("command succeeded with the target already present")
	}
	if _, err := os.Stat(filepath.Join(target, "App's.app")); err == nil {
		t.Fatal("bundle was moved inside the existing target")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/sh", "-c", privilegedNewInstallCommand(target, staged)).CombinedOutput(); err != nil {
		t.Fatalf("command failed: %v: %s", err, out)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("target not installed: %v", err)
	}
}

// A cancelled authentication prompt must leave the installed app untouched and report
// the failure instead of claiming success.
func TestInstallBundleAdministratorCancelKeepsCurrentApp(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	targetApp := filepath.Join(apps, "DemoApp.app")
	writeExistingAppBundle(t, targetApp, "v1.0.0")
	archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.0.0")
	readOnlyParent(t, apps)

	cancelled := errors.New("User canceled. (-128)")
	err := InstallBundle(archivePath, targetApp, testSwapOptions(t.TempDir(), t.TempDir(), func(string) error { return cancelled }))
	if !errors.Is(err, cancelled) || !strings.Contains(err.Error(), "administrator privileges") {
		t.Fatalf("InstallBundle error = %v, want the cancelled privileged install", err)
	}
	if got := readPlist(t, targetApp); got != "v1.0.0" {
		t.Fatalf("Info.plist after cancel = %q, want the current v1.0.0", got)
	}
}

// If the privileged command moved the current app away and then failed, the only copy
// of it sits in the staging dir in the system temp folder. It must be kept as
// "<name> (previous version).app" (in the home folder when the app's folder is not
// writable), and the error must say where.
func TestInstallBundleKeepsPreviousAppWhenNotRestored(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "Applications")
	targetApp := filepath.Join(apps, "DemoApp.app")
	writeExistingAppBundle(t, targetApp, "v1.0.0")
	archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
	createTestAppTarGz(t, archivePath, "DemoApp.app", "v2.0.0")
	readOnlyParent(t, apps)

	home := t.TempDir()
	halfDone := func(cmd string) error {
		// Simulate a privileged command that moved the current app to the backup
		// path and was then interrupted.
		backup := cmd[strings.Index(cmd, "failed) mv -f "):]
		backup = strings.Fields(backup)[4]
		backup = strings.Trim(backup, "'")
		if err := os.Chmod(apps, 0o755); err != nil {
			return err
		}
		defer func() { _ = os.Chmod(apps, 0o555) }()
		if err := os.Rename(targetApp, backup); err != nil {
			return err
		}
		return errors.New("interrupted")
	}
	err := InstallBundle(archivePath, targetApp, testSwapOptions(t.TempDir(), home, halfDone))
	kept := filepath.Join(home, "DemoApp (previous version).app")
	if err == nil || !strings.Contains(err.Error(), kept) {
		t.Fatalf("InstallBundle error = %v, want it to name %q", err, kept)
	}
	if got := readPlist(t, kept); got != "v1.0.0" {
		t.Fatalf("kept previous app Info.plist = %q, want v1.0.0", got)
	}
}

// Paths with quotes, spaces, backslashes and $ must reach sh as single words.
func TestPrivilegedInstallCommandQuotesEveryPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /bin/sh")
	}
	dir := filepath.Join(t.TempDir(), `it's "a" $HOME \dir`)
	target := filepath.Join(dir, `My "App".app`)
	staged := filepath.Join(dir, "stage $(x)", `New'App.app`)
	backup := filepath.Join(dir, "backup`b`")
	writeExistingAppBundle(t, target, "old")
	writeExistingAppBundle(t, staged, "new")

	cmd := privilegedInstallCommand(shellSwapFailed, target, staged, backup)
	if out, err := exec.Command("/bin/sh", "-c", cmd).CombinedOutput(); err != nil {
		t.Fatalf("command failed: %v\n%s\n%s", err, cmd, out)
	}
	if got := readPlist(t, target); got != "new" {
		t.Fatalf("target Info.plist = %q, want new", got)
	}
	for _, gone := range []string{staged, backup} {
		if _, err := os.Lstat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q still exists after the move", gone)
		}
	}
}

func TestAppleScriptStringEscapes(t *testing.T) {
	got := appleScriptString(`a "b" \c`)
	if want := `"a \"b\" \\c"`; got != want {
		t.Fatalf("appleScriptString = %s, want %s", got, want)
	}
}

// The update is staged on the target's volume, preferring the temp dir, so the bundle
// can be renamed into place.
func TestChooseStagingRootPrefersTempDirOnTheSameVolume(t *testing.T) {
	root := t.TempDir()
	targetApp := filepath.Join(root, "Apps", "DemoApp.app")
	writeExistingAppBundle(t, targetApp, "v1")
	tmp := t.TempDir()
	if got, err := chooseStagingRoot(targetApp, true, []string{tmp}); err != nil || got != tmp {
		t.Fatalf("chooseStagingRoot = (%q, %v), want the temp dir %q", got, err, tmp)
	}
	if got, err := chooseStagingRoot(targetApp, true, []string{filepath.Join(root, "missing")}); err != nil || got != filepath.Dir(targetApp) {
		t.Fatalf("chooseStagingRoot without a usable temp dir = (%q, %v), want the parent", got, err)
	}
	if got, err := chooseStagingRoot(filepath.Join(root, "Apps", "New.app"), false, nil); err != nil || got != filepath.Dir(targetApp) {
		t.Fatalf("chooseStagingRoot for a new install = (%q, %v), want the parent", got, err)
	}
}
