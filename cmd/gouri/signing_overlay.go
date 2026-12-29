package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// projectBuildOverlay prepares the build inputs without modifying source
// files. A config override alone is insufficient for signing inputs because
// go:embed also includes the original bytes from every platform file.
func projectBuildOverlay(dir string, cfg core.Config, snapshot string) (path string, clean func(), err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, err
	}
	var policy *ipc.IPCPolicy
	features, _ := cfg.Build.TauriForArch(resolveTargetArch())
	if snapshot != "" || cfg.Build.RemoveUnusedCommands || (cfg.App.TauriWindowDefaults && features != nil) {
		inputs := dir
		if snapshot != "" {
			inputs = snapshot
		}
		policy, err = buildCapabilities(inputs, cfg)
		if err != nil {
			return "", nil, fmt.Errorf("prepare capabilities for build: %w", err)
		}
	}
	replacements := map[string]string{}
	// Go looks up overlays by absolute filename. Its working directory can
	// be the logical PWD or the physical path, e.g. /var vs /private/var
	// on macOS. Both spellings must select the same build inputs.
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil, err
	}
	var work string
	defer func() {
		if err != nil && work != "" {
			os.RemoveAll(work)
		}
	}()
	replace := func(name, dst string) {
		replacements[filepath.Join(dir, name)] = dst
		replacements[filepath.Join(physical, name)] = dst
	}
	if snapshot != "" {
		if err := linkedReplacements(dir, snapshot, replace); err != nil {
			return "", nil, err
		}
		work, err = os.MkdirTemp("", "gouri-build-*")
		if err != nil {
			return "", nil, err
		}
	}
	for _, e := range entries {
		name := e.Name()
		if _, ok := replacements[filepath.Join(dir, name)]; ok {
			continue
		}
		commands := cfg.Build.RemoveUnusedCommands && name == "backend_migrated.go"
		config := strings.HasPrefix(name, "gouri") && strings.HasSuffix(name, ".conf.json")
		if !e.Type().IsRegular() || (!config && !commands) {
			continue
		}
		src := filepath.Join(dir, name)
		raw, err := os.ReadFile(src)
		if err != nil {
			return "", nil, err
		}
		var data []byte
		var changed bool
		if commands {
			data, changed, err = trimAppCommands(raw, policy)
		} else {
			data, changed, err = withoutWindowsSigning(raw)
		}
		if err != nil {
			return "", nil, fmt.Errorf("prepare %s for build: %w", name, err)
		}
		if !changed {
			continue
		}
		if work == "" {
			work, err = os.MkdirTemp("", "gouri-build-*")
			if err != nil {
				return "", nil, err
			}
		}
		dst := filepath.Join(work, name)
		if err := os.WriteFile(dst, data, 0600); err != nil {
			return "", nil, err
		}
		replace(name, dst)
	}
	if work == "" {
		return "", nil, nil
	}
	spec, err := json.Marshal(map[string]any{"Replace": replacements})
	if err != nil {
		return "", nil, err
	}
	path = filepath.Join(work, "overlay.json")
	if err := os.WriteFile(path, spec, 0600); err != nil {
		return "", nil, err
	}
	return path, func() { os.RemoveAll(work) }, nil
}

func withoutWindowsSigning(data []byte) ([]byte, bool, error) {
	// Decode only the path being edited. In particular, preserve null deletions
	// and high precision JSON numbers elsewhere in a CLI or platform patch.
	type object = map[string]json.RawMessage
	var root, bundle, win object
	if json.Unmarshal(data, &root) != nil || json.Unmarshal(root["bundle"], &bundle) != nil || json.Unmarshal(bundle["windows"], &win) != nil {
		return data, false, nil
	}
	before := len(win)
	for _, key := range []string{"certificateThumbprint", "digestAlgorithm", "timestampUrl", "tsp", "signCommand", "signCommandDir"} {
		delete(win, key)
	}
	if len(win) == before {
		return data, false, nil
	}
	var err error
	bundle["windows"], err = json.Marshal(win)
	if err != nil {
		return nil, false, err
	}
	root["bundle"], err = json.Marshal(bundle)
	if err != nil {
		return nil, false, err
	}
	out, err := json.Marshal(root)
	return out, true, err
}
