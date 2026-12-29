// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-codegen 2.7.6, src/context.rs.
//
// Config boundary:
//   - The configuration types live in PR 191 (choism4/port-tauriutils-config,
//     under review). This file defines the minimal Config interface containing
//     only the fields context_codegen reads, plus compatible value types
//     (FrontendDist, PatternKind, DisabledCSPModificationKind).
//
// Departures per port/ARCHITECTURE.md (Panics rule):
//   - Missing frontendDist directory, missing isolation directory, missing
//     __TAURI_ISOLATION_HOOK__, invalid Info.plist, invalid ACL/capabilities
//     JSON, and ACL resolution errors return *EmbeddedAssetsError instead of
//     panicking.
//
// Parts with no meaning without Rust / Cargo:
//   - proc_macro2::TokenStream / quote! / ToTokens / map_lit / str_lit:
//     replaced by structured GeneratedContext + deterministic Go source output.
//   - ContextData.assets (Option<syn::Expr>): replaced by SkipAssets boolean.
//   - env!("CARGO_PKG_*"): replaced by explicit PackageInfo in ContextData.
//   - std::thread::Builder 8 MiB stack + exit(101) wrapper (tauri#14457): Go
//     goroutine stacks grow dynamically.
//   - tauri::embed_plist::embed_info_plist!(#plist): on macOS dev non-test
//     builds we still merge and cache the sorted Info.plist XML bytes, while
//     Mach-O section embedding belongs to the linker outside this package.
//   - runtime_authority!(#acl_tokens, #resolved): serialized deterministically
//     as sorted ACL manifest and resolved ACL data.
//   - context.with_config_parent(#config_parent): stored on GeneratedContext.ConfigParent
//     in dev mode, but omitted from deterministic GoSource so generated code
//     contains no absolute paths.

package tauricodegen

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
)

// Config is the minimal subset of tauri_utils::config::Config read by
// tauri-codegen 2.7.6 src/context.rs.
// (The full config types are in PR 191, choism4/port-tauriutils-config.)
type Config interface {
	// ProductName returns config.product_name.
	ProductName() (string, bool)
	// Version returns config.version.
	Version() (string, bool)
	// BuildDevURL returns config.build.dev_url.
	BuildDevURL() (string, bool)
	// BuildFrontendDist returns config.build.frontend_dist.
	BuildFrontendDist() (*FrontendDist, bool)
	// AppCSP returns config.app.security.csp.
	AppCSP() (string, bool)
	// AppDevCSP returns config.app.security.dev_csp.
	AppDevCSP() (string, bool)
	// AppSecurityPattern returns config.app.security.pattern.
	AppSecurityPattern() PatternKind
	// AppFreezePrototype returns config.app.security.freeze_prototype.
	AppFreezePrototype() bool
	// AppDangerousDisableAssetCSPModification returns config.app.security.dangerous_disable_asset_csp_modification.
	AppDangerousDisableAssetCSPModification() DisabledCSPModificationKind
	// AppWithGlobalTauri returns config.app.with_global_tauri.
	AppWithGlobalTauri() bool
	// AppTrayIconPath returns config.app.tray_icon.icon_path when tray_icon is configured.
	AppTrayIconPath() (string, bool)
	// BundleIcons returns config.bundle.icon.
	BundleIcons() []string
	// MacOSBundleName returns config.bundle.macos.bundle_name.
	MacOSBundleName() (string, bool)
	// MacOSBundleVersion returns config.bundle.macos.bundle_version.
	MacOSBundleVersion() (string, bool)
	// ConfiguredCapabilities returns config.app.security.capabilities if present.
	ConfiguredCapabilities() []acl.CapabilityEntry
}

// FrontendDistKind identifies the variant of tauri_utils::config::FrontendDist.
type FrontendDistKind uint8

const (
	FrontendDistURL FrontendDistKind = iota
	FrontendDistDirectory
	FrontendDistFiles
)

// FrontendDist mirrors tauri_utils::config::FrontendDist.
type FrontendDist struct {
	Kind      FrontendDistKind
	URL       string
	Directory string
	Files     []string
}

// PatternUse identifies the variant of tauri_utils::config::PatternKind.
type PatternUse uint8

const (
	PatternBrownfield PatternUse = iota
	PatternIsolation
)

// PatternKind mirrors tauri_utils::config::PatternKind.
type PatternKind struct {
	Use PatternUse
	Dir string // set when Use == PatternIsolation
}

// DisabledCSPModificationKind mirrors tauri_utils::config::DisabledCspModificationKind.
type DisabledCSPModificationKind struct {
	IsList bool
	Flag   bool
	List   []string
}

