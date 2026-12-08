//go:build darwin

package updater

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
)

// swapPaths exchanges two bundles in one step with renamex_np(RENAME_SWAP), like
// the Tauri updater's swap_bundle, so the install path never stops existing.
func TestSwapPathsExchangesBundlesInPlace(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "App.app")
	staged := filepath.Join(dir, "stage", "App.app")
	writeExistingAppBundle(t, target, "old")
	writeExistingAppBundle(t, staged, "new")
	if err := swapPaths(staged, target); err != nil {
		t.Fatalf("swapPaths: %v", err)
	}
	if got := readPlist(t, target); got != "new" {
		t.Fatalf("target after swap = %q, want new", got)
	}
	if got := readPlist(t, staged); got != "old" {
		t.Fatalf("staged path after swap = %q, want old (the previous app)", got)
	}
}

// The privileged command's swap is the osascript JavaScript-for-Automation call to
// renamex_np. Running the command as the current user (no privileges needed in a temp
// dir) checks it swaps and then removes the previous app. It runs osascript, so it is
// CI-only.
func TestPrivilegedInstallCommandSwapsWithOsascript(t *testing.T) {
	guitest.Require(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "App.app")
	staged := filepath.Join(dir, "stage", "App.app")
	backup := filepath.Join(dir, "backup")
	writeExistingAppBundle(t, target, "old")
	writeExistingAppBundle(t, staged, "new")
	cmd := privilegedInstallCommand(buildSwapConfig(nil).swapTool, target, staged, backup)
	if out, err := exec.Command("/bin/sh", "-c", cmd).CombinedOutput(); err != nil {
		t.Fatalf("command failed: %v\n%s", err, out)
	}
	if got := readPlist(t, target); got != "new" {
		t.Fatalf("target = %q, want new", got)
	}
	if got := readPlist(t, staged); got != "<open "+filepath.Join(staged, "Contents", "Info.plist")+": no such file or directory>" {
		t.Fatalf("staged path still holds %q, want it removed after the swap", got)
	}
}
