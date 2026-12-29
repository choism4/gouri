package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/migrate"
)

// A build reads the Tauri files once. Keep that translation alive through
// hooks, command filtering, go:embed and packaging, even if the editor saves
// again while the compiler is running.
type buildProject struct {
	cfg   core.Config
	patch []byte
	buildInputs
}

// Keep the original patch in the environment of the processes tauri-cli
// starts. Do not put it in the executable or change the parent environment.
type buildInputs struct {
	snapshot    string
	tauriConfig string
}

func (in buildInputs) childEnv(env []string) []string {
	if in.tauriConfig != "" {
		return upsertEnv(env, "TAURI_CONFIG", in.tauriConfig)
	}
	return env
}

func (p *buildProject) close() {
	if p.snapshot != "" {
		os.RemoveAll(p.snapshot)
		p.snapshot = ""
	}
}

func loadBuildProject(dir, goos string, overrides [][]byte) (*buildProject, error) {
	linked, err := migrate.LoadLinkedProject(dir, goos, overrides)
	if err != nil {
		// A missing linked input must not trigger dev's plain-Go fallback.
		return nil, fmt.Errorf("load linked Tauri configuration: %v", err)
	}
	p := &buildProject{}
	inputs := dir
	if linked != nil {
		p.snapshot, err = os.MkdirTemp("", "gouri-inputs-*")
		if err != nil {
			return nil, err
		}
		inputs = p.snapshot
		p.tauriConfig = string(linked.TauriConfig)
		overrides = nil
		if linked.CLIOverride != nil {
			overrides = [][]byte{linked.CLIOverride}
		}
		linked.Files["capabilities/.gitkeep"] = nil
		for name, data := range linked.Files {
			if err := writeBuildInput(inputs, name, data); err != nil {
				p.close()
				return nil, fmt.Errorf("prepare %s: %v", name, err)
			}
		}
	}
	p.cfg, p.patch, err = loadProjectConfig(dir, inputs, goos, overrides)
	if err != nil {
		p.close()
		if linked != nil {
			return nil, fmt.Errorf("load linked Tauri configuration: %v", err)
		}
		return nil, err
	}
	return p, nil
}

func writeBuildInput(root, name string, data []byte) error {
	rel, err := filepath.Localize(name)
	if err != nil {
		return err
	}
	dst := filepath.Join(root, rel)
	if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0600)
}

func (p *buildProject) override(dir string, patch []byte, fn func() error) error {
	if p.snapshot != "" {
		dir = p.snapshot
	}
	return withCLIOverrideFile(dir, patch, fn)
}

// A replacement with an empty destination hides a file. Include files that
// disappeared from Tauri, including an entire nested capability directory.
func linkedReplacements(dir, snapshot string, replace func(string, string)) error {
	names := []string{core.ConfigFileName, core.CLIOverrideConfigFileName}
	for _, target := range []string{"darwin", "windows", "linux", "ios", "android"} {
		names = append(names, core.PlatformConfigFileName(target))
	}
	for _, name := range names {
		dst := filepath.Join(snapshot, name)
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			if _, err := os.Lstat(filepath.Join(dir, name)); os.IsNotExist(err) {
				continue
			}
			dst = ""
		} else if err != nil {
			return err
		} else {
			raw, err := os.ReadFile(dst)
			if err != nil {
				return err
			}
			data, changed, err := withoutWindowsSigning(raw)
			if err != nil {
				return err
			}
			if changed {
				if err = os.WriteFile(dst, data, 0600); err != nil {
					return err
				}
			}
		}
		replace(name, dst)
	}
	for _, root := range []string{dir, snapshot} {
		base := filepath.Join(root, "capabilities")
		err := filepath.WalkDir(base, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				if file == base && os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			name, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			if root == snapshot {
				replace(name, file)
			} else if ipc.IsCapabilityFile(filepath.ToSlash(name)) {
				replace(name, "")
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
