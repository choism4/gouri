package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/tauricodegen"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func isolationDir(appDir string, security core.SecurityConfig) (string, error) {
	if len(security.Pattern) == 0 {
		return "", nil
	}
	p, err := tauriutils.UnmarshalPatternJSON(security.Pattern)
	if err != nil {
		return "", fmt.Errorf("app.security.pattern: %w", err)
	}
	if p.Use != "isolation" {
		return "", nil
	}

	dir := filepath.FromSlash(p.Dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(appDir, dir)
	}
	return dir, nil
}

// An isolation frame is part of the executable, separate from the public
// frontend assets. Compile it after the frontend hook, including on dev
// rebuilds, without changing the source directory or storing runtime keys.
func embedIsolation(appDir string, security core.SecurityConfig, patch []byte) ([]byte, error) {
	dir, err := isolationDir(appDir, security)
	if err != nil {
		return nil, err
	}
	if dir == "" {
		return patch, nil
	}
	ok, err := appEmbedsFile(appDir, core.CLIOverrideConfigFileName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("app.security.pattern: isolation requires embedding gouri*.conf.json and loading it with core.ParseConfigFS")
	}
	tmp, err := os.MkdirTemp("", "gouri-isolation-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	opts := tauricodegen.NewAssetOptions(tauricodegen.PatternKind{Use: tauricodegen.PatternIsolation, Dir: dir})
	opts.OutDir, opts.WriteRoot = tmp, tmp
	if d := security.DangerousDisableAssetCSPModification; d != nil {
		if d.Directives != nil {
			opts.DangerousDisableAssetCSPModification = tauricodegen.DisabledCSPModificationList(d.Directives...)
		} else {
			opts.DangerousDisableAssetCSPModification = tauricodegen.DisabledCSPModificationFlag(d.All)
		}
	}
	assets, err := tauricodegen.IsolationAssets(dir, &opts)
	if err != nil {
		return nil, fmt.Errorf("app.security.pattern: %w", err)
	}
	page := core.IsolationPage{}
	for _, asset := range assets.Assets {
		if asset.Key.String() == "/index.html" {
			page.HTML = asset.Data
			break
		}
	}
	if len(page.HTML) == 0 {
		return nil, fmt.Errorf("app.security.pattern: no index.html in %s", dir)
	}
	for _, hash := range assets.CSPHashes.SortedGlobalHashes() {
		if hash.Kind == tauriutils.CspHashStyle {
			page.Styles = append(page.Styles, hash.Value)
		} else {
			page.Scripts = append(page.Scripts, hash.Value)
		}
	}
	page.Scripts = append(page.Scripts, assets.CSPHashes.InlineScripts["/index.html"]...)
	data, err := json.Marshal(map[string]any{"app": map[string]any{"security": map[string]any{"isolationPage": page}}})
	if err != nil || patch == nil {
		return data, err
	}
	return core.MergeConfigJSON(patch, data)
}