// DisabledCSPModificationFlag constructs DisabledCspModificationKind::Flag(v).
func DisabledCSPModificationFlag(v bool) DisabledCSPModificationKind {
	return DisabledCSPModificationKind{Flag: v}
}

// DisabledCSPModificationList constructs DisabledCspModificationKind::List(directives).
func DisabledCSPModificationList(directives ...string) DisabledCSPModificationKind {
	return DisabledCSPModificationKind{IsList: true, List: directives}
}

// CanModify mirrors DisabledCspModificationKind::can_modify.
func (d DisabledCSPModificationKind) CanModify(directive string) bool {
	if d.IsList {
		for _, item := range d.List {
			if item == directive {
				return false
			}
		}
		return true
	}
	return !d.Flag
}

// PackageInfo mirrors tauri_utils::PackageInfo.
type PackageInfo struct {
	Name        string
	Version     string
	Authors     string
	Description string
	CrateName   string
}

// ContextData holds the inputs to GenerateContext, mirroring tauri_codegen::ContextData.
type ContextData struct {
	Dev          bool
	Config       Config
	ConfigParent string
	OutDir       string
	// WriteRoot, when non-empty, confines every directory creation and file
	// write under OutDir to stay within WriteRoot without following symlinks.
	WriteRoot string
	Package   PackageInfo
	// Target defaults to TAURI_ENV_TARGET_TRIPLE or the current OS.
	Target acl.Target
	// Capabilities lists additional capability file paths.
	Capabilities []string
	// SkipAssets replaces Rust's Option<syn::Expr> custom assets expression.
	SkipAssets bool
	// Test skips macOS dev Info.plist generation (matching ContextData.test).
	Test bool

	// GoPackageName sets the package declaration in GeneratedContext.GoSource.
	// Defaults to "main".
	GoPackageName string
	// EnableIsolation mirrors Cargo feature `isolation`.
	EnableIsolation bool
	// Compress enables brotli asset compression via Compressor (upstream feature `compression`).
	Compress bool
	// Compressor supplies the brotli encoder when Compress is true.
	Compressor BrotliCompressor
	// IsolationSchemaOverride and IsolationKeyOverride let deterministic tests
	// pin values that otherwise use crypto/rand UUID v4.
	IsolationSchemaOverride string
	IsolationKeyOverride    string
	// ACLOptions supplies glob/urlpattern compilers for ACL resolution.
	ACLOptions acl.ResolveOptions
	// TOMLParser parses TOML capability files passed via Capabilities.
	TOMLParser acl.TOMLParser
}

// IsolationContext holds the generated isolation pattern data.
type IsolationContext struct {
	Assets *EmbeddedAssets
	Schema string
	Key    string
	// CryptoKeysNote records that AES-256-GCM keys are generated at runtime,
	// matching upstream ::tauri::utils::pattern::isolation::Keys::new().
	CryptoKeysNote string
}

// GeneratedContext contains all build-time outputs from GenerateContext.
type GeneratedContext struct {
	Target acl.Target
	Assets *EmbeddedAssets

	DefaultWindowIconFromResource bool
	DefaultWindowIcon             *CachedIcon
	AppIcon                       *CachedIcon
	TrayIcon                      *CachedIcon

	PackageInfo PackageInfo
	Pattern     PatternUse
	Isolation   *IsolationContext

	InfoPlist *Cached

	ACLManifests map[string]acl.Manifest
	ResolvedACL  *acl.Resolved

	GlobalAPIScripts []string
	HasGlobalScripts bool

	// ConfigParent is set in dev mode only (never emitted as an absolute path in GoSource).
	ConfigParent string

	// GoSource holds deterministic generated Go source using //go:embed with
	// forward slashes, sorted keys/hashes, no dates, and no absolute paths.
	GoSource []byte
}

