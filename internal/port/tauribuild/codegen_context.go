// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-build 2.7.6, src/codegen/mod.rs and src/codegen/context.rs.
// Connects CodegenContext to internal/port/tauricodegen by default; callers may
// still supply Deps.CodegenRunner to substitute a fake in tests.

package tauribuild

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauricodegen"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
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
	runner := deps.CodegenRunner
	if runner == nil {
		runner = defaultCodegenRunner{deps: deps}
	}
	cfgPath := "tauri.conf.json"
	if c.hasCfgPath {
		cfgPath = c.configPath
	}
	config, configParent, err := runner.GetConfig(cfgPath)
	if err != nil {
		return "", err
	}

	if config.Build.FrontendDist != nil {
		switch config.Build.FrontendDist.Kind {
		case tauriutils.FrontendDistDirectory:
			distPath := rustJoin(configParent, config.Build.FrontendDist.Directory)
			if pathExists(distPath) {
				res.addRerunIfChanged(distPath)
			}
		case tauriutils.FrontendDistFiles:
			for _, p := range config.Build.FrontendDist.Files {
				res.addRerunIfChanged(rustJoin(configParent, p))
			}
		}
	}
	for _, icon := range config.Bundle.Icon {
		res.addRerunIfChanged(rustJoin(configParent, icon))
	}
	if config.App.TrayIcon != nil {
		res.addRerunIfChanged(rustJoin(configParent, config.App.TrayIcon.IconPath))
	}

	hostOS := deps.HostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	if hostOS == "darwin" || hostOS == "macos" {
		infoPlistPath := rustJoin(configParent, "Info.plist")
		if pathExists(infoPlistPath) {
			res.addRerunIfChanged(infoPlistPath)
		}
		if config.Bundle.MacOS.InfoPlist != nil {
			p := rustJoin(configParent, *config.Bundle.MacOS.InfoPlist)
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
	code, err := runner.GenerateContext(CodegenInput{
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
	if !ok || outDir == "" {
		return "", errors.New("unable to find OUT_DIR during tauri-build")
	}
	writeRoot := deps.WriteRoot
	if writeRoot == "" {
		writeRoot = outDir
	}
	out, err := safeJoinUnder(writeRoot, rustJoin(outDir, c.outFile))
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
	if err := tauriutils.WriteIfChanged(out, []byte(code+"\n")); err != nil {
		return "", fmt.Errorf("Unable to create output file during tauri-build %s: %w", out, err)
	}
	return out, nil
}

// defaultCodegenRunner wires tauri-build's CodegenContext to internal/port/tauricodegen.
type defaultCodegenRunner struct {
	deps Deps
}

func (r defaultCodegenRunner) GetConfig(cfgPath string) (tauriutils.Config, string, error) {
	codec, err := r.deps.requireJSON()
	if err != nil {
		return tauriutils.Config{}, "", err
	}
	env := r.deps.env()
	sys := hostRustSystem()
	absPath := cfgPath
	if !sys.IsAbsolute(cfgPath) {
		cwd, err := env.Getwd()
		if err != nil {
			return tauriutils.Config{}, "", &tauricodegen.CodegenConfigError{Kind: tauricodegen.ErrConfigCurrentDir, Err: err}
		}
		absPath = sys.Join(cwd, cfgPath)
	}
	parent, ok := sys.Parent(absPath)
	if !ok || parent == "" {
		return tauriutils.Config{}, "", &tauricodegen.CodegenConfigError{Kind: tauricodegen.ErrConfigParent, Target: absPath}
	}
	target := tauriTargetFromEnv(env, r.deps.HostOS)
	raw, _, err := tauriutils.ReadFromWithFormats(target, parent, r.deps.configFormats())
	if err != nil {
		return tauriutils.Config{}, "", &tauricodegen.CodegenConfigError{Kind: tauricodegen.ErrConfigParse, Err: err}
	}
	doc := serdejson.Generic(raw)
	if inline, ok := env.LookupEnv("TAURI_CONFIG"); ok {
		patch, err := codec.ParseValue(inline)
		if err != nil {
			return tauriutils.Config{}, "", &tauricodegen.CodegenConfigError{Kind: tauricodegen.ErrConfigFormatInline, Err: err}
		}
		tauriutils.Merge(&doc, patch)
	}
	resolvedVer, hasResolvedVer, err := resolveConfigVersionRelativeTo(&doc, parent)
	if err != nil {
		return tauriutils.Config{}, "", &tauricodegen.CodegenConfigError{Kind: tauricodegen.ErrConfigJSON, Err: err}
	}
	cfg, err := codec.DecodeConfig(doc)
	if err != nil {
		return tauriutils.Config{}, "", &tauricodegen.CodegenConfigError{Kind: tauricodegen.ErrConfigJSON, Err: err}
	}
	if hasResolvedVer {
		cfg.Version = resolvedVer
	}
	return cfg, parent, nil
}

// resolveConfigVersionRelativeTo resolves a `version` string relative to
// parent without mutating process-wide cwd, matching tauri-utils 2.10.4
// src/config.rs:3956-3991 (PackageVersionVisitor::visit_str).
//
// Relative paths are joined without lexical cleaning (rustJoin) so the OS
// resolves symlinks before `..` just as Rust does after set_current_dir.
// The extracted `version` field inside a referenced JSON file is validated
// directly as semver (no recursive file lookup), and when handled here the
// `version` key is removed from doc so decodeVersionString never probes the
// process cwd for a file with the same name.
func resolveConfigVersionRelativeTo(doc *any, parent string) (*string, bool, error) {
	m, ok := (*doc).(map[string]any)
	if !ok {
		return nil, false, nil
	}
	rawVer, exists := m["version"]
	if !exists || rawVer == nil {
		return nil, false, nil
	}
	ver, ok := rawVer.(string)
	if !ok || ver == "" {
		return nil, false, nil
	}
	sys := hostRustSystem()
	if sys.IsAbsolute(ver) {
		return nil, false, nil
	}
	resolved := rustJoin(parent, ver)
	if pathExists(resolved) {
		data, err := os.ReadFile(resolved)
		if err != nil {
			return nil, false, fmt.Errorf("failed to read version JSON file: %s", ver)
		}
		parsed, err := serdejson.Parse(data)
		if err != nil {
			return nil, false, fmt.Errorf("failed to read version JSON file: %s", ver)
		}
		obj, ok := serdejson.Generic(parsed).(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("`tauri.conf.json > version` value is not a path to a JSON object")
		}
		vv, ok := obj["version"]
		if !ok {
			return nil, false, fmt.Errorf("JSON must contain a `version` field")
		}
		vs, ok := vv.(string)
		if !ok {
			return nil, false, fmt.Errorf("`%s > version` must be a string", ver)
		}
		norm, err := tauriutils.ParseSemver(vs)
		if err != nil {
			return nil, false, fmt.Errorf("`tauri.conf.json > version` must be a semver string")
		}
		delete(m, "version")
		return &norm, true, nil
	}
	norm, err := tauriutils.ParseSemver(ver)
	if err != nil {
		return nil, false, fmt.Errorf("`tauri.conf.json > version` must be a semver string")
	}
	delete(m, "version")
	return &norm, true, nil
}

func (r defaultCodegenRunner) GenerateContext(in CodegenInput) (string, error) {
	env := r.deps.env()
	outDir, hasOutDir := env.LookupEnv("OUT_DIR")
	if !hasOutDir {
		outDir = ""
	}
	writeRoot := r.deps.WriteRoot
	if outDir != "" && writeRoot == "" {
		writeRoot = outDir
	}
	codec, err := r.deps.requireJSON()
	if err != nil {
		return "", err
	}
	caps, err := convertCapabilityEntries(in.Config.App.Security.Capabilities, codec)
	if err != nil {
		return "", err
	}
	target := aclTargetFromEnv(env, r.deps.HostOS)
	pkgName, _ := env.LookupEnv("CARGO_PKG_NAME")
	pkgVer, _ := env.LookupEnv("CARGO_PKG_VERSION")
	pkgAuthors, _ := env.LookupEnv("CARGO_PKG_AUTHORS")
	pkgDesc, _ := env.LookupEnv("CARGO_PKG_DESCRIPTION")
	_, enableIsolation := env.LookupEnv("CARGO_FEATURE_ISOLATION")

	gen, err := tauricodegen.GenerateContext(tauricodegen.ContextData{
		Dev:          in.Dev,
		Config:       tauriConfigAdapter{cfg: in.Config, caps: caps},
		ConfigParent: in.ConfigParent,
		OutDir:       outDir,
		WriteRoot:    writeRoot,
		Package: tauricodegen.PackageInfo{
			Name:        pkgName,
			Version:     pkgVer,
			Authors:     pkgAuthors,
			Description: pkgDesc,
			CrateName:   pkgName,
		},
		Target:          target,
		Capabilities:    in.Capabilities,
		Test:            in.Test,
		EnableIsolation: enableIsolation,
		TOMLParser:      r.deps.tomlParser(),
	})
	if err != nil {
		return "", err
	}
	return string(gen.GoSource), nil
}

func tauriTargetFromEnv(env Env, hostOS string) tauriutils.Target {
	if triple, ok := env.LookupEnv("TAURI_ENV_TARGET_TRIPLE"); ok {
		return tauriutils.TargetFromTriple(triple)
	}
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	switch hostOS {
	case "darwin", "macos":
		return tauriutils.TargetMacOS
	case "windows":
		return tauriutils.TargetWindows
	case "ios":
		return tauriutils.TargetIos
	case "android":
		return tauriutils.TargetAndroid
	default:
		return tauriutils.TargetLinux
	}
}

func aclTargetFromEnv(env Env, hostOS string) acl.Target {
	if triple, ok := env.LookupEnv("TAURI_ENV_TARGET_TRIPLE"); ok {
		return acl.TargetFromTriple(triple)
	}
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	switch hostOS {
	case "darwin", "macos":
		return acl.TargetMacOS
	case "windows":
		return acl.TargetWindows
	case "ios":
		return acl.TargetIOS
	case "android":
		return acl.TargetAndroid
	default:
		return acl.TargetLinux
	}
}

type tauriConfigAdapter struct {
	cfg  tauriutils.Config
	caps []acl.CapabilityEntry
}

func (a tauriConfigAdapter) ProductName() (string, bool) {
	if a.cfg.ProductName == nil {
		return "", false
	}
	return *a.cfg.ProductName, true
}

func (a tauriConfigAdapter) Version() (string, bool) {
	if a.cfg.Version == nil {
		return "", false
	}
	return *a.cfg.Version, true
}

func (a tauriConfigAdapter) BuildDevURL() (string, bool) {
	if a.cfg.Build.DevURL == nil {
		return "", false
	}
	return *a.cfg.Build.DevURL, true
}

func (a tauriConfigAdapter) BuildFrontendDist() (*tauricodegen.FrontendDist, bool) {
	if a.cfg.Build.FrontendDist == nil {
		return nil, false
	}
	fd := a.cfg.Build.FrontendDist
	out := &tauricodegen.FrontendDist{
		URL:       fd.URL,
		Directory: fd.Directory,
		Files:     append([]string(nil), fd.Files...),
	}
	switch fd.Kind {
	case tauriutils.FrontendDistURL:
		out.Kind = tauricodegen.FrontendDistURL
	case tauriutils.FrontendDistDirectory:
		out.Kind = tauricodegen.FrontendDistDirectory
	case tauriutils.FrontendDistFiles:
		out.Kind = tauricodegen.FrontendDistFiles
	default:
		// Preserve unknown variant so tauricodegen.GenerateContext rejects it
		// instead of silently defaulting to FrontendDistURL (0).
		out.Kind = tauricodegen.FrontendDistKind(^uint8(0))
	}
	return out, true
}

func (a tauriConfigAdapter) AppCSP() (string, bool) {
	if a.cfg.App.Security.Csp == nil {
		return "", false
	}
	return a.cfg.App.Security.Csp.String(), true
}

func (a tauriConfigAdapter) AppDevCSP() (string, bool) {
	if a.cfg.App.Security.DevCsp == nil {
		return "", false
	}
	return a.cfg.App.Security.DevCsp.String(), true
}

func (a tauriConfigAdapter) AppSecurityPattern() tauricodegen.PatternKind {
	if a.cfg.App.Security.Pattern.Use == "isolation" {
		return tauricodegen.PatternKind{Use: tauricodegen.PatternIsolation, Dir: a.cfg.App.Security.Pattern.Dir}
	}
	return tauricodegen.PatternKind{Use: tauricodegen.PatternBrownfield}
}

func (a tauriConfigAdapter) AppFreezePrototype() bool {
	return a.cfg.App.Security.FreezePrototype
}

func (a tauriConfigAdapter) AppDangerousDisableAssetCSPModification() tauricodegen.DisabledCSPModificationKind {
	d := a.cfg.App.Security.DangerousDisableAssetCspModification
	return tauricodegen.DisabledCSPModificationKind{
		IsList: d.IsList,
		Flag:   d.Flag,
		List:   append([]string(nil), d.List...),
	}
}

func (a tauriConfigAdapter) AppWithGlobalTauri() bool {
	return a.cfg.App.WithGlobalTauri
}

func (a tauriConfigAdapter) AppTrayIconPath() (string, bool) {
	if a.cfg.App.TrayIcon == nil {
		return "", false
	}
	return a.cfg.App.TrayIcon.IconPath, true
}

func (a tauriConfigAdapter) BundleIcons() []string {
	return append([]string(nil), a.cfg.Bundle.Icon...)
}

func (a tauriConfigAdapter) MacOSBundleName() (string, bool) {
	if a.cfg.Bundle.MacOS.BundleName == nil {
		return "", false
	}
	return *a.cfg.Bundle.MacOS.BundleName, true
}

func (a tauriConfigAdapter) MacOSBundleVersion() (string, bool) {
	if a.cfg.Bundle.MacOS.BundleVersion == nil {
		return "", false
	}
	return *a.cfg.Bundle.MacOS.BundleVersion, true
}

func (a tauriConfigAdapter) ConfiguredCapabilities() []acl.CapabilityEntry {
	return append([]acl.CapabilityEntry(nil), a.caps...)
}
