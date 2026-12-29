package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// configFlag collects repeated --config values (inline JSON objects or JSON file paths),
// applied as RFC 7396 merge patches on top of gouri.conf.json like `tauri build --config`.
type configFlag []string

func (c *configFlag) String() string { return strings.Join(*c, " ") }

func (c *configFlag) Set(v string) error {
	*c = append(*c, v)
	return nil
}

// resolveConfigOverrides returns the GOURI_CONFIG environment override (if set) followed by
// each --config value, decoded to JSON bytes.
func resolveConfigOverrides(values []string) ([][]byte, error) {
	var raw []string
	if env := strings.TrimSpace(os.Getenv("GOURI_CONFIG")); env != "" {
		raw = append(raw, env)
	}
	raw = append(raw, values...)
	out := make([][]byte, 0, len(raw))
	for _, v := range raw {
		v = strings.TrimSpace(v)
		if strings.HasPrefix(v, "{") {
			out = append(out, []byte(v))
			continue
		}
		if ext := strings.ToLower(filepath.Ext(v)); ext != ".json" {
			return nil, fmt.Errorf("--config %q: expected an inline JSON object or a .json file path", v)
		}
		data, err := os.ReadFile(v)
		if err != nil {
			return nil, fmt.Errorf("--config: %w", err)
		}
		out = append(out, data)
	}
	return out, nil
}

// loadProjectConfig loads <inputs>/gouri.conf.json with the platform overlay for goos and the
// CLI overrides, and verifies the app will see the same layers at runtime.
func loadProjectConfig(appDir, inputs, goos string, overrides [][]byte) (core.Config, []byte, error) {
	cfg, cliPatch, err := core.LoadConfigWithOverrides(filepath.Join(inputs, core.ConfigFileName), goos, overrides)
	if err != nil {
		return core.Config{}, nil, err
	}
	var layered []string
	if name := core.PlatformConfigFileName(goos); name != "" {
		if _, statErr := os.Stat(filepath.Join(inputs, name)); statErr == nil {
			layered = append(layered, name)
		}
	}
	if cliPatch != nil {
		layered = append(layered, core.CLIOverrideConfigFileName)
	}
	for _, name := range layered {
		ok, err := appEmbedsFile(appDir, name)
		if err != nil {
			return core.Config{}, nil, err
		}
		if !ok {
			source := name
			if name == core.CLIOverrideConfigFileName {
				source = "--config/GOURI_CONFIG overrides"
			}
			return core.Config{}, nil, fmt.Errorf("%s would not reach the running app: no //go:embed directive in %s matches %q; embed `gouri*.conf.json` into an embed.FS and load it with core.ParseConfigFS(fsys, runtime.GOOS)", source, appDir, name)
		}
	}
	return cfg, cliPatch, nil
}

// appEmbedsFile reports whether a non-test Go file in appDir has a //go:embed pattern that
// matches name.
func appEmbedsFile(appDir, name string) (bool, error) {
	entries, err := os.ReadDir(appDir)
	if err != nil {
		return false, fmt.Errorf("read app dir: %w", err)
	}
	for _, e := range entries {
		fn := e.Name()
		if e.IsDir() || !strings.HasSuffix(fn, ".go") || strings.HasSuffix(fn, "_test.go") {
			continue
		}
		f, err := os.Open(filepath.Join(appDir, fn))
		if err != nil {
			return false, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		found := false
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			directive, ok := strings.CutPrefix(line, "//go:embed ")
			if !ok {
				continue
			}
			for _, pat := range strings.Fields(directive) {
				pat = strings.TrimPrefix(strings.Trim(pat, "`\""), "all:")
				if m, _ := path.Match(pat, name); m {
					found = true
				}
			}
		}
		scanErr := sc.Err()
		f.Close()
		if scanErr != nil {
			return false, scanErr
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

// withCLIOverrideFile writes the --config merge patch as gouri.cli-override.conf.json for the
// duration of fn so `//go:embed gouri*.conf.json` embeds it, and always removes it (including
// a stale copy from an interrupted build, which would otherwise leak into the binary).
func withCLIOverrideFile(appDir string, cliPatch []byte, fn func() error) error {
	overridePath := filepath.Join(appDir, core.CLIOverrideConfigFileName)
	if err := os.Remove(overridePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale %s: %w", core.CLIOverrideConfigFileName, err)
	}
	if cliPatch == nil {
		return fn()
	}
	if err := os.WriteFile(overridePath, cliPatch, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", core.CLIOverrideConfigFileName, err)
	}
	defer os.Remove(overridePath)
	return fn()
}