func injectScriptHashes(doc *html.Node, key tauriutils.AssetKey, cspHashes *CspHashes) {
	if cspHashes.InlineScripts == nil {
		cspHashes.InlineScripts = make(map[string][]string)
	}
	var scripts []string
	for _, txt := range html2.SelectScriptTextsNotEmpty(doc) {
		normalized := html2.NormalizeScriptForCSP([]byte(txt))
		sum := sha256.Sum256(normalized)
		scripts = append(scripts, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	if len(scripts) > 0 {
		cspHashes.InlineScripts[key.String()] = append(cspHashes.InlineScripts[key.String()], scripts...)
	}
}

func mapCoreAssets(options *AssetOptions) AssetMapFunc {
	csp := options.CSP
	disabled := options.DangerousDisableAssetCSPModification
	return func(key tauriutils.AssetKey, path string, input *[]byte, cspHashes *CspHashes) error {
		ext, ok := rustExtension(path)
		if ok && ext == "html" && csp {
			doc, err := html2.ParseDoc(html2.FromUTF8Lossy(*input))
			if err != nil {
				return &EmbeddedAssetsError{Kind: ErrAssetRead, Path: path, Err: err}
			}
			html2.InjectNonceToken(doc, disabled.CanModify("script-src"), disabled.CanModify("style-src"))
			if disabled.CanModify("script-src") {
				injectScriptHashes(doc, key, cspHashes)
			}
			*input = html2.SerializeDoc(doc)
		}
		return nil
	}
}

func mapIsolation(dir string) AssetMapFunc {
	sum := sha256.Sum256([]byte(html2.IsolationIframeStyle))
	iframeStyleHash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"

	return func(key tauriutils.AssetKey, path string, input *[]byte, cspHashes *CspHashes) error {
		ext, ok := rustExtension(path)
		if ok && ext == "html" {
			doc, err := html2.ParseDoc(html2.FromUTF8Lossy(*input))
			if err != nil {
				return &EmbeddedAssetsError{Kind: ErrIsolation, Path: path, Err: err}
			}
			html2.InjectCodegenIsolationScript(doc)
			if err := html2.InlineIsolation(doc, dir, hostRustSystem()); err != nil {
				return &EmbeddedAssetsError{Kind: ErrIsolation, Path: path, Err: err}
			}
			html2.InjectNonceToken(doc, true, true)
			injectScriptHashes(doc, key, cspHashes)
			cspHashes.Styles = append(cspHashes.Styles, iframeStyleHash)
			*input = html2.SerializeDoc(doc)
		}
		return nil
	}
}

// IsolationAssets builds the same iframe for generated contexts and CLI builds.
func IsolationAssets(dir string, options *AssetOptions) (*EmbeddedAssets, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, &EmbeddedAssetsError{
			Kind:    ErrIsolation,
			Path:    dir,
			Message: fmt.Sprintf("The isolation application path is set to `%q` but it does not exist", dir),
			Err:     err,
		}
	}

	setsIsolationHook := false
	isoMap := mapIsolation(dir)
	isoAssets, err := NewEmbeddedAssets(EmbeddedAssetsInput{dir}, options, func(k tauriutils.AssetKey, p string, input *[]byte, cspHashes *CspHashes) error {
		// Check before modifying HTML (matching upstream src/context.rs:344-349).
		if strings.Contains(string(*input), "__TAURI_ISOLATION_HOOK__") {
			setsIsolationHook = true
		}
		return isoMap(k, p, input, cspHashes)
	})
	if err != nil {
		return nil, err
	}
	if !setsIsolationHook {
		return nil, &EmbeddedAssetsError{
			Kind:    ErrIsolation,
			Message: "The isolation application does not contain a file setting the `window.__TAURI_ISOLATION_HOOK__` value.",
		}
	}
	return isoAssets, nil
}

// GenerateContext mirrors tauri_codegen::context_codegen.
func GenerateContext(data ContextData) (*GeneratedContext, error) {
	if data.Config == nil {
		return nil, &EmbeddedAssetsError{Kind: ErrMissingFrontendDist, Message: "config is nil"}
	}
	target := data.Target
	if target == "" {
		if triple, ok := os.LookupEnv("TAURI_ENV_TARGET_TRIPLE"); ok {
			target = acl.TargetFromTriple(triple)
		} else {
			target = currentTarget()
		}
	}
	pkgName := data.GoPackageName
	if pkgName == "" {
		pkgName = "main"
	}
	if !token.IsIdentifier(pkgName) {
		return nil, &EmbeddedAssetsError{Kind: ErrAssetWrite, Message: fmt.Sprintf("invalid Go package identifier %q", pkgName)}
	}
	sys := hostRustSystem()

	options := NewAssetOptions(data.Config.AppSecurityPattern()).
		WithFreezePrototype(data.Config.AppFreezePrototype()).
		WithDangerousDisableAssetCSPModification(data.Config.AppDangerousDisableAssetCSPModification())
	options.OutDir = data.OutDir
	options.WriteRoot = data.WriteRoot
	options.Compress = data.Compress
	options.DebugProfile = data.Dev
	options.Compressor = data.Compressor
	if data.IsolationSchemaOverride != "" {
		options.IsolationSchema = data.IsolationSchemaOverride
	}

	var hasCSP bool
	if data.Dev {
		if _, ok := data.Config.AppDevCSP(); ok {
			hasCSP = true
		} else if _, ok := data.Config.AppCSP(); ok {
			hasCSP = true
		}
	} else {
		_, hasCSP = data.Config.AppCSP()
	}
	if hasCSP {
		options = options.WithCSP()
	}

	if data.Compress {
		return nil, &EmbeddedAssetsError{
			Kind:    ErrCompression,
			Message: "compressed asset codegen is disabled for now (assets stay uncompressed; no pure-Go brotli encoder in go.mod)",
		}
	}
	var embedded *EmbeddedAssets
	_, hasDevURL := data.Config.BuildDevURL()
	if data.SkipAssets || (data.Dev && hasDevURL) {
		embedded = &EmbeddedAssets{CSPHashes: CspHashes{InlineScripts: make(map[string][]string)}}
	} else if dist, ok := data.Config.BuildFrontendDist(); ok && dist != nil {
		switch dist.Kind {
		case FrontendDistURL:
			embedded = &EmbeddedAssets{CSPHashes: CspHashes{InlineScripts: make(map[string][]string)}}
		case FrontendDistDirectory:
			assetsPath := sys.Join(data.ConfigParent, dist.Directory)
			if _, err := os.Stat(assetsPath); err != nil {
				return nil, &EmbeddedAssetsError{
					Kind:    ErrMissingFrontendDist,
					Path:    assetsPath,
					Message: fmt.Sprintf("The `frontendDist` configuration is set to `%q` but this path doesn't exist", dist.Directory),
					Err:     err,
				}
			}
			var err error
			embedded, err = NewEmbeddedAssets(EmbeddedAssetsInput{assetsPath}, &options, mapCoreAssets(&options))
			if err != nil {
				return nil, err
			}
		case FrontendDistFiles:
			files := make(EmbeddedAssetsInput, len(dist.Files))
			for i, f := range dist.Files {
				files[i] = sys.Join(data.ConfigParent, f)
			}
			var err error
			embedded, err = NewEmbeddedAssets(files, &options, mapCoreAssets(&options))
			if err != nil {
				return nil, err
			}
		default:
			return nil, &EmbeddedAssetsError{Kind: ErrMissingFrontendDist, Message: "unsupported frontendDist variant"}
		}
	} else {
		embedded = &EmbeddedAssets{CSPHashes: CspHashes{InlineScripts: make(map[string][]string)}}
	}

	outDir, err := ensureOutDirWithRoot(data.OutDir, data.WriteRoot)
	if err != nil {
		return nil, err
	}

	out := &GeneratedContext{
		Target: target,
		Assets: embedded,
	}

	if target == acl.TargetWindows {
		out.DefaultWindowIconFromResource = true
	} else {
		iconPath := findIcon(data.Config, data.ConfigParent, func(s string) bool {
			return strings.HasSuffix(s, ".png")
		}, "icons/icon.png")
		icon, err := newCachedIconWithRoot(outDir, data.WriteRoot, iconPath)
		if err != nil {
			return nil, err
		}
		out.DefaultWindowIcon = &icon
	}

	if target == acl.TargetMacOS && data.Dev {
		iconPath := findIcon(data.Config, data.ConfigParent, func(s string) bool {
			return strings.HasSuffix(s, ".icns")
		}, "icons/icon.png")
		if _, err := os.Stat(iconPath); err != nil {
			iconPath = findIcon(data.Config, data.ConfigParent, func(s string) bool {
				return strings.HasSuffix(s, ".png")
			}, "icons/icon.png")
		}
		icon, err := newRawCachedIconWithRoot(outDir, data.WriteRoot, iconPath)
		if err != nil {
			return nil, err
		}
		out.AppIcon = &icon
	}

	pkg := data.Package
	if name, ok := data.Config.ProductName(); ok {
		pkg.Name = name
	}
	if ver, ok := data.Config.Version(); ok {
		if err := validateSemVer(ver); err != nil {
			return nil, &EmbeddedAssetsError{Kind: ErrVersion, Err: err}
		}
		pkg.Version = ver
	}
	out.PackageInfo = pkg

	if target.IsDesktop() {
		if trayPath, ok := data.Config.AppTrayIconPath(); ok {
			icon, err := newCachedIconWithRoot(outDir, data.WriteRoot, sys.Join(data.ConfigParent, trayPath))
			if err != nil {
				return nil, err
			}
			out.TrayIcon = &icon
		}
	}

	if target == acl.TargetMacOS && data.Dev && !data.Test {
		plistBytes, err := buildDevInfoPlist(data.Config, data.ConfigParent)
		if err != nil {
			return nil, err
		}
		cached, err := newCachedWithRoot(outDir, data.WriteRoot, plistBytes)
		if err != nil {
			return nil, err
		}
		out.InfoPlist = &cached
	}

	pattern := options.Pattern
	if pattern.Use == PatternIsolation && !data.EnableIsolation {
		out.Pattern = PatternBrownfield
	} else if pattern.Use == PatternIsolation {
		dir := sys.Join(data.ConfigParent, pattern.Dir)
		key := data.IsolationKeyOverride
		if key == "" {
			key = newUUIDv4()
		}
		isoAssets, err := IsolationAssets(dir, &options)
		if err != nil {
			return nil, err
		}
		out.Pattern = PatternIsolation
		out.Isolation = &IsolationContext{
			Assets:         isoAssets,
			Schema:         options.IsolationSchema,
			Key:            key,
			CryptoKeysNote: "generated at runtime with crypto/rand AES-256-GCM",
		}
	} else {
		out.Pattern = PatternBrownfield
	}

	aclManifests := make(map[string]acl.Manifest)
	aclFilePath := sys.Join(outDir, acl.ACLManifestsFileName)
	if rawACL, err := os.ReadFile(aclFilePath); err == nil {
		if _, err := serdejson.Parse(rawACL); err != nil {
			return nil, &EmbeddedAssetsError{Kind: ErrACL, Path: aclFilePath, Message: "failed to parse plugin manifest map", Err: err}
		}
		if err := json.Unmarshal(rawACL, &aclManifests); err != nil {
			return nil, &EmbeddedAssetsError{Kind: ErrACL, Path: aclFilePath, Message: "failed to parse plugin manifest map", Err: err}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, &EmbeddedAssetsError{Kind: ErrACL, Path: aclFilePath, Message: "failed to read plugin manifest map", Err: err}
	}

	capsFromFiles := make(map[string]acl.Capability)
	capsFilePath := sys.Join(outDir, acl.CapabilitiesFileName)
	if rawCaps, err := os.ReadFile(capsFilePath); err == nil {
		if _, err := serdejson.Parse(rawCaps); err != nil {
			return nil, &EmbeddedAssetsError{Kind: ErrACL, Path: capsFilePath, Message: "failed to parse capabilities", Err: err}
		}
		if err := json.Unmarshal(rawCaps, &capsFromFiles); err != nil {
			return nil, &EmbeddedAssetsError{Kind: ErrACL, Path: capsFilePath, Message: "failed to parse capabilities", Err: err}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, &EmbeddedAssetsError{Kind: ErrACL, Path: capsFilePath, Message: "failed to read capabilities", Err: err}
	}

	caps, err := acl.GetCapabilities(data.Config.ConfiguredCapabilities(), capsFromFiles, data.Capabilities, data.TOMLParser)
	if err != nil {
		return nil, &EmbeddedAssetsError{Kind: ErrACL, Message: "failed to get capabilities", Err: err}
	}
	resolved, err := acl.ResolveWithOptions(aclManifests, caps, target, 0, data.ACLOptions)
	if err != nil {
		return nil, &EmbeddedAssetsError{Kind: ErrACL, Message: "failed to resolve ACL", Err: err}
	}
	out.ACLManifests = aclManifests
	out.ResolvedACL = resolved

	if data.Config.AppWithGlobalTauri() {
		scripts, has, err := readGlobalAPIScripts(outDir)
		if err != nil {
			return nil, err
		}
		out.GlobalAPIScripts = scripts
		out.HasGlobalScripts = has
	}

	if data.Dev {
		out.ConfigParent = data.ConfigParent
	}

	out.GoSource = renderGeneratedContextGo(pkgName, out)
	return out, nil
}

// WriteGeneratedContext writes ctx.GoSource to outFile only if changed.
func WriteGeneratedContext(ctx *GeneratedContext, outFile string) error {
	if err := os.MkdirAll(filepath.Dir(outFile), 0o755); err != nil {
		return &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: outFile, Err: err}
	}
	if err := writeIfChangedUnderRoot("", outFile, ctx.GoSource); err != nil {
		return &EmbeddedAssetsError{Kind: ErrAssetWrite, Path: outFile, Err: err}
	}
	return nil
}

func findIcon(cfg Config, configParent string, predicate func(string) bool, defaultIcon string) string {
	chosen := defaultIcon
	for _, icon := range cfg.BundleIcons() {
		if predicate(icon) {
			chosen = icon
			break
		}
	}
	return hostRustSystem().Join(configParent, chosen)
}

func currentTarget() acl.Target {
	switch runtime.GOOS {
	case "darwin":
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

// globalAPIScriptFileListPath matches tauri_utils::plugin::GLOBAL_API_SCRIPT_FILE_LIST_PATH.
const globalAPIScriptFileListPath = "__global-api-script.js"

func readGlobalAPIScripts(outDir string) ([]string, bool, error) {
	p := hostRustSystem().Join(outDir, globalAPIScriptFileListPath)
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, &EmbeddedAssetsError{Kind: ErrAssetRead, Path: p, Message: "failed to read plugin global API script paths", Err: err}
	}
	if _, err := serdejson.Parse(raw); err != nil {
		return nil, false, &EmbeddedAssetsError{Kind: ErrAssetRead, Path: p, Message: "failed to parse plugin global API script paths", Err: err}
	}
	var paths []string
	if err := json.Unmarshal(raw, &paths); err != nil {
		return nil, false, &EmbeddedAssetsError{Kind: ErrAssetRead, Path: p, Message: "failed to parse plugin global API script paths", Err: err}
	}
	scripts := make([]string, 0, len(paths))
	for _, sp := range paths {
		content, err := os.ReadFile(sp)
		if err != nil {
			return nil, false, &EmbeddedAssetsError{Kind: ErrAssetRead, Path: sp, Message: fmt.Sprintf("failed to read plugin global API script %s", sp), Err: err}
		}
		scripts = append(scripts, string(content))
	}
	return scripts, true, nil
}

// validateSemVer validates SemVer 2.0.0 matching semver::Version::from_str.
func validateSemVer(s string) error {
	if s == "" {
		return errors.New("unexpected end of input while parsing major version number")
	}
	core := s
	if plus := strings.IndexByte(core, '+'); plus >= 0 {
		build := core[plus+1:]
		core = core[:plus]
		if err := validateBuildMeta(build); err != nil {
			return err
		}
	}
	if dash := strings.IndexByte(core, '-'); dash >= 0 {
		pre := core[dash+1:]
		core = core[:dash]
		if err := validatePrerelease(pre); err != nil {
			return err
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return fmt.Errorf("invalid semver %q: expected MAJOR.MINOR.PATCH", s)
	}
	for _, part := range parts {
		if err := validateNumericNoLeadingZero(part); err != nil {
			return fmt.Errorf("invalid semver %q: %w", s, err)
		}
	}
	return nil
}

func validateNumericNoLeadingZero(s string) error {
	if s == "" {
		return errors.New("empty numeric identifier")
	}
	if len(s) > 1 && s[0] == '0' {
		return errors.New("leading zero in numeric identifier")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return fmt.Errorf("unexpected character %q", s[i])
		}
	}
	return nil
}

func validatePrerelease(s string) error {
	if s == "" {
		return errors.New("empty prerelease identifier")
	}
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return errors.New("empty prerelease segment")
		}
		allDigits := true
		for i := 0; i < len(id); i++ {
			c := id[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-') {
				return fmt.Errorf("invalid character %q in prerelease", c)
			}
			if c < '0' || c > '9' {
				allDigits = false
			}
		}
		if allDigits && len(id) > 1 && id[0] == '0' {
			return errors.New("leading zero in numeric prerelease identifier")
		}
	}
	return nil
}

func validateBuildMeta(s string) error {
	if s == "" {
		return errors.New("empty build metadata")
	}
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return errors.New("empty build metadata segment")
		}
		for i := 0; i < len(id); i++ {
			c := id[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-') {
				return fmt.Errorf("invalid character %q in build metadata", c)
			}
		}
	}
	return nil
}

