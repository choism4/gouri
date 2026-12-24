// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-codegen 2.7.6, src/embedded_assets.rs.
//
// Parts with no meaning without Rust / Cargo:
//   - proc_macro2::TokenStream / quote! / ToTokens impl: replaced by EmitGo()
//     generating deterministic Go source with //go:embed paths (forward slashes,
//     sorted keys and hashes, no dates, no absolute paths).
//   - const _: &[u8] = include_bytes!(#input); dummy compiler dependency include.
//   - OUT_DIR env var requirement: outDir must be passed explicitly (no
//     fallback to process OUT_DIR).
//
// Compression decision (deferred; no dependency added to go.mod):
//   - Upstream uses brotli 9.0.0 with default BrotliEncoderParams
//     (mode=BROTLI_MODE_GENERIC, lgwin=22, lgblock=0, large_window=false,
//     use_dictionary=true) and overrides quality=2 (debug) or quality=9 (release).
//   - Because go.mod has no pure-Go brotli encoder, compression is placed behind
//     the BrotliCompressor interface. Passing Compress=true with a nil
//     Compressor returns ErrMissingBrotliCompressor rather than substituting
//     another format or writing uncompressed bytes silently.

package tauricodegen

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
)

// TargetPath is the subdirectory inside outDir where generated assets are placed.
const TargetPath = "tauri-codegen-assets"

// ErrMissingBrotliCompressor is returned when Compress is true and no
// BrotliCompressor was provided.
var ErrMissingBrotliCompressor = errors.New("asset compression requires a BrotliCompressor (no pure-Go brotli encoder in go.mod)")

// EmbeddedAssetsErrorKind identifies errors from EmbeddedAssets operations.
type EmbeddedAssetsErrorKind uint8

const (
	ErrAssetRead EmbeddedAssetsErrorKind = iota + 1
	ErrAssetWrite
	ErrHex
	ErrPrefixInvalid
	ErrInvalidImageExtension
	ErrWalkdir
	ErrOutDir
	ErrVersion
	ErrIconDecode
	ErrIsolation
	ErrACL
	ErrPlist
	ErrMissingFrontendDist
	ErrCompression
)

// EmbeddedAssetsError mirrors tauri_codegen::embedded_assets::EmbeddedAssetsError.
type EmbeddedAssetsError struct {
	Kind      EmbeddedAssetsErrorKind
	Path      string
	Prefix    string
	Extension string
	Message   string
	Err       error
}

func (e *EmbeddedAssetsError) Unwrap() error { return e.Err }

func (e *EmbeddedAssetsError) Error() string {
	switch e.Kind {
	case ErrAssetRead:
		return fmt.Sprintf("failed to read asset at %s because %v", e.Path, e.Err)
	case ErrAssetWrite:
		return fmt.Sprintf("failed to write asset from %s to Vec<u8> because %v", e.Path, e.Err)
	case ErrHex:
		return fmt.Sprintf("failed to create hex from bytes because %v", e.Err)
	case ErrPrefixInvalid:
		return fmt.Sprintf("invalid prefix %s used while including path %s", e.Prefix, e.Path)
	case ErrInvalidImageExtension:
		return fmt.Sprintf("invalid extension `%s` used for image %s, must be `ico` or `png`", e.Extension, e.Path)
	case ErrWalkdir:
		return fmt.Sprintf("failed to walk directory %s because %v", e.Path, e.Err)
	case ErrOutDir:
		return "OUT_DIR env var is not set, do you have a build script?"
	case ErrVersion:
		return fmt.Sprintf("version error: %v", e.Err)
	case ErrIconDecode, ErrIsolation, ErrACL, ErrPlist, ErrMissingFrontendDist, ErrCompression:
		if e.Message != "" {
			if e.Err != nil {
				return fmt.Sprintf("%s: %v", e.Message, e.Err)
			}
			return e.Message
		}
		if e.Err != nil {
			return e.Err.Error()
		}
		return "embedded assets error"
	default:
		if e.Err != nil {
			return e.Err.Error()
		}
		return "embedded assets error"
	}
}

