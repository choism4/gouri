// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// DirectiveKind identifies a Cargo build-script directive emitted as data.
type DirectiveKind string

const (
	DirectiveRerunIfEnvChanged        DirectiveKind = "cargo:rerun-if-env-changed"
	DirectiveRerunIfChanged           DirectiveKind = "cargo:rerun-if-changed"
	DirectiveRustcCheckCfg            DirectiveKind = "cargo:rustc-check-cfg"
	DirectiveRustcCfg                 DirectiveKind = "cargo:rustc-cfg"
	DirectiveRustcEnv                 DirectiveKind = "cargo:rustc-env"
	DirectiveRustcLinkArg             DirectiveKind = "cargo:rustc-link-arg"
	DirectiveWarning                  DirectiveKind = "cargo:warning"
	DirectivePermissionFilesPath      DirectiveKind = "cargo:PERMISSION_FILES_PATH"
	DirectiveStaticVCRuntimeMetabuild DirectiveKind = "static-vcruntime-metabuild"
)

// Directive represents a single ordered build-script instruction.
// Raw preserves the exact upstream line (or "static_vcruntime::metabuild()" for the hook).
type Directive struct {
	Kind  DirectiveKind `json:"kind"`
	Key   string        `json:"key,omitempty"`
	Value string        `json:"value,omitempty"`
	Raw   string        `json:"raw"`
}

func (d Directive) String() string { return d.Raw }

// BuildResult collects all ordered directives and messages produced by a build call.
type BuildResult struct {
	Directives []Directive `json:"directives"`
	// EnvUpdates mirrors process env mutations upstream performs via unsafe env::set_var.
	EnvUpdates map[string]string `json:"env_updates,omitempty"`
	// StaticVCRuntime records the resolved decision from should_static_link_vc_runtime.
	StaticVCRuntime bool `json:"static_vc_runtime"`
}

func (r *BuildResult) addDirective(kind DirectiveKind, key, value, raw string) {
	if r == nil {
		return
	}
	r.Directives = append(r.Directives, Directive{
		Kind:  kind,
		Key:   key,
		Value: value,
		Raw:   raw,
	})
}

func (r *BuildResult) addRerunIfEnvChanged(name string) {
	r.addDirective(DirectiveRerunIfEnvChanged, name, "", "cargo:rerun-if-env-changed="+name)
}

func (r *BuildResult) addRerunIfChanged(path string) {
	r.addDirective(DirectiveRerunIfChanged, path, "", "cargo:rerun-if-changed="+path)
}

func (r *BuildResult) addRustcCheckCfg(alias string) {
	val := "cfg(" + alias + ")"
	r.addDirective(DirectiveRustcCheckCfg, alias, val, "cargo:rustc-check-cfg="+val)
}

func (r *BuildResult) addRustcCfg(alias string) {
	r.addDirective(DirectiveRustcCfg, alias, "", "cargo:rustc-cfg="+alias)
}

func (r *BuildResult) addRustcEnv(key, value string) {
	r.addDirective(DirectiveRustcEnv, key, value, "cargo:rustc-env="+key+"="+value)
}

func (r *BuildResult) addRustcLinkArg(arg string) {
	r.addDirective(DirectiveRustcLinkArg, "", arg, "cargo:rustc-link-arg="+arg)
}

func (r *BuildResult) addWarning(msg string) {
	r.addDirective(DirectiveWarning, "", msg, "cargo:warning="+msg)
}

func (r *BuildResult) addStaticVCRuntimeMetabuild() {
	r.addDirective(DirectiveStaticVCRuntimeMetabuild, "", "", "static_vcruntime::metabuild()")
}