// buildDevInfoPlist merges Info.plist (if present) with bundle name and version
// fields and emits deterministic sorted-key Apple XML plist bytes.
func buildDevInfoPlist(cfg Config, configParent string) ([]byte, error) {
	infoPath := hostRustSystem().Join(configParent, "Info.plist")
	dict := make(map[string]plistValue)
	if raw, err := os.ReadFile(infoPath); err == nil {
		parsed, err := parseXMLPlistDict(raw)
		if err != nil {
			return nil, &EmbeddedAssetsError{
				Kind:    ErrPlist,
				Path:    infoPath,
				Message: fmt.Sprintf("failed to read plist %s", infoPath),
				Err:     err,
			}
		}
		dict = parsed
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, &EmbeddedAssetsError{
			Kind:    ErrPlist,
			Path:    infoPath,
			Message: fmt.Sprintf("failed to read plist %s", infoPath),
			Err:     err,
		}
	}

	if name, ok := cfg.MacOSBundleName(); ok {
		dict["CFBundleName"] = plistValue{kind: "string", text: name}
	} else if name, ok := cfg.ProductName(); ok {
		dict["CFBundleName"] = plistValue{kind: "string", text: name}
	}

	if ver, ok := cfg.Version(); ok {
		dict["CFBundleShortVersionString"] = plistValue{kind: "string", text: ver}
		if bv, hasBV := cfg.MacOSBundleVersion(); hasBV {
			dict["CFBundleVersion"] = plistValue{kind: "string", text: bv}
		} else {
			dict["CFBundleVersion"] = plistValue{kind: "string", text: ver}
		}
	}

	return marshalXMLPlistDict(dict), nil
}