// CompressionSettings mirrors brotli 9.0.0 BrotliEncoderParams as configured by
// tauri-codegen 2.7.6 src/embedded_assets.rs::compression_settings.
type CompressionSettings struct {
	Mode          string // "generic" (BROTLI_MODE_GENERIC = 0)
	Quality       int    // 2 for debug, 9 for release
	LGWin         int    // 22 (4 MiB sliding window)
	LGBlock       int    // 0 (auto)
	LargeWindow   bool   // false
	UseDictionary bool   // true
}

// CompressionSettingsForProfile returns the exact brotli 9.0.0 parameters
// chosen by tauri-codegen 2.7.6 for debug or release builds.
func CompressionSettingsForProfile(debug bool) CompressionSettings {
	q := 9
	if debug {
		q = 2
	}
	return CompressionSettings{
		Mode:          "generic",
		Quality:       q,
		LGWin:         22,
		LGBlock:       0,
		LargeWindow:   false,
		UseDictionary: true,
	}
}

// BrotliCompressor compresses asset bytes using brotli.
// Callers supply an implementation when compression is enabled; this package
// intentionally adds no external brotli dependency to go.mod.
type BrotliCompressor interface {
	Compress(src []byte, settings CompressionSettings) ([]byte, error)
}

// EmbeddedAssetEntry holds a single embedded asset mapped to its output cache file.
type EmbeddedAssetEntry struct {
	Key        tauriutils.AssetKey
	SourcePath string
	// RelPath is the forward-slash path relative to outDir (e.g. "tauri-codegen-assets/<hash>.html").
	RelPath string
	OutPath string
	// Data holds the final written bytes (post-map, and compressed if Compress was enabled).
	Data []byte
}

// EmbeddedAssetsInput accepts one or more file/directory paths.
type EmbeddedAssetsInput []string

// EmbeddedAssets holds a sorted collection of embedded assets and their CSP hashes.
// Matches tauri_codegen::embedded_assets::EmbeddedAssets.
type EmbeddedAssets struct {
	// Assets is sorted by Key.String().
	Assets     []EmbeddedAssetEntry
	CSPHashes  CspHashes
	Compressed bool
	outDir     string
}

// CspHashes holds all CSP hashes collected during asset embedding.
// Matches tauri_codegen::embedded_assets::CspHashes.
type CspHashes struct {
	// Scripts contains 'sha256-...' hashes for external .js/.mjs asset files.
	Scripts []string
	// InlineScripts maps normalized AssetKey strings to inline <script> hashes.
	InlineScripts map[string][]string
	// Styles contains 'sha256-...' hashes for style elements (e.g. isolation iframe style).
	Styles []string
}

