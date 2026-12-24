// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-codegen 2.7.6, src/lib.rs.
//
// Parts with no meaning without Rust / Cargo:
//   - proc_macro2::TokenStream / quote! / ToTokens impl on Cached: replaced by
//     Go source emission referencing //go:embed paths.
//   - OUT_DIR env var fallback: callers pass outDir explicitly; functions in
//     this package do not fall back to reading the process OUT_DIR env var.
//   - backdate() rationale for Cargo incremental rebuild fingerprinting: the
//     2000-01-01 UTC mtime is still applied to written cache files to match
//     upstream file metadata, while generated Go source contains no dates.
//   - get_config() relies on tauri-utils config parsing (in PR 191, under
//     review), so GetConfig accepts a ConfigLoader interface rather than
//     duplicating config parsing here.

// Package tauricodegen translates tauri-codegen 2.7.6 into Go build-time
// asset embedding, CSP hashing, icon caching, and context generation helpers.
package tauricodegen

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauricodegen/vendor"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func hostRustSystem() rustpath.System {
	if runtime.GOOS == "windows" {
		return rustpath.Windows
	}
	return rustpath.Unix
}

// backdateTime is 2000-01-01 00:00:00 UTC (Unix epoch + 946_684_800 seconds).
// Matches upstream src/lib.rs:backdate.
var backdateTime = time.Unix(946_684_800, 0).UTC()

// CodegenConfigErrorKind identifies errors from GetConfig.
type CodegenConfigErrorKind uint8

const (
	ErrConfigCurrentDir CodegenConfigErrorKind = iota + 1
	ErrConfigParent
	ErrConfigFormatInline
	ErrConfigJSON
	ErrConfigParse
)

// CodegenConfigError mirrors tauri_codegen::CodegenConfigError.
type CodegenConfigError struct {
	Kind   CodegenConfigErrorKind
	Target string
	Err    error
}

func (e *CodegenConfigError) Unwrap() error { return e.Err }

func (e *CodegenConfigError) Error() string {
	switch e.Kind {
	case ErrConfigCurrentDir:
		return fmt.Sprintf("unable to access current working directory: %v", e.Err)
	case ErrConfigParent:
		return fmt.Sprintf("Tauri config file has no parent, this shouldn't be possible. file an issue on https://github.com/tauri-apps/tauri - target %s", e.Target)
	case ErrConfigFormatInline:
		return fmt.Sprintf("unable to parse inline JSON TAURI_CONFIG env var: %v", e.Err)
	case ErrConfigJSON:
		return e.Err.Error()
	case ErrConfigParse:
		return e.Err.Error()
	default:
		if e.Err != nil {
			return e.Err.Error()
		}
		return "codegen config error"
	}
}

// ConfigLoader adapts tauri_utils::config::parse::read_from and JSON decoding
// (PR 191, choism4/port-tauriutils-config, under review).
type ConfigLoader interface {
	// ReadFrom reads the raw merged config JSON object for target from dir.
	ReadFrom(target acl.Target, dir string) (map[string]any, error)
	// DecodeConfig decodes the final merged JSON object into a Config.
	DecodeConfig(raw map[string]any) (Config, error)
}

