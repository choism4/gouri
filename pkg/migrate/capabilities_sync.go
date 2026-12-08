package migrate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/choism4/gouri/pkg/ipc"
)

// capabilitiesKeepFile keeps <outDir>/capabilities embeddable (go:embed all:)
// even when the Tauri project defines no capability files.
const capabilitiesKeepFile = ".gitkeep"

// SyncCapabilities copies every Tauri capability file (*.json, *.toml) from
// <srcTauriDir>/capabilities into <outDir>/capabilities so the generated
// main.go can embed and enforce them with ipc.ParseTauriCapabilitiesFS.
// Capability files are the source of truth: <outDir>/capabilities is mirrored,
// so existing copies are overwritten and capability files that no longer exist
// in the source (revoked capabilities) are removed and reported as warnings.
// The copied set is validated with the same parser the runtime
// uses; validation problems are returned as warnings so the migration report
// shows them before the app refuses to start.
func SyncCapabilities(srcTauriDir, outDir string) (written []string, warnings []string, err error) {
	dstDir := filepath.Join(outDir, "capabilities")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("create %s: %w", dstDir, err)
	}
	keep := filepath.Join(dstDir, capabilitiesKeepFile)
	if _, statErr := os.Stat(keep); errors.Is(statErr, os.ErrNotExist) {
		if err := os.WriteFile(keep, nil, 0o644); err != nil {
			return nil, nil, fmt.Errorf("write %s: %w", keep, err)
		}
		written = append(written, keep)
	}

	srcDir := filepath.Join(srcTauriDir, "capabilities")
	names, err := capabilityFileNames(srcDir)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return nil, nil, fmt.Errorf("read capabilities dir: %w", err)
	}
	removed, err := removeStaleCapabilities(dstDir, names)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range removed {
		warnings = append(warnings, fmt.Sprintf("removed capabilities/%s: it no longer exists in src-tauri/capabilities", name))
	}
	if missing {
		return written, append(warnings, "no src-tauri/capabilities directory: Tauri denies every plugin command without capabilities; the migrated app only enforces the remote-origin gate until capabilities are added to capabilities/"), nil
	}
	for _, name := range names {
		data, rErr := os.ReadFile(filepath.Join(srcDir, name))
		if rErr != nil {
			return nil, nil, fmt.Errorf("read capability %s: %w", name, rErr)
		}
		dst := filepath.Join(dstDir, name)
		if wErr := os.WriteFile(dst, data, 0o644); wErr != nil {
			return nil, nil, fmt.Errorf("write %s: %w", dst, wErr)
		}
		written = append(written, dst)
	}
	if _, pErr := ipc.ParseTauriCapabilitiesDir(dstDir); pErr != nil {
		warnings = append(warnings, fmt.Sprintf("capabilities will be rejected at startup: %v", pErr))
	}
	return written, warnings, nil
}

// capabilityFileNames lists the capability files (*.json, *.toml, not hidden)
// directly inside dir, sorted.
func capabilityFileNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".json", ".toml":
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// removeStaleCapabilities deletes capability files in dstDir that are not in
// keep, so a capability revoked in the Tauri project is not still embedded.
func removeStaleCapabilities(dstDir string, keep []string) ([]string, error) {
	existing, err := capabilityFileNames(dstDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dstDir, err)
	}
	want := make(map[string]struct{}, len(keep))
	for _, n := range keep {
		want[n] = struct{}{}
	}
	var removed []string
	for _, n := range existing {
		if _, ok := want[n]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(dstDir, n)); err != nil {
			return nil, fmt.Errorf("remove stale capability %s: %w", n, err)
		}
		removed = append(removed, n)
	}
	return removed, nil
}
