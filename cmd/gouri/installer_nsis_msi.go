package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// windowsPayload returns every file the Windows build wrote (executable, DLLs, resources,
// sidecars) with its path relative to the install directory.
func windowsPayload(app builtApp) ([]installEntry, error) {
	var out []installEntry
	for _, kind := range []string{claimKindBinary, claimKindLibrary, claimKindResource, claimKindSidecar} {
		files, err := app.filesOfKind(kind)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, nil
}

// stagePayload copies the payload into dir under neutral names (0001.bin, ...), so source
// paths reach makensis and candle verbatim: NSIS does not unescape "$$" in File sources and
// WiX would expand "$(...)" in Source attributes. The installed names come from rel.
func stagePayload(payload []installEntry, dir string) ([]installEntry, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	out := make([]installEntry, len(payload))
	for i, f := range payload {
		dst := filepath.Join(dir, fmt.Sprintf("%04d.bin", i+1))
		if err := os.Link(f.src, dst); err != nil {
			if err := copyRegularFile(f.src, dst); err != nil {
				return nil, fmt.Errorf("stage %s: %w", f.rel, err)
			}
		}
		out[i] = installEntry{src: dst, rel: f.rel, exec: f.exec}
	}
	return out, nil
}

func winPath(rel string) string { return strings.ReplaceAll(rel, "/", `\`) }

// findWindowsTool looks for an installer toolchain executable on PATH and then in dirs.
func findWindowsTool(name string, dirs ...string) (string, error) {
	for _, n := range []string{name, name + ".exe"} {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		p := filepath.Join(d, name+".exe")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}
