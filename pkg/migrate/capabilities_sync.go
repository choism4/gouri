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
// Capability files are the source of truth, so existing copies are
// overwritten. The copied set is validated with the same parser the runtime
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
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return written, []string{"no src-tauri/capabilities directory: Tauri denies every plugin command without capabilities; the migrated app only enforces the remote-origin gate until capabilities are added to capabilities/"}, nil
		}
		return nil, nil, fmt.Errorf("read capabilities dir: %w", err)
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
