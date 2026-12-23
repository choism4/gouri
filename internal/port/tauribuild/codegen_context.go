// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-build 2.7.6, src/codegen/mod.rs and src/codegen/context.rs.
// Delegates tauri-codegen::{get_config, context_codegen} to CodegenRunner.

package tauribuild

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// CodegenContext is a builder for generating a Tauri application context at build time.
type CodegenContext struct {
	configPath   string
	hasCfgPath   bool
	outFile      string
	capabilities []string
	hasCaps      bool
}

// DefaultCodegenContext returns CodegenContext::default().
func DefaultCodegenContext() CodegenContext {
	return CodegenContext{
		outFile: "tauri-build-context.rs",
	}
}

// NewCodegenContext creates a new CodegenContext filled with default options.
func NewCodegenContext() CodegenContext {
	return DefaultCodegenContext()
}

// ConfigPath sets the path to tauri.conf.json relative to the crate directory.
// Deprecated upstream since 2.12.0 in favor of Attributes.ConfigPath.
func (c CodegenContext) ConfigPath(configPath string) CodegenContext {
	c.configPath = configPath
	c.hasCfgPath = true
	return c
}

// OutFile sets the output file path relative to OUT_DIR.
// Defaults to "tauri-build-context.rs".
func (c CodegenContext) OutFile(filename string) CodegenContext {
	c.outFile = filename
	return c
}

// Capability appends a capability file path to the generated context.
func (c CodegenContext) Capability(path string) CodegenContext {
	c.hasCaps = true
	c.capabilities = append(c.capabilities, path)
	return c
}

func (c CodegenContext) tryBuild(deps Deps, res *BuildResult) (string, error) {
	if deps.CodegenRunner == nil {
		return "", errors.New("CodegenRunner is not configured")
	}
	cfgPath := "tauri.conf.json"
	if c.hasCfgPath {
		cfgPath = c.configPath
	}
	config, configParent, err := deps.CodegenRunner.GetConfig(cfgPath)
	if err != nil {
		return "", err
	}

	if config.Build.FrontendDist != nil {
		switch config.Build.FrontendDist.Kind {
		case tauriutils.FrontendDistDirectory:
			distPath := filepath.Join(configParent, config.Build.FrontendDist.Directory)
			if pathExists(distPath) {
				res.addRerunIfChanged(distPath)
			}
		case tauriutils.FrontendDistFiles:
			for _, p := range config.Build.FrontendDist.Files {
				res.addRerunIfChanged(filepath.Join(configParent, p))
			}
		}
	}
	for _, icon := range config.Bundle.Icon {
		res.addRerunIfChanged(filepath.Join(configParent, icon))
	}
	if config.App.TrayIcon != nil {
		res.addRerunIfChanged(filepath.Join(configParent, config.App.TrayIcon.IconPath))
	}

	hostOS := deps.HostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	if hostOS == "darwin" || hostOS == "macos" {
		infoPlistPath := filepath.Join(configParent, "Info.plist")
		if pathExists(infoPlistPath) {
			res.addRerunIfChanged(infoPlistPath)
		}
		if config.Bundle.MacOS.InfoPlist != nil {
			p := filepath.Join(configParent, *config.Bundle.MacOS.InfoPlist)
			if pathExists(p) {
				res.addRerunIfChanged(p)
			}
		}
	}

	env := deps.env()
	dev, err := IsDev(env)
	if err != nil {
		return "", err
	}
	var caps []string
	if c.hasCaps {
		caps = append([]string(nil), c.capabilities...)
	}
	code, err := deps.CodegenRunner.GenerateContext(CodegenInput{
		Dev:          dev,
		Config:       config,
		ConfigParent: configParent,
		Capabilities: caps,
		Test:         false,
	})
	if err != nil {
		return "", err
	}

	outDir, ok := env.LookupEnv("OUT_DIR")
	if !ok {
		return "", errors.New("unable to find OUT_DIR during tauri-build")
	}
	writeRoot := deps.WriteRoot
	if writeRoot == "" {
		writeRoot = outDir
	}
	out, err := safeJoinUnder(writeRoot, filepath.Join(outDir, c.outFile))
	if err != nil {
		return "", fmt.Errorf("`Codegen` output path rejected: %w", err)
	}
	parent := filepath.Dir(out)
	if parent == "" {
		return "", errors.New("`Codegen` could not find the parent to `out_file` while creating the file")
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(out, []byte(code+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("Unable to create output file during tauri-build %s: %w", out, err)
	}
	return out, nil
}