// JSONCodec supplies JSON parsing, Config decoding, and serialization.
// A sibling worker owns internal/port/serdejson; tauribuild does not define
// custom serde_json parsing or serialization rules.
type JSONCodec interface {
	// ParseValue parses a JSON string (e.g. TAURI_CONFIG) into a generic JSON value.
	ParseValue(raw string) (any, error)
	// DecodeConfig converts a merged JSON value into tauriutils.Config.
	DecodeConfig(val any) (tauriutils.Config, error)
	// Marshal serializes a Go value (e.g. capabilities or ACL manifests) to compact JSON.
	Marshal(v any) (string, error)
}

// Env abstracts build-script environment variables and the current working directory.
type Env interface {
	LookupEnv(key string) (string, bool)
	ListEnv() []string
	SetEnv(key, value string) error
	Getwd() (string, error)
}

type osEnv struct{}

func (osEnv) LookupEnv(key string) (string, bool) { return os.LookupEnv(key) }
func (osEnv) ListEnv() []string                   { return os.Environ() }
func (osEnv) SetEnv(key, value string) error      { return os.Setenv(key, value) }
func (osEnv) Getwd() (string, error)              { return os.Getwd() }

// VersionInfoKind identifies the numeric version fields written by tauri-winres.
type VersionInfoKind string

const (
	VersionInfoFileVersion    VersionInfoKind = "FILEVERSION"
	VersionInfoProductVersion VersionInfoKind = "PRODUCTVERSION"
)

// WindowsResourceCompiler abstracts tauri_winres::WindowsResource.
type WindowsResourceCompiler interface {
	SetManifest(manifest string)
	AppendRCContent(content string)
	SetVersionInfo(kind VersionInfoKind, version uint64)
	Set(name, value string)
	SetIconWithID(path, id string)
	Compile() error
}

// CargoDependencyKind distinguishes build-dependencies from normal dependencies.
type CargoDependencyKind string

const (
	CargoDependencyBuild  CargoDependencyKind = "build"
	CargoDependencyNormal CargoDependencyKind = "normal"
)

// CargoDependency models the feature-bearing subset of cargo_toml::Dependency.
type CargoDependency struct {
	Features []string
}

// CargoManifest models the subset of cargo_toml::Manifest read by tauri-build.
type CargoManifest struct {
	PackageName       string
	HasPackage        bool
	Dependencies      map[string]CargoDependency
	BuildDependencies map[string]CargoDependency
	TargetDeps        map[string]CargoTargetDeps
}

// CargoTargetDeps models per-target dependency tables in Cargo.toml.
type CargoTargetDeps struct {
	Dependencies      map[string]CargoDependency
	BuildDependencies map[string]CargoDependency
}

// ManifestParser abstracts cargo_toml::Manifest::from_path_with_metadata.
type ManifestParser interface {
	ParseManifest(path string) (CargoManifest, error)
}

// ResourceEntry represents one resolved resource path paired with its relative target.
type ResourceEntry struct {
	SourcePath string
	TargetPath string
}

// ResolvedResources holds the resolved entries and rerun-if-changed watch paths.
type ResolvedResources struct {
	Entries        []ResourceEntry
	RerunIfChanged []string
}

// ResourceResolver abstracts tauri_utils::resources::{ResourcePaths, external_binaries}.
type ResourceResolver interface {
	ExternalBinaries(paths []string, targetTriple string, target tauriutils.Target) []string
	ResolvePaths(patterns []string, allowWalk bool) (ResolvedResources, error)
	ResolveMap(mapping map[string]string, allowWalk bool) (ResolvedResources, error)
}

// GlobalAPIScriptsSaver abstracts tauri_utils::plugin::save_global_api_scripts_paths.
type GlobalAPIScriptsSaver interface {
	SaveGlobalAPIScriptsPaths(outDir string, scripts []string) error
}

// MobileHooks abstracts tauri_utils::build::update_android_manifest (unported on port-ledger).
type MobileHooks interface {
	UpdateAndroidManifest(blockName, parentTag, content string) error
}