// AddIfApplicable computes and appends a SHA-256 CSP hash for .js and .mjs files
// when script-src modification is allowed.
// Matches CspHashes::add_if_applicable.
func (c *CspHashes) AddIfApplicable(path string, disabled DisabledCSPModificationKind) error {
	ext, ok := rustExtension(path)
	if !ok || (ext != "js" && ext != "mjs") {
		return nil
	}
	if !disabled.CanModify("script-src") {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return &EmbeddedAssetsError{Kind: ErrAssetRead, Path: path, Err: err}
	}
	normalized := html2.NormalizeScriptForCSP(raw)
	sum := sha256.Sum256(normalized)
	c.Scripts = append(c.Scripts, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	return nil
}

// SortedGlobalHashes returns sorted script hashes followed by sorted style hashes,
// matching EmbeddedAssets::to_tokens.
func (c CspHashes) SortedGlobalHashes() []tauriutils.CspHash {
	scripts := append([]string(nil), c.Scripts...)
	sort.Strings(scripts)
	styles := append([]string(nil), c.Styles...)
	sort.Strings(styles)

	out := make([]tauriutils.CspHash, 0, len(scripts)+len(styles))
	for _, s := range scripts {
		out = append(out, tauriutils.CspHash{Kind: tauriutils.CspHashScript, Value: s})
	}
	for _, s := range styles {
		out = append(out, tauriutils.CspHash{Kind: tauriutils.CspHashStyle, Value: s})
	}
	return out
}

// SortedInlineScriptKeys returns sorted HTML asset keys that have inline script hashes.
func (c CspHashes) SortedInlineScriptKeys() []string {
	keys := make([]string, 0, len(c.InlineScripts))
	for k := range c.InlineScripts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// AssetOptions configures EmbeddedAssets collection and HTML processing.
// Matches tauri_codegen::embedded_assets::AssetOptions.
type AssetOptions struct {
	CSP                                  bool
	Pattern                              PatternKind
	FreezePrototype                      bool
	DangerousDisableAssetCSPModification DisabledCSPModificationKind
	IsolationSchema                      string

	// OutDir is the directory where tauri-codegen-assets/ files are written.
	// Callers must pass this explicitly; empty OutDir returns ErrOutDir.
	OutDir string
	// WriteRoot, when non-empty, confines every directory creation and file
	// write under OutDir to stay within WriteRoot without following symlinks.
	WriteRoot string
	// Compress enables brotli compression via Compressor (upstream feature `compression`).
	Compress bool
	// DebugProfile selects quality=2 (true) or quality=9 (false) for brotli.
	DebugProfile bool
	// Compressor provides the brotli encoder when Compress is true.
	Compressor BrotliCompressor
}

// NewAssetOptions creates default AssetOptions for pattern, matching AssetOptions::new.
func NewAssetOptions(pattern PatternKind) AssetOptions {
	schema := ""
	if pattern.Use == PatternIsolation {
		schema = "isolation-" + newUUIDv4()
	}
	return AssetOptions{
		CSP:                                  false,
		Pattern:                              pattern,
		FreezePrototype:                      false,
		DangerousDisableAssetCSPModification: DisabledCSPModificationFlag(false),
		IsolationSchema:                      schema,
	}
}

// WithCSP enables CSP nonce injection and script hashing on HTML files.
func (o AssetOptions) WithCSP() AssetOptions {
	o.CSP = true
	return o
}

// WithFreezePrototype toggles Object.prototype freezing.
func (o AssetOptions) WithFreezePrototype(freeze bool) AssetOptions {
	o.FreezePrototype = freeze
	return o
}

// WithDangerousDisableAssetCSPModification sets the CSP modification disable option.
func (o AssetOptions) WithDangerousDisableAssetCSPModification(v DisabledCSPModificationKind) AssetOptions {
	o.DangerousDisableAssetCSPModification = v
	return o
}

// AssetMapFunc transforms asset bytes before hashing and writing.
type AssetMapFunc func(key tauriutils.AssetKey, path string, input *[]byte, cspHashes *CspHashes) error

type rawAssetEntry struct {
	prefix string
	path   string
}

type rawEmbeddedAssets struct {
	paths     []rawAssetEntry
	cspHashes CspHashes
}

func collectRawEmbeddedAssets(input EmbeddedAssetsInput, options *AssetOptions) (rawEmbeddedAssets, error) {
	cspHashes := CspHashes{InlineScripts: make(map[string][]string)}
	var entries []rawAssetEntry

	for _, root := range input {
		info, err := os.Stat(root)
		if err != nil {
			return rawEmbeddedAssets{}, &EmbeddedAssetsError{Kind: ErrWalkdir, Path: root, Err: err}
		}
		var prefix string
		if info.IsDir() {
			prefix = root
		} else {
			var ok bool
			prefix, ok = hostRustSystem().Parent(root)
			if !ok || prefix == "" {
				return rawEmbeddedAssets{}, &EmbeddedAssetsError{
					Kind:    ErrPrefixInvalid,
					Prefix:  prefix,
					Path:    root,
					Message: "embedded file asset has no parent",
				}
			}
		}

		walked, err := walkFollowLinksContentsFirst(root)
		if err != nil {
			return rawEmbeddedAssets{}, &EmbeddedAssetsError{Kind: ErrWalkdir, Path: prefix, Err: err}
		}
		for _, p := range walked {
			if err := cspHashes.AddIfApplicable(p, options.DangerousDisableAssetCSPModification); err != nil {
				return rawEmbeddedAssets{}, err
			}
			entries = append(entries, rawAssetEntry{prefix: prefix, path: p})
		}
	}

	return rawEmbeddedAssets{paths: entries, cspHashes: cspHashes}, nil
}

// walkFollowLinksContentsFirst walks root following symlinks, collecting only
// non-directory files in deterministic sorted contents-first order, and fails
// on symlink cycles (matching walkdir::WalkDir::follow_links(true).contents_first(true)).
func walkFollowLinksContentsFirst(root string) ([]string, error) {
	var files []string
	ancestors := make(map[string]struct{})

	var visit func(p string) error
	visit = func(p string) error {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			files = append(files, p)
			return nil
		}
		realPath, err := filepath.EvalSymlinks(p)
		if err != nil {
			return err
		}
		if _, seen := ancestors[realPath]; seen {
			return fmt.Errorf("symlink loop detected at %s", p)
		}
		ancestors[realPath] = struct{}{}
		defer delete(ancestors, realPath)

		dirEntries, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		// Sort by entry name for identical walk order across filesystems/OSes.
		sort.Slice(dirEntries, func(i, j int) bool {
			return dirEntries[i].Name() < dirEntries[j].Name()
		})
		sys := hostRustSystem()
		for _, de := range dirEntries {
			child := sys.Join(p, de.Name())
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}

	if err := visit(root); err != nil {
		return nil, err
	}
	return files, nil
}

// NewEmbeddedAssets collects, hashes, maps, and writes assets from input into
// <outDir>/tauri-codegen-assets/, returning a deterministically sorted EmbeddedAssets.
// Matches EmbeddedAssets::new.
func NewEmbeddedAssets(input EmbeddedAssetsInput, options *AssetOptions, mapFn AssetMapFunc) (*EmbeddedAssets, error) {
	if options == nil {
		def := NewAssetOptions(PatternKind{Use: PatternBrownfield})
		options = &def
	}
	if options.Compress && options.Compressor == nil {
		return nil, &EmbeddedAssetsError{
			Kind:    ErrCompression,
			Message: ErrMissingBrotliCompressor.Error(),
			Err:     ErrMissingBrotliCompressor,
		}
	}

	raw, err := collectRawEmbeddedAssets(input, options)
	if err != nil {
		return nil, err
	}

	assetMap := make(map[string]EmbeddedAssetEntry, len(raw.paths))
	for _, item := range raw.paths {
		entry, err := compressFile(item.prefix, item.path, mapFn, &raw.cspHashes, options)
		if err != nil {
			return nil, err
		}
		assetMap[entry.Key.String()] = entry
	}

	keys := make([]string, 0, len(assetMap))
	for k := range assetMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	sorted := make([]EmbeddedAssetEntry, 0, len(keys))
	for _, k := range keys {
		sorted = append(sorted, assetMap[k])
	}

	return &EmbeddedAssets{
		Assets:     sorted,
		CSPHashes:  raw.cspHashes,
		Compressed: options.Compress,
		outDir:     options.OutDir,
	}, nil
}

func compressFile(
	prefix string,
	path string,
	mapFn AssetMapFunc,
	cspHashes *CspHashes,
	options *AssetOptions,
) (EmbeddedAssetEntry, error) {
	input, err := os.ReadFile(path)
	if err != nil {
		return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrAssetRead, Path: path, Err: err}
	}

	sys := hostRustSystem()
	rel, ok := sys.StripPrefix(path, prefix)
	if !ok {
		return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrPrefixInvalid, Prefix: prefix, Path: path}
	}
	if sys == rustpath.Windows {
		rel = strings.ReplaceAll(rel, `\`, "/")
	}
	// Convert to forward slashes before creating AssetKey so macOS, Windows,
	// and Linux produce identical keys for the same input tree.
	key := tauriutils.NewAssetKey(rel)

	if mapFn != nil {
		if err := mapFn(key, path, &input, cspHashes); err != nil {
			return EmbeddedAssetEntry{}, err
		}
	}

	baseOutDir, err := ensureOutDirWithRoot(options.OutDir, options.WriteRoot)
	if err != nil {
		return EmbeddedAssetEntry{}, err
	}
	outDir := sys.Join(baseOutDir, TargetPath)
	if err := ensureWithinRoot(options.WriteRoot, outDir); err != nil {
		return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: outDir, Err: err}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrOutDir, Err: err}
	}

	// Use a fixed safe alphabet (64 lowercase hex BLAKE3 chars) for cache
	// filenames so spaces, Unicode, or `%` in original filenames can never
	// split or break //go:embed directives. Original keys stay quoted data.
	sum := Checksum(input)
	fileName := sum
	outPath := sys.Join(outDir, fileName)
	relPath := TargetPath + "/" + fileName

	if err := ensureWritableFileUnderRoot(options.WriteRoot, outPath); err != nil {
		return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: outPath, Err: err}
	}

	var finalBytes []byte
	if _, statErr := os.Stat(outPath); errors.Is(statErr, fs.ErrNotExist) {
		if options.Compress {
			settings := CompressionSettingsForProfile(options.DebugProfile)
			finalBytes, err = options.Compressor.Compress(input, settings)
			if err != nil {
				return EmbeddedAssetEntry{}, &EmbeddedAssetsError{
					Kind:    ErrAssetWrite,
					Path:    path,
					Message: fmt.Sprintf("failed to compress asset %s", path),
					Err:     err,
				}
			}
		} else {
			finalBytes = input
		}
		if err := os.WriteFile(outPath, finalBytes, 0o644); err != nil {
			return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: outPath, Err: err}
		}
		Backdate(outPath)
	} else {
		finalBytes, err = os.ReadFile(outPath)
		if err != nil {
			return EmbeddedAssetEntry{}, &EmbeddedAssetsError{Kind: ErrAssetRead, Path: outPath, Err: err}
		}
	}

	return EmbeddedAssetEntry{
		Key:        key,
		SourcePath: path,
		RelPath:    relPath,
		OutPath:    outPath,
		Data:       finalBytes,
	}, nil
}

func ensureOutDirWithRoot(outDir, writeRoot string) (string, error) {
	if outDir == "" {
		return "", &EmbeddedAssetsError{Kind: ErrOutDir}
	}
	if err := ensureWithinRoot(writeRoot, outDir); err != nil {
		return "", &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: outDir, Err: err}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", &EmbeddedAssetsError{Kind: ErrOutDir, Err: err}
	}
	abs, err := filepath.Abs(outDir)
	if err != nil {
		return "", &EmbeddedAssetsError{Kind: ErrOutDir, Err: err}
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", &EmbeddedAssetsError{Kind: ErrOutDir, Err: err}
	}
	if err := ensureWithinRoot(writeRoot, real); err != nil {
		return "", &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: real, Err: err}
	}
	return real, nil
}

// rustExtension delegates to rustpath.System.Extension.
func rustExtension(path string) (string, bool) {
	return hostRustSystem().Extension(path)
}

// newUUIDv4 generates an RFC 4122 version 4 UUID string using crypto/rand.
func newUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%12x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// EmitGo returns deterministic Go code constructing a *tauriutils.EmbeddedAssets
// backed by //go:embed relative forward-slash paths (no absolute paths, no dates).
// Assets stay uncompressed in generated output (compression decision deferred);
// calling EmitGo on Compressed assets returns an error unless EmitGoWithDecompressor
// is used.
func (a *EmbeddedAssets) EmitGo(pkgName, varName string) []byte {
	src, err := a.EmitGoChecked(pkgName, varName, "")
	if err != nil {
		panic(err)
	}
	return src
}

// EmitGoChecked validates pkgName and varName as Go identifiers and refuses to
// emit a nil decompressor for compressed assets.
func (a *EmbeddedAssets) EmitGoChecked(pkgName, varName, decompressorExpr string) ([]byte, error) {
	if !token.IsIdentifier(pkgName) {
		return nil, fmt.Errorf("invalid Go package identifier %q", pkgName)
	}
	if !token.IsIdentifier(varName) {
		return nil, fmt.Errorf("invalid Go variable identifier %q", varName)
	}
	if a.Compressed && decompressorExpr == "" {
		return nil, fmt.Errorf("compressed EmbeddedAssets requires a decompressor expression (assets stay uncompressed for now)")
	}
	var b strings.Builder
	b.WriteString("// Code generated by tauricodegen; DO NOT EDIT.\n\n")
	b.WriteString("package ")
	b.WriteString(pkgName)
	b.WriteString("\n\nimport (\n\t\"embed\"\n\n\t\"github.com/choism4/gouri/internal/port/tauriutils\"\n)\n\n")

	if len(a.Assets) > 0 {
		b.WriteString("//go:embed")
		for _, entry := range a.Assets {
			b.WriteByte(' ')
			b.WriteString(entry.RelPath)
		}
		b.WriteByte('\n')
		b.WriteString("var ")
		b.WriteString(varName)
		b.WriteString("FS embed.FS\n\n")
	}

	b.WriteString("func mustRead")
	b.WriteString(varName)
	b.WriteString("(fsys embed.FS, name string) []byte {\n\tdata, err := fsys.ReadFile(name)\n\tif err != nil {\n\t\tpanic(err)\n\t}\n\treturn data\n}\n\n")

	b.WriteString("func load")
	b.WriteString(varName)
	b.WriteString("() *tauriutils.EmbeddedAssets {\n")
	b.WriteString("\tassets := map[string][]byte{\n")
	for _, entry := range a.Assets {
		fmt.Fprintf(&b, "\t\t%s: mustRead%s(%sFS, %s),\n",
			strconv.Quote(entry.Key.String()),
			varName,
			varName,
			strconv.Quote(entry.RelPath),
		)
	}
	b.WriteString("\t}\n")

	globalHashes := a.CSPHashes.SortedGlobalHashes()
	b.WriteString("\tglobalHashes := []tauriutils.CspHash{\n")
	for _, h := range globalHashes {
		kindName := "tauriutils.CspHashScript"
		if h.Kind == tauriutils.CspHashStyle {
			kindName = "tauriutils.CspHashStyle"
		}
		fmt.Fprintf(&b, "\t\t{Kind: %s, Value: %s},\n", kindName, strconv.Quote(h.Value))
	}
	b.WriteString("\t}\n")

	inlineKeys := a.CSPHashes.SortedInlineScriptKeys()
	b.WriteString("\thtmlHashes := map[string][]tauriutils.CspHash{\n")
	for _, k := range inlineKeys {
		hashes := a.CSPHashes.InlineScripts[k]
		if len(hashes) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\t\t%s: {\n", strconv.Quote(k))
		for _, h := range hashes {
			fmt.Fprintf(&b, "\t\t\t{Kind: tauriutils.CspHashScript, Value: %s},\n", strconv.Quote(h))
		}
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t}\n")

	if a.Compressed {
		fmt.Fprintf(&b, "\treturn tauriutils.NewCompressedEmbeddedAssets(assets, globalHashes, htmlHashes, %s)\n", decompressorExpr)
	} else {
		b.WriteString("\treturn tauriutils.NewEmbeddedAssets(assets, globalHashes, htmlHashes)\n")
	}
	b.WriteString("}\n")
	return []byte(b.String()), nil
}