// GetConfig mirrors tauri_codegen::get_config. It reads the config via loader,
// merges inline JSON from the TAURI_CONFIG env var (RFC 7396 merge patch), and
// decodes the final Config with the config parent directory as working dir.
func GetConfig(path string, loader ConfigLoader) (Config, string, error) {
	if loader == nil {
		return nil, "", &CodegenConfigError{Kind: ErrConfigParse, Err: errors.New("config loader is not configured")}
	}
	sys := hostRustSystem()
	absPath := path
	if !sys.IsAbsolute(absPath) {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, "", &CodegenConfigError{Kind: ErrConfigCurrentDir, Err: err}
		}
		absPath = sys.Join(cwd, path)
	}
	parent, ok := sys.Parent(absPath)
	if !ok || parent == "" {
		return nil, "", &CodegenConfigError{Kind: ErrConfigParent, Target: absPath}
	}

	target := currentTarget()
	if triple, ok := os.LookupEnv("TAURI_ENV_TARGET_TRIPLE"); ok {
		target = acl.TargetFromTriple(triple)
	}

	raw, err := loader.ReadFrom(target, parent)
	if err != nil {
		return nil, "", &CodegenConfigError{Kind: ErrConfigParse, Err: err}
	}

	if env, ok := os.LookupEnv("TAURI_CONFIG"); ok {
		rawPatch, err := serdejson.Parse([]byte(env))
		if err != nil {
			return nil, "", &CodegenConfigError{Kind: ErrConfigFormatInline, Err: err}
		}
		merged := jsonMergePatch(raw, serdejson.Generic(rawPatch))
		if m, ok := merged.(map[string]any); ok {
			raw = m
		} else {
			return nil, "", &CodegenConfigError{Kind: ErrConfigJSON, Err: errors.New("merged TAURI_CONFIG must be a JSON object")}
		}
	}

	oldCwd, err := os.Getwd()
	if err != nil {
		return nil, "", &CodegenConfigError{Kind: ErrConfigCurrentDir, Err: err}
	}
	if err := os.Chdir(parent); err != nil {
		return nil, "", &CodegenConfigError{Kind: ErrConfigCurrentDir, Err: err}
	}
	cfg, decErr := loader.DecodeConfig(raw)
	if chErr := os.Chdir(oldCwd); chErr != nil && decErr == nil {
		return nil, "", &CodegenConfigError{Kind: ErrConfigCurrentDir, Err: chErr}
	}
	if decErr != nil {
		return nil, "", &CodegenConfigError{Kind: ErrConfigJSON, Err: decErr}
	}
	return cfg, parent, nil
}

func isRootPath(p string) bool {
	return filepath.Dir(p) == p
}

// jsonMergePatch applies RFC 7396 JSON Merge Patch matching json_patch::merge.
func jsonMergePatch(doc, patch any) any {
	patchObj, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	docObj, ok := doc.(map[string]any)
	if !ok {
		docObj = make(map[string]any, len(patchObj))
	}
	out := make(map[string]any, len(docObj)+len(patchObj))
	for k, v := range docObj {
		out[k] = v
	}
	for k, v := range patchObj {
		if v == nil {
			delete(out, k)
		} else {
			out[k] = jsonMergePatch(out[k], v)
		}
	}
	return out
}

// Checksum computes a 64-character lowercase hex BLAKE3 digest of bytes.
// Matches tauri_codegen::checksum.
func Checksum(b []byte) string {
	h := vendor.NewHasher()
	h.Update(b)
	var digest [32]byte
	h.Finalize(digest[:])
	return hex.EncodeToString(digest[:])
}

// Backdate sets the modification time of path to 2000-01-01 00:00:00 UTC.
// Errors are ignored to match upstream src/lib.rs:backdate.
func Backdate(path string) {
	_ = os.Chtimes(path, backdateTime, backdateTime)
}

// writeIfChanged matches tauri_utils::write_if_changed.
func writeIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	return os.WriteFile(path, content, 0o644)
}

// Cached represents a content-addressed file written to outDir/<blake3hex>.
// Matches tauri_codegen::Cached.
type Cached struct {
	Checksum string
	// RelPath is the forward-slash path relative to outDir (equal to Checksum).
	RelPath string
}

// NewCachedString caches string value under outDir.
func NewCachedString(outDir, value string) (Cached, error) {
	return NewCached(outDir, []byte(value))
}

// NewCached writes content to outDir/<blake3hex> if changed and backdates it.
func NewCached(outDir string, content []byte) (Cached, error) {
	return newCachedWithRoot(outDir, "", content)
}

func newCachedWithRoot(outDir, writeRoot string, content []byte) (Cached, error) {
	sum := Checksum(content)
	dir, err := ensureOutDirWithRoot(outDir, writeRoot)
	if err != nil {
		return Cached{}, err
	}
	path := hostRustSystem().Join(dir, sum)
	if err := writeIfChangedUnderRoot(writeRoot, path, content); err != nil {
		return Cached{}, &EmbeddedAssetsError{
			Kind: ErrAssetWrite,
			Path: path,
			Err:  err,
		}
	}
	Backdate(path)
	return Cached{Checksum: sum, RelPath: sum}, nil
}