type plistValue struct {
	kind string // "string", "integer", "real", "true", "false", "raw"
	text string
}

func parseXMLPlistDict(raw []byte) (map[string]plistValue, error) {
	dec := xml.NewDecoder(strings.NewReader(string(raw)))
	out := make(map[string]plistValue)
	depth := 0
	var curKey string
	hasKey := false
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "dict" {
				depth++
				continue
			}
			if depth != 1 {
				continue
			}
			if t.Name.Local == "key" {
				var s string
				if err := dec.DecodeElement(&s, &t); err != nil {
					return nil, err
				}
				curKey = s
				hasKey = true
			} else if hasKey {
				switch t.Name.Local {
				case "string", "integer", "real":
					var s string
					if err := dec.DecodeElement(&s, &t); err != nil {
						return nil, err
					}
					out[curKey] = plistValue{kind: t.Name.Local, text: s}
				case "true", "false":
					if err := dec.Skip(); err != nil {
						return nil, err
					}
					out[curKey] = plistValue{kind: t.Name.Local}
				default:
					if err := dec.Skip(); err != nil {
						return nil, err
					}
				}
				hasKey = false
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				depth--
			}
		}
	}
	return out, nil
}

func marshalXMLPlistDict(dict map[string]plistValue) []byte {
	keys := make([]string, 0, len(dict))
	for k := range dict {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	for _, k := range keys {
		v := dict[k]
		b.WriteString("\t<key>")
		_ = xml.EscapeText(&b, []byte(k))
		b.WriteString("</key>\n")
		switch v.kind {
		case "true", "false":
			b.WriteString("\t<")
			b.WriteString(v.kind)
			b.WriteString("/>\n")
		default:
			b.WriteString("\t<")
			b.WriteString(v.kind)
			b.WriteByte('>')
			_ = xml.EscapeText(&b, []byte(v.text))
			b.WriteString("</")
			b.WriteString(v.kind)
			b.WriteString(">\n")
		}
	}
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// renderGeneratedContextGo emits deterministic Go source containing all
// embedded asset paths (forward slashes only), sorted hashes, icons, package
// metadata, pattern settings, and ACL JSON. No dates or absolute paths appear.
func renderGeneratedContextGo(pkgName string, ctx *GeneratedContext) []byte {
	embedSet := make(map[string]struct{})
	if ctx.Assets != nil {
		for _, e := range ctx.Assets.Assets {
			embedSet[e.RelPath] = struct{}{}
		}
	}
	if ctx.Isolation != nil && ctx.Isolation.Assets != nil {
		for _, e := range ctx.Isolation.Assets.Assets {
			embedSet[e.RelPath] = struct{}{}
		}
	}
	if ctx.DefaultWindowIcon != nil {
		embedSet[ctx.DefaultWindowIcon.Cache.RelPath] = struct{}{}
	}
	if ctx.AppIcon != nil {
		embedSet[ctx.AppIcon.Cache.RelPath] = struct{}{}
	}
	if ctx.TrayIcon != nil {
		embedSet[ctx.TrayIcon.Cache.RelPath] = struct{}{}
	}
	if ctx.InfoPlist != nil {
		embedSet[ctx.InfoPlist.RelPath] = struct{}{}
	}

	embedPaths := make([]string, 0, len(embedSet))
	for p := range embedSet {
		embedPaths = append(embedPaths, p)
	}
	sort.Strings(embedPaths)

	var b strings.Builder
	b.WriteString("// Code generated by tauricodegen; DO NOT EDIT.\n\n")
	b.WriteString("package ")
	b.WriteString(pkgName)
	b.WriteString("\n\nimport (\n\t\"embed\"\n\n\t\"github.com/choism4/gouri/internal/port/tauricodegen\"\n\t\"github.com/choism4/gouri/internal/port/tauriutils\"\n)\n\n")

	if len(embedPaths) > 0 {
		b.WriteString("//go:embed")
		for _, p := range embedPaths {
			b.WriteByte(' ')
			b.WriteString(p)
		}
		b.WriteByte('\n')
		b.WriteString("var embeddedContextFS embed.FS\n\n")
	}

	b.WriteString("func mustReadEmbed(fsys embed.FS, name string) []byte {\n\tdata, err := fsys.ReadFile(name)\n\tif err != nil {\n\t\tpanic(err)\n\t}\n\treturn data\n}\n\n")

	b.WriteString("var generatedPackageInfo = tauricodegen.PackageInfo{\n")
	fmt.Fprintf(&b, "\tName:        %s,\n", strconv.Quote(ctx.PackageInfo.Name))
	fmt.Fprintf(&b, "\tVersion:     %s,\n", strconv.Quote(ctx.PackageInfo.Version))
	fmt.Fprintf(&b, "\tAuthors:     %s,\n", strconv.Quote(ctx.PackageInfo.Authors))
	fmt.Fprintf(&b, "\tDescription: %s,\n", strconv.Quote(ctx.PackageInfo.Description))
	fmt.Fprintf(&b, "\tCrateName:   %s,\n", strconv.Quote(ctx.PackageInfo.CrateName))
	b.WriteString("}\n\n")

	writeEmbeddedAssetsFunc(&b, "loadGeneratedAssets", ctx.Assets)
	if ctx.Isolation != nil && ctx.Isolation.Assets != nil {
		b.WriteByte('\n')
		writeEmbeddedAssetsFunc(&b, "loadGeneratedIsolationAssets", ctx.Isolation.Assets)
		fmt.Fprintf(&b, "\nconst generatedIsolationSchema = %s\n", strconv.Quote(ctx.Isolation.Schema))
		fmt.Fprintf(&b, "const generatedIsolationKey = %s\n", strconv.Quote(ctx.Isolation.Key))
	}

	b.WriteByte('\n')
	if ctx.DefaultWindowIconFromResource {
		b.WriteString("const generatedDefaultWindowIconFromResource = true\n")
	} else if ctx.DefaultWindowIcon != nil {
		fmt.Fprintf(&b, "var generatedDefaultWindowIcon = %s\n", ctx.DefaultWindowIcon.EmitGo("embeddedContextFS"))
	}
	if ctx.AppIcon != nil {
		fmt.Fprintf(&b, "var generatedAppIcon = %s\n", ctx.AppIcon.EmitGo("embeddedContextFS"))
	}
	if ctx.TrayIcon != nil {
		fmt.Fprintf(&b, "var generatedTrayIcon = %s\n", ctx.TrayIcon.EmitGo("embeddedContextFS"))
	}
	if ctx.InfoPlist != nil {
		fmt.Fprintf(&b, "var generatedInfoPlistPath = %s\n", strconv.Quote(ctx.InfoPlist.RelPath))
	}

	if ctx.HasGlobalScripts {
		b.WriteString("\nvar generatedGlobalAPIScripts = []string{\n")
		for _, s := range ctx.GlobalAPIScripts {
			fmt.Fprintf(&b, "\t%s,\n", strconv.Quote(s))
		}
		b.WriteString("}\n")
	}

	aclJSON := marshalDeterministicJSON(ctx.ACLManifests)
	resolvedJSON := marshalDeterministicJSON(ctx.ResolvedACL)
	fmt.Fprintf(&b, "\nconst generatedACLManifestsJSON = %s\n", strconv.Quote(aclJSON))
	fmt.Fprintf(&b, "const generatedResolvedACLJSON = %s\n", strconv.Quote(resolvedJSON))
	return []byte(b.String())
}

func writeEmbeddedAssetsFunc(b *strings.Builder, funcName string, a *EmbeddedAssets) {
	b.WriteString("func ")
	b.WriteString(funcName)
	b.WriteString("() *tauriutils.EmbeddedAssets {\n")
	b.WriteString("\tassets := map[string][]byte{\n")
	if a != nil {
		for _, e := range a.Assets {
			fmt.Fprintf(b, "\t\t%s: mustReadEmbed(embeddedContextFS, %s),\n",
				strconv.Quote(e.Key.String()),
				strconv.Quote(e.RelPath),
			)
		}
	}
	b.WriteString("\t}\n")
	b.WriteString("\tglobalHashes := []tauriutils.CspHash{\n")
	if a != nil {
		for _, h := range a.CSPHashes.SortedGlobalHashes() {
			kindName := "tauriutils.CspHashScript"
			if h.Kind == tauriutils.CspHashStyle {
				kindName = "tauriutils.CspHashStyle"
			}
			fmt.Fprintf(b, "\t\t{Kind: %s, Value: %s},\n", kindName, strconv.Quote(h.Value))
		}
	}
	b.WriteString("\t}\n")
	b.WriteString("\thtmlHashes := map[string][]tauriutils.CspHash{\n")
	if a != nil {
		for _, k := range a.CSPHashes.SortedInlineScriptKeys() {
			hashes := a.CSPHashes.InlineScripts[k]
			if len(hashes) == 0 {
				continue
			}
			fmt.Fprintf(b, "\t\t%s: {\n", strconv.Quote(k))
			for _, h := range hashes {
				fmt.Fprintf(b, "\t\t\t{Kind: tauriutils.CspHashScript, Value: %s},\n", strconv.Quote(h))
			}
			b.WriteString("\t\t},\n")
		}
	}
	b.WriteString("\t}\n")
	b.WriteString("\treturn tauriutils.NewEmbeddedAssets(assets, globalHashes, htmlHashes)\n")
	b.WriteString("}\n")
}

// marshalDeterministicJSON serializes v with sorted map keys (Go encoding/json
// sorts map[string]T keys lexicographically) and without HTML escaping.
func marshalDeterministicJSON(v any) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}