// CodegenInput passes resolved config and options into CodegenRunner.
type CodegenInput struct {
	Dev          bool
	Config       tauriutils.Config
	ConfigParent string
	Capabilities []string
	Test         bool
}

// CodegenRunner abstracts tauri_codegen::{get_config, context_codegen}.
type CodegenRunner interface {
	GetConfig(configPath string) (tauriutils.Config, string, error)
	GenerateContext(input CodegenInput) (string, error)
}

// Deps bundles optional collaborators and authorized output roots for TryBuild and helpers.
// Working defaults backed by repo packages are provided for Env, TOML (internal/port/toml),
// GlobFinder (internal/port/glob), ManifestParser (internal/port/toml),
// ResourceResolver (external_binaries + ResourcePaths), and GlobalAPIScriptsSaver
// (__global-api-script.js).
//
// External collaborators without in-package defaults return an explicit error naming
// the missing interface when required:
//   - JSONCodec (pending internal/port/serdejson on port-ledger)
//   - WindowsResourceCompiler (required for Windows targets)
//   - CodegenRunner (required when Attributes.Codegen is set)
type Deps struct {
	Env                   Env
	JSON                  JSONCodec
	TOML                  acl.TOMLParser
	GlobFinder            acl.GlobPathFinder
	ManifestParser        ManifestParser
	ResourceResolver      ResourceResolver
	WindowsResource       func() WindowsResourceCompiler
	GlobalAPIScriptsSaver GlobalAPIScriptsSaver
	MobileHooks           MobileHooks
	CodegenRunner         CodegenRunner
	// WriteRoot constrains OUT_DIR outputs (ACL files, gen/schemas, permissions/autogenerated,
	// __global-api-script.js, codegen output). When empty, it defaults to OUT_DIR.
	// Paths resolving outside WriteRoot via ".." or symlinks are rejected.
	WriteRoot string
	// TargetWriteRoot authorizes target_dir outputs (bundle.externalBin sidecars,
	// bundle.resources, macOS Frameworks, and Windows GNU WebView2Loader.dll).
	// When empty, it defaults to WriteRoot.
	TargetWriteRoot string
	// AndroidWriteRoot authorizes TAURI_ANDROID_PROJECT_PATH outputs
	// (tauri.settings.gradle, app/tauri.build.gradle.kts, and app/src/main/AndroidManifest.xml).
	// When empty, it defaults to WriteRoot.
	AndroidWriteRoot string
	// ConfigFormats overrides tauri-utils config format discovery.
	// When nil, tauriutils.DefaultBuildFormats (JSON only) is used.
	ConfigFormats *tauriutils.FormatOptions
	// HomeDir overrides os.UserHomeDir() when searching macOS ~/Library/Frameworks.
	HomeDir string
	// FrameworkSearchRoots overrides ["/Library/Frameworks/", "/Network/Library/Frameworks/"].
	// Used only by tests that inspect framework resolution without touching system dirs.
	FrameworkSearchRoots []string
	// DisableSystemFrameworks skips /Library/Frameworks and /Network/Library/Frameworks
	// lookups in isolated tests.
	DisableSystemFrameworks bool
	// HostOS overrides runtime.GOOS for macOS-only branches (e.g. Info.plist rerun checks).
	HostOS string
}

func (d Deps) env() Env {
	if d.Env != nil {
		return d.Env
	}
	return osEnv{}
}

func (d Deps) tomlParser() acl.TOMLParser {
	if d.TOML != nil {
		return d.TOML
	}
	return defaultTOMLParser{}
}

func (d Deps) globFinder(cwd string) acl.GlobPathFinder {
	if d.GlobFinder != nil {
		return d.GlobFinder
	}
	return defaultGlobPathFinder{cwd: cwd}
}

func (d Deps) manifestParser() ManifestParser {
	if d.ManifestParser != nil {
		return d.ManifestParser
	}
	return defaultManifestParser{}
}

func (d Deps) resourceResolver(cwd string) ResourceResolver {
	if d.ResourceResolver != nil {
		return d.ResourceResolver
	}
	return defaultResourceResolver{cwd: cwd}
}

func (d Deps) targetWriteRoot(writeRoot string) string {
	if d.TargetWriteRoot != "" {
		return d.TargetWriteRoot
	}
	return writeRoot
}

func (d Deps) androidWriteRoot(writeRoot string) string {
	if d.AndroidWriteRoot != "" {
		return d.AndroidWriteRoot
	}
	return writeRoot
}

func (d Deps) configFormats() tauriutils.FormatOptions {
	if d.ConfigFormats != nil {
		return *d.ConfigFormats
	}
	return tauriutils.DefaultBuildFormats
}

func (d Deps) requireJSON() (JSONCodec, error) {
	if d.JSON == nil {
		return nil, errors.New("JSONCodec is not configured")
	}
	return d.JSON, nil
}

// safeJoinUnder joins root and rel and verifies the resolved absolute path
// stays inside root after resolving symlinks on the deepest existing ancestor.
// On Windows, case-insensitive volume/prefix matching is handled via filepath.Rel.
func safeJoinUnder(root, rel string) (string, error) {
	if root == "" {
		return "", errors.New("output root directory is empty")
	}
	absRoot, err := canonicalizeWithExistingAncestor(root)
	if err != nil {
		return "", fmt.Errorf("failed to resolve output root %q: %w", root, err)
	}
	var candidate string
	if filepath.IsAbs(rel) {
		candidate = rel
	} else {
		candidate = filepath.Join(absRoot, rel)
	}
	absCand, err := canonicalizeWithExistingAncestor(candidate)
	if err != nil {
		return "", fmt.Errorf("failed to resolve output path %q: %w", candidate, err)
	}
	if !isWithinRoot(absRoot, absCand) {
		return "", fmt.Errorf("refusing to write outside output root %q: %q resolves to %q", absRoot, rel, absCand)
	}
	return absCand, nil
}

// ensureWithinRoot verifies an already-chosen destination path stays strictly inside root.
func ensureWithinRoot(root, dest string) (string, error) {
	if root == "" {
		return "", errors.New("output root directory is empty")
	}
	absRoot, err := canonicalizeWithExistingAncestor(root)
	if err != nil {
		return "", fmt.Errorf("failed to resolve output root %q: %w", root, err)
	}
	absDest, err := canonicalizeWithExistingAncestor(dest)
	if err != nil {
		return "", fmt.Errorf("failed to resolve destination %q: %w", dest, err)
	}
	if !isWithinRoot(absRoot, absDest) {
		return "", fmt.Errorf("refusing to write outside output root %q: %q resolves to %q", absRoot, dest, absDest)
	}
	return absDest, nil
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	parentPrefix := ".." + string(filepath.Separator)
	return rel != ".." && !strings.HasPrefix(rel, parentPrefix)
}

// canonicalizeWithExistingAncestor resolves symlinks along the deepest existing
// prefix of path and then re-appends the remaining non-existent path segments.
// This catches symlink escapes even before the target file or subdir exists.
func canonicalizeWithExistingAncestor(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	cur := abs
	var tail []string
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			res := real
			for i := len(tail) - 1; i >= 0; i-- {
				res = filepath.Join(res, tail[i])
			}
			return filepath.Clean(res), nil
		}
		if !os.IsNotExist(err) {
			// Still check parent if error is e.g. ENOTDIR/ELOOP: bubble real errors.
			return "", err
		}
		if info, lerr := os.Lstat(cur); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			linkTarget, rerr := os.Readlink(cur)
			if rerr != nil {
				return "", rerr
			}
			if !filepath.IsAbs(linkTarget) {
				linkTarget = filepath.Join(filepath.Dir(cur), linkTarget)
			}
			cur = filepath.Clean(linkTarget)
			continue
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
