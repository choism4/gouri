// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/project.rs.
//
// Go build-phase replacement contract (mobile/I1.md:8-19 sentence-by-sentence mapping):
//   - "The CLI template owner (C3 for iOS in the current plan, shared generator work with C2)
//      must link the platform-specific Go c-archive, its generated header, UIKit, Foundation,
//      CoreFoundation and the Objective-C runtime."
//     -> Fulfilled in ApplyGoBuildContractFor (LIBRARY_SEARCH_PATHS + HEADER_SEARCH_PATHS
//        per SDK and arch for libapp.a and libapp.h, plus Go build phase outputFiles)
//        and project.yml dependencies / Xcode default Apple system frameworks.
//   - "The example also links WebKit and Security."
//     -> Fulfilled in templates/mobile/ios/project.yml lines 102 and 105
//        (Security.framework and WebKit.framework).
//   - "Keep simulator and device archives separate even for the same CPU."
//     -> Fulfilled in ApplyGoBuildContractFor: Externals/iphoneos/<arch>/$(CONFIGURATION)
//        and Externals/iphonesimulator/<arch>/$(CONFIGURATION) are distinct directories
//        even when <arch> is arm64 on both SDKs; x86_64 is never emitted for iphoneos.
//   - "The generated package main contains start_ios.go and native_ios.m, compiled without ARC."
//     -> Owned by C5/C2 Go entry package generation (mobile/start_ios.go and
//        mobile/native_ios.m are the reference implementation; C3 generates the Xcode
//        host project and invokes the Go build command).
//   - "Their private gouri_* symbols implement typed Foundation, NSString and UIKit calls
//      inside the archive. Do not compile the Objective-C file again in Xcode."
//     -> Fulfilled by Sources/{{app.name}}/main.mm importing only generated "libapp.h"
//        (not native_ios.m) and Externals excludes: ["**/*.a", "**/*.h", "**/*.xcfilelist"]
//        so nothing inside Externals is compiled or bundled by Xcode.
//   - "Swift main.swift or CLI main.mm: Exactly one native main. Import the generated header
//      and call start_app() on the original thread."
//     -> Fulfilled in Generate (BuildPhaseGoCArchive): writes Sources/<app>/main.mm with
//        `#include "libapp.h"` and `start_app();` on the process entry thread.
//   - Upstream comparison mode (BuildPhaseUpstreamRust) keeps every byte of
//     templates/mobile/ios/project.yml and main.mm verbatim from tauri-cli 2.12.6.
//
// Script sandbox contract:
//   - WriteGoBuildInputs writes Externals/iphoneos/go-sources.xcfilelist and
//     Externals/iphonesimulator/go-sources.xcfilelist during Init and before every
//     build (via PrepareGoBuild), listing real Go sources, go.mod (when present),
//     and go.sum (only when present).
//   - Go build phase sets writable cache directories inside ${TARGET_TEMP_DIR}/go-cache
//     (GOCACHE, GOMODCACHE, GOPATH) so the Xcode script sandbox allows writes.
//
// Explicitly retired (Rust-only):
//   - Target::install() / rustup target add when SkipTargetsInstall is false.

package ios

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmos "github.com/choism4/gouri/internal/port/cargomobile2/os"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/port/tauricli/templates"
)

// BuildPhaseMode selects whether generated project.yml replaces the Rust build
// phase with the Go c-archive build phase (default) or keeps upstream verbatim.
type BuildPhaseMode int

const (
	// BuildPhaseGoCArchive replaces only the `Build Rust Code` preBuildScript
	// entry with the Go c-archive `Build Go Code` entry.
	BuildPhaseGoCArchive BuildPhaseMode = iota
	// BuildPhaseUpstreamRust keeps the upstream `Build Rust Code` entry verbatim
	// (used for byte-for-byte parity comparison against published cargo-tauri).
	BuildPhaseUpstreamRust
)

// UpstreamRustBuildPhaseBlock is the exact 7-line preBuildScripts block in
// templates/mobile/ios/project.yml (lines 124-130).
const UpstreamRustBuildPhaseBlock = `      - script: |
          {{ shell-escape tauri-binary }} {{ tauri-binary-args-str }} -v --platform "${PLATFORM_DISPLAY_NAME:?}" --sdk-root "${SDKROOT:?}" --framework-search-paths "${FRAMEWORK_SEARCH_PATHS:?}" --header-search-paths "${HEADER_SEARCH_PATHS:?}" --gcc-preprocessor-definitions "${GCC_PREPROCESSOR_DEFINITIONS:-}" --configuration "${CONFIGURATION:?}" ${FORCE_COLOR} ${ARCHS:?}
        name: Build Rust Code
        basedOnDependencyAnalysis: false
        outputFiles:
          - $(SRCROOT)/Externals/x86_64/${CONFIGURATION}/{{ lib-output-file-name }}
          - $(SRCROOT)/Externals/arm64/${CONFIGURATION}/{{ lib-output-file-name }}`

// UpstreamLibrarySearchPathsBlock is the exact LIBRARY_SEARCH_PATHS lines in
// templates/mobile/ios/project.yml (lines 88-89).
const UpstreamLibrarySearchPathsBlock = `        LIBRARY_SEARCH_PATHS[arch=x86_64]: $(inherited) $(PROJECT_DIR)/Externals/x86_64/$(CONFIGURATION) $(SDKROOT)/usr/lib/swift $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift/$(PLATFORM_NAME) $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-5.0/$(PLATFORM_NAME)
        LIBRARY_SEARCH_PATHS[arch=arm64]: $(inherited) $(PROJECT_DIR)/Externals/arm64/$(CONFIGURATION) $(SDKROOT)/usr/lib/swift $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift/$(PLATFORM_NAME) $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-5.0/$(PLATFORM_NAME)`

// UpstreamExternalsSourcesBlock is the exact Externals sources entry in
// templates/mobile/ios/project.yml (lines 40-41).
const UpstreamExternalsSourcesBlock = `      - path: Externals
        excludes: ["**/*.a"]`

// GoExternalsSourcesBlock excludes static archives, generated headers, and
// xcfilelist manifests under Externals from being copied as app resources.
const GoExternalsSourcesBlock = `      - path: Externals
        excludes: ["**/*.a", "**/*.h", "**/*.xcfilelist"]`

// GoMainMMContent replaces Sources/{{app.name}}/main.mm in Go mode so main()
// imports the generated c-archive header libapp.h directly (mobile/I1.md:17-19).
const GoMainMMContent = `#include "libapp.h"

int main(int argc, char * argv[]) {
	start_app();
	return 0;
}
`

// GoCArchiveBuildPhaseBlock is the default Go build phase replacement (both
// arm64 simulator/device and x86_64 simulator). Prefer ApplyGoBuildContractFor
// when active SDK, host archs, and existing input files are known.
const GoCArchiveBuildPhaseBlock = `      - script: |
          GOCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/build" GOMODCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/mod" GOPATH="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/gopath" {{ shell-escape tauri-binary }} {{ tauri-binary-args-str }} -v --platform "${PLATFORM_DISPLAY_NAME:?}" --sdk-root "${SDKROOT:?}" --framework-search-paths "${FRAMEWORK_SEARCH_PATHS:?}" --header-search-paths "${HEADER_SEARCH_PATHS:?}" --gcc-preprocessor-definitions "${GCC_PREPROCESSOR_DEFINITIONS:-}" --configuration "${CONFIGURATION:?}" ${FORCE_COLOR} ${ARCHS:?}
        name: Build Go Code
        basedOnDependencyAnalysis: false
        inputFileLists:
          - $(SRCROOT)/Externals/${PLATFORM_NAME}/go-sources.xcfilelist
        outputFiles:
          - $(SRCROOT)/Externals/iphonesimulator/x86_64/${CONFIGURATION}/{{ lib-output-file-name }}
          - $(SRCROOT)/Externals/iphonesimulator/x86_64/${CONFIGURATION}/libapp.h
          - $(SRCROOT)/Externals/${PLATFORM_NAME}/arm64/${CONFIGURATION}/{{ lib-output-file-name }}
          - $(SRCROOT)/Externals/${PLATFORM_NAME}/arm64/${CONFIGURATION}/libapp.h`

// DefaultGoBinary is the default command name written into the Go build phase.
const DefaultGoBinary = "gouri"

// DefaultGoBuildArgs are the default arguments written into the Go build phase.
var DefaultGoBuildArgs = []string{"ios", "xcode-script"}

// ApplyGoBuildContractFor updates project.yml for Go c-archive builds per mobile/I1.md:
//   - separates iphoneos and iphonesimulator archives and generated headers even on the same CPU (arm64)
//   - never emits iphoneos with x86_64
//   - when activeSDK is "iphoneos" or "iphonesimulator", declares outputs only for that SDK and activeArchs
//   - when activeSDK is "", uses ${PLATFORM_NAME} for arm64 and scopes x86_64 strictly to iphonesimulator
//   - declares writable Go cache directories under ${TARGET_TEMP_DIR}/go-cache
//   - declares inputFiles only for existing entries passed in inputFiles
//
// Upstream comparison mode (BuildPhaseUpstreamRust) never calls this function.
func ApplyGoBuildContractFor(projectYMLTemplate, activeSDK string, activeArchs, inputFiles []string) (string, error) {
	if !strings.Contains(projectYMLTemplate, UpstreamRustBuildPhaseBlock) {
		return "", fmt.Errorf("expected upstream Rust build phase block not found in project.yml template")
	}
	if !strings.Contains(projectYMLTemplate, UpstreamLibrarySearchPathsBlock) {
		return "", fmt.Errorf("expected upstream LIBRARY_SEARCH_PATHS block not found in project.yml template")
	}
	if activeSDK != "" && activeSDK != "iphoneos" && activeSDK != "iphonesimulator" {
		return "", fmt.Errorf("invalid activeSDK %q (expected \"\", \"iphoneos\", or \"iphonesimulator\")", activeSDK)
	}

	hasArm64 := false
	hasX86 := false
	for _, a := range activeArchs {
		switch a {
		case "arm64":
			hasArm64 = true
		case "x86_64":
			if activeSDK != "iphoneos" {
				hasX86 = true
			}
		}
	}
	if !hasArm64 && !hasX86 {
		return "", fmt.Errorf("no valid active architectures for SDK %q (got %v)", activeSDK, activeArchs)
	}

	var searchLines []string
	var outputLines []string
	if hasX86 {
		searchLines = append(searchLines,
			`        LIBRARY_SEARCH_PATHS[arch=x86_64][sdk=iphonesimulator*]: $(inherited) $(PROJECT_DIR)/Externals/iphonesimulator/x86_64/$(CONFIGURATION) $(SDKROOT)/usr/lib/swift $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift/$(PLATFORM_NAME) $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-5.0/$(PLATFORM_NAME)`,
			`        HEADER_SEARCH_PATHS[arch=x86_64][sdk=iphonesimulator*]: $(inherited) $(PROJECT_DIR)/Externals/iphonesimulator/x86_64/$(CONFIGURATION)`,
		)
		// Never emit ${PLATFORM_NAME}/x86_64 (which would expand to iphoneos/x86_64).
		outputLines = append(outputLines,
			`          - $(SRCROOT)/Externals/iphonesimulator/x86_64/${CONFIGURATION}/{{ lib-output-file-name }}`,
			`          - $(SRCROOT)/Externals/iphonesimulator/x86_64/${CONFIGURATION}/libapp.h`,
		)
	}
	if hasArm64 {
		searchLines = append(searchLines,
			`        LIBRARY_SEARCH_PATHS[arch=arm64][sdk=iphonesimulator*]: $(inherited) $(PROJECT_DIR)/Externals/iphonesimulator/arm64/$(CONFIGURATION) $(SDKROOT)/usr/lib/swift $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift/$(PLATFORM_NAME) $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-5.0/$(PLATFORM_NAME)`,
			`        LIBRARY_SEARCH_PATHS[arch=arm64][sdk=iphoneos*]: $(inherited) $(PROJECT_DIR)/Externals/iphoneos/arm64/$(CONFIGURATION) $(SDKROOT)/usr/lib/swift $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift/$(PLATFORM_NAME) $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-5.0/$(PLATFORM_NAME)`,
			`        HEADER_SEARCH_PATHS[arch=arm64][sdk=iphonesimulator*]: $(inherited) $(PROJECT_DIR)/Externals/iphonesimulator/arm64/$(CONFIGURATION)`,
			`        HEADER_SEARCH_PATHS[arch=arm64][sdk=iphoneos*]: $(inherited) $(PROJECT_DIR)/Externals/iphoneos/arm64/$(CONFIGURATION)`,
		)
		sdkExpr := "${PLATFORM_NAME}"
		if activeSDK != "" {
			sdkExpr = activeSDK
		}
		outputLines = append(outputLines,
			fmt.Sprintf(`          - $(SRCROOT)/Externals/%s/arm64/${CONFIGURATION}/{{ lib-output-file-name }}`, sdkExpr),
			fmt.Sprintf(`          - $(SRCROOT)/Externals/%s/arm64/${CONFIGURATION}/libapp.h`, sdkExpr),
		)
	}

	var inputSection string
	if len(inputFiles) > 0 {
		lines := make([]string, 0, len(inputFiles))
		for _, f := range inputFiles {
			lines = append(lines, "          - "+f)
		}
		inputSection = "        inputFiles:\n" + strings.Join(lines, "\n") + "\n"
	}

	goPhase := `      - script: |
          GOCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/build" GOMODCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/mod" GOPATH="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/gopath" {{ shell-escape tauri-binary }} {{ tauri-binary-args-str }} -v --platform "${PLATFORM_DISPLAY_NAME:?}" --sdk-root "${SDKROOT:?}" --framework-search-paths "${FRAMEWORK_SEARCH_PATHS:?}" --header-search-paths "${HEADER_SEARCH_PATHS:?}" --gcc-preprocessor-definitions "${GCC_PREPROCESSOR_DEFINITIONS:-}" --configuration "${CONFIGURATION:?}" ${FORCE_COLOR} ${ARCHS:?}
        name: Build Go Code
        basedOnDependencyAnalysis: false
` + inputSection + `        inputFileLists:
          - $(SRCROOT)/Externals/${PLATFORM_NAME}/go-sources.xcfilelist
        outputFiles:
` + strings.Join(outputLines, "\n")

	out := strings.Replace(projectYMLTemplate, UpstreamExternalsSourcesBlock, GoExternalsSourcesBlock, 1)
	out = strings.Replace(out, UpstreamLibrarySearchPathsBlock, strings.Join(searchLines, "\n"), 1)
	out = strings.Replace(out, UpstreamRustBuildPhaseBlock, goPhase, 1)
	return out, nil
}

// ApplyGoBuildContract updates project.yml for Go c-archive builds across validArchs
// with both SDKs supported (x86_64 scoped strictly to iphonesimulator).
func ApplyGoBuildContract(projectYMLTemplate string, validArchs []string) (string, error) {
	return ApplyGoBuildContractFor(projectYMLTemplate, "", validArchs, nil)
}

// ReplaceRustBuildPhase replaces the upstream Rust build phase block and search
// paths with the Go c-archive contract for both arm64 and x86_64.
func ReplaceRustBuildPhase(projectYMLTemplate string) (string, error) {
	return ApplyGoBuildContractFor(projectYMLTemplate, "", []string{"arm64", "x86_64"}, nil)
}

// WriteGoBuildInputs writes Externals/iphoneos/go-sources.xcfilelist and
// Externals/iphonesimulator/go-sources.xcfilelist under projectDir containing
// every existing Go source file, go.mod (when present), and go.sum (only when
// present), expressed as $(SRCROOT)/<relative-path>. Returns the manifest
// entries (go.mod, and go.sum when present) for inputFiles:.
func WriteGoBuildInputs(appRoot, projectDir string) ([]string, error) {
	var allEntries []string
	var manifestEntries []string

	addIfExists := func(abs string, isManifest bool) error {
		info, err := os.Stat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(projectDir, abs)
		if err != nil {
			return err
		}
		entry := "$(SRCROOT)/" + filepath.ToSlash(rel)
		allEntries = append(allEntries, entry)
		if isManifest {
			manifestEntries = append(manifestEntries, entry)
		}
		return nil
	}

	if err := addIfExists(filepath.Join(appRoot, "go.mod"), true); err != nil {
		return nil, err
	}
	if err := addIfExists(filepath.Join(appRoot, "go.sum"), true); err != nil {
		return nil, err
	}

	walkErr := filepath.WalkDir(appRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != appRoot && (strings.HasPrefix(name, ".") || name == "gen" || name == "node_modules" || name == "target") {
				return filepath.SkipDir
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".go", ".c", ".h", ".m", ".mm", ".s":
			// Skip generated headers under Externals (handled above by skipping "gen").
			rel, relErr := filepath.Rel(projectDir, path)
			if relErr != nil {
				return relErr
			}
			allEntries = append(allEntries, "$(SRCROOT)/"+filepath.ToSlash(rel))
		}
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}

	sort.Strings(allEntries)
	sort.Strings(manifestEntries)
	var content strings.Builder
	for _, entry := range allEntries {
		content.WriteString(entry)
		content.WriteByte('\n')
	}
	for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
		dir := filepath.Join(projectDir, "Externals", sdk)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("failed to create %s: %w", dir, err)
		}
		listPath := filepath.Join(dir, "go-sources.xcfilelist")
		if err := os.WriteFile(listPath, []byte(content.String()), 0o644); err != nil {
			return nil, fmt.Errorf("failed to write %s: %w", listPath, err)
		}
	}
	return manifestEntries, nil
}

// PrepareGoBuild regenerates go-sources.xcfilelist for both SDKs right before
// Xcode plans a build (C5/C7 build commands call this before xcodebuild).
func PrepareGoBuild(appRoot, projectDir string) ([]string, error) {
	return WriteGoBuildInputs(appRoot, projectDir)
}

// GenerateOptions configures Generate (mirroring src/mobile/ios/project.rs::generate).
type GenerateOptions struct {
	TauriConfig        TauriConfig
	Config             *cmapplecfg.Config
	Metadata           cmapplecfg.Metadata
	Handlebars         *handlebars.Registry
	Data               *helpers.JsonMap
	Wrapper            cmutil.TextWrapper
	Runner             cmutil.Runner
	Prompter           *cmutil.Prompter
	Out                io.Writer
	ErrOut             io.Writer
	GOOS               string
	GOARCH             string
	DeviceCtlAvailable bool
	NonInteractive     bool
	ReinstallDeps      bool
	SkipTargetsInstall bool
	BuildPhaseMode     BuildPhaseMode
	Binary             string   // overrides DefaultGoBinary when non-empty
	BuildArgs          []string // overrides DefaultGoBuildArgs when non-empty
	ActiveSDK          string   // optional: "iphoneos", "iphonesimulator", or "" (both)
	ActiveArchs        []string // optional override for defaultArchs in Go build phase
	TemplateFS         fs.FS    // optional override; defaults to templates.Mobile sub "mobile/ios"
}

func mapIOSOutputPath(rel, appName string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		if strings.Contains(p, "{{app.name}}") {
			// Match upstream `break;` — replace in first matching component only.
			parts[i] = strings.ReplaceAll(p, "{{app.name}}", appName)
			break
		}
	}
	return strings.Join(parts, "/")
}

// Generate mirrors crate::mobile::ios::project::generate.
func Generate(opts GenerateOptions) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = out
	}

	if !opts.SkipTargetsInstall {
		return &deps.RetiredError{
			Step:   "rustup target add (iOS Rust targets)",
			Reason: "installs Rust iOS target triples via rustup; a Go project manages Go/Apple SDK toolchains instead",
		}
	}

	// Upstream calls deps::install_all(wrapper, non_interactive, true, reinstall_deps).
	if err := deps.InstallAll(deps.InstallAllOptions{
		Runner:             opts.Runner,
		Prompter:           opts.Prompter,
		Wrapper:            opts.Wrapper,
		Out:                out,
		ErrOut:             errOut,
		GOOS:               opts.GOOS,
		DeviceCtlAvailable: opts.DeviceCtlAvailable,
		NonInteractive:     opts.NonInteractive,
		SkipDevTools:       true,
		ReinstallDeps:      opts.ReinstallDeps,
	}); err != nil {
		return fmt.Errorf("failed to run pod install: %w", err)
	}

	dest := opts.Config.ProjectDir()
	relPrefix := cmos.ReplacePathSeparator(cmutil.RelativizePathForOS(opts.Config.App().RootDir(), dest, opts.GOOS))
	sourceDirs := []string{relPrefix + "/src"}
	if relPrefix == "" {
		sourceDirs = []string{"src"}
	} else if strings.HasSuffix(relPrefix, "/") {
		sourceDirs = []string{relPrefix + "src"}
	}

	assetCatalogs := opts.Metadata.IOS.AssetCatalogs
	iosPods := opts.Metadata.IOS.Pods
	macosPods := opts.Metadata.MacOS.Pods

	defaultArchs := []string{"arm64", "x86_64"}
	if opts.GOARCH == "arm64" {
		defaultArchs = []string{"arm64"}
	}

	hbs := opts.Handlebars
	data := opts.Data
	if hbs == nil || data == nil {
		hbs, data = mobile.NewHandlebars(opts.Config.App())
	}

	binary := opts.Binary
	buildArgs := opts.BuildArgs
	if opts.BuildPhaseMode == BuildPhaseGoCArchive {
		if binary == "" {
			binary = DefaultGoBinary
		}
		if len(buildArgs) == 0 {
			buildArgs = DefaultGoBuildArgs
		}
	}
	if binary != "" {
		data.Insert("tauri-binary", binary)
	}
	if len(buildArgs) > 0 {
		data.Insert("tauri-binary-args", buildArgs)
		escaped := make([]string, len(buildArgs))
		for i, arg := range buildArgs {
			escaped[i] = mobile.ShellEscape(arg)
		}
		data.Insert("tauri-binary-args-str", strings.Join(escaped, " "))
	}
	data.Insert("apple", opts.Config)
	data.Insert("lib-output-file-name", LibOutputFileName)
	data.Insert("file-groups", sourceDirs)
	data.Insert("ios-frameworks", nonNilStrings(opts.Metadata.IOS.Frameworks))
	data.Insert("ios-valid-archs", defaultArchs)
	data.Insert("ios-vendor-frameworks", nonNilStrings(opts.Metadata.IOS.VendorFrameworks))
	data.Insert("ios-vendor-sdks", nonNilStrings(opts.Metadata.IOS.VendorSDKs))
	data.Insert("macos-frameworks", nonNilStrings(opts.Metadata.MacOS.Frameworks))
	data.Insert("macos-vendor-frameworks", nonNilStrings(opts.Metadata.MacOS.VendorFrameworks))
	// Upstream quirk preserved: inserts macos.vendor_frameworks under "macos-vendor-sdks".
	data.Insert("macos-vendor-sdks", nonNilStrings(opts.Metadata.MacOS.VendorFrameworks))
	data.Insert("asset-catalogs", nonNilStrings(assetCatalogs))
	data.Insert("ios-pods", nonNilPods(iosPods))
	data.Insert("macos-pods", nonNilPods(macosPods))
	data.Insert("ios-additional-targets", opts.Metadata.IOS.AdditionalTargets)
	data.Insert("macos-additional-targets", opts.Metadata.MacOS.AdditionalTargets)
	data.Insert("ios-pre-build-scripts", opts.Metadata.IOS.PreBuildScripts)
	data.Insert("ios-post-compile-scripts", opts.Metadata.IOS.PostCompileScripts)
	data.Insert("ios-post-build-scripts", opts.Metadata.IOS.PostBuildScripts)
	data.Insert("macos-pre-build-scripts", opts.Metadata.MacOS.PreBuildScripts)
	data.Insert("macos-post-compile-scripts", opts.Metadata.MacOS.PostCompileScripts)
	data.Insert("macos-post-build-scripts", opts.Metadata.MacOS.PostBuildScripts)
	data.Insert("ios-command-line-arguments", nonNilStrings(opts.Metadata.IOS.CommandLineArguments))
	data.Insert("macos-command-line-arguments", nonNilStrings(opts.Metadata.MacOS.CommandLineArguments))

	tmplFS := opts.TemplateFS
	if tmplFS == nil {
		sub, err := fs.Sub(templates.Mobile, "mobile/ios")
		if err != nil {
			return fmt.Errorf("failed to open embedded iOS template dir: %w", err)
		}
		tmplFS = sub
	}

	var goManifestInputs []string
	if opts.BuildPhaseMode == BuildPhaseGoCArchive {
		var inpErr error
		goManifestInputs, inpErr = WriteGoBuildInputs(opts.Config.App().RootDir(), dest)
		if inpErr != nil {
			return fmt.Errorf("failed to write Go build input lists: %w", inpErr)
		}
	}
	activeArchs := opts.ActiveArchs
	if len(activeArchs) == 0 {
		activeArchs = defaultArchs
	}

	createdDirs := make(map[string]struct{})
	err := helpers.RenderWithGenerator(hbs, data.Inner(), tmplFS, ".", dest, func(rel string) (io.WriteCloser, error) {
		mapped := mapIOSOutputPath(rel, opts.Config.App().Name())
		full := filepath.Join(dest, filepath.FromSlash(mapped))
		parent := filepath.Dir(full)
		if _, ok := createdDirs[parent]; !ok {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return nil, err
			}
			createdDirs[parent] = struct{}{}
		}
		// Match ios/project.rs: existing files are never overwritten.
		if _, err := os.Stat(full); err == nil {
			return nil, nil
		}
		// Replace the Rust build phase and search paths in project.yml for Go builds.
		if rel == "project.yml" && opts.BuildPhaseMode == BuildPhaseGoCArchive {
			rawBytes, readErr := fs.ReadFile(tmplFS, rel)
			if readErr != nil {
				return nil, readErr
			}
			patched, patchErr := ApplyGoBuildContractFor(string(rawBytes), opts.ActiveSDK, activeArchs, goManifestInputs)
			if patchErr != nil {
				return nil, patchErr
			}
			f, createErr := os.OpenFile(full, os.O_WRONLY|os.O_CREATE, 0o644)
			if createErr != nil {
				return nil, createErr
			}
			if renderErr := hbs.RenderTemplateToWrite(patched, data.Inner(), f); renderErr != nil {
				_ = f.Close()
				return nil, renderErr
			}
			if closeErr := f.Close(); closeErr != nil {
				return nil, closeErr
			}
			// Already written; return (nil, nil) so RenderWithGenerator skips rewriting it.
			return nil, nil
		}
		// In Go mode, main.mm imports the generated libapp.h directly (mobile/I1.md:17-19).
		if rel == "Sources/{{app.name}}/main.mm" && opts.BuildPhaseMode == BuildPhaseGoCArchive {
			if writeErr := os.WriteFile(full, []byte(GoMainMMContent), 0o644); writeErr != nil {
				return nil, writeErr
			}
			return nil, nil
		}
		return os.OpenFile(full, os.O_WRONLY|os.O_CREATE, 0o644)
	})
	if err != nil {
		return fmt.Errorf("failed to process template: %w", err)
	}

	if opts.TauriConfig.Bundle.IOS.Template != nil {
		tplPath := *opts.TauriConfig.Bundle.IOS.Template
		rawTpl, err := os.ReadFile(tplPath)
		if err != nil {
			return fmt.Errorf("failed to read custom Xcode project template %s: %w", tplPath, err)
		}
		// Match project.rs:179-191: validate UTF-8 BEFORE opening/truncating project.yml.
		if !utf8.Valid(rawTpl) {
			return fmt.Errorf("failed to read custom Xcode project template %s: stream did not contain valid UTF-8", tplPath)
		}
		outFile := filepath.Join(dest, "project.yml")
		f, err := os.Create(outFile)
		if err != nil {
			return fmt.Errorf("failed to create project.yml file %s: %w", outFile, err)
		}
		renderErr := hbs.RenderTemplateToWrite(string(rawTpl), data.Inner(), f)
		closeErr := f.Close()
		if renderErr != nil {
			return fmt.Errorf("failed to render custom Xcode project template %s: %w", tplPath, renderErr)
		}
		if closeErr != nil {
			return fmt.Errorf("failed to close project.yml file %s: %w", outFile, closeErr)
		}
	}

	dirsToCreate := append([]string(nil), assetCatalogs...)
	dirsToCreate = append(dirsToCreate,
		filepath.Join(dest, "assets"),
		filepath.Join(dest, "Externals"),
		filepath.Join(dest, opts.Config.App().Name()+"_iOS"),
	)
	for _, dir := range dirsToCreate {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	_, _ = fmt.Fprintln(out, "Generating Xcode project...")
	projectYML := filepath.Join(dest, "project.yml")
	if _, err := cmutil.RunCommand(opts.Runner, cmutil.Command{
		Program:      "xcodegen",
		Args:         []string{"generate", "--spec", projectYML},
		InheritStdio: true,
	}); err != nil {
		return fmt.Errorf("failed to run xcodegen: %w", err)
	}

	if len(iosPods) > 0 || len(macosPods) > 0 {
		if _, err := cmutil.RunCommand(opts.Runner, cmutil.Command{
			Program:      "pod",
			Args:         []string{"install", fmt.Sprintf("--project-directory=%s", dest)},
			InheritStdio: true,
		}); err != nil {
			return fmt.Errorf("failed to run pod install: %w", err)
		}
	}
	return nil
}

// InitCommandOptions configures Init (the entry point cmd/gouri will call for `gouri ios init`).
type InitCommandOptions struct {
	App                *app.App
	TauriConfig        TauriConfig
	Features           []string
	CliOptions         mobile.CliOptions
	TauriDir           string
	Runner             cmutil.Runner
	Prompter           *cmutil.Prompter
	Wrapper            cmutil.TextWrapper
	EnvLookup          func(string) (string, bool)
	EnvSetter          func(key, value string)
	Out                io.Writer
	ErrOut             io.Writer
	GOOS               string
	GOARCH             string
	DeviceCtlAvailable bool
	CI                 bool
	ReinstallDeps      bool
	SkipTargetsInstall bool
	BuildPhaseMode     BuildPhaseMode
	Binary             string
	BuildArgs          []string
	ActiveSDK          string
	ActiveArchs        []string
}

// Init is the single entry function cmd/gouri will call for `gouri ios init`.
func Init(opts InitCommandOptions) error {
	cfg, meta, err := GetConfig(opts.App, opts.TauriConfig, opts.Features, opts.CliOptions, opts.TauriDir, GetConfigEnv{
		Runner:    opts.Runner,
		EnvLookup: opts.EnvLookup,
		EnvSetter: opts.EnvSetter,
	})
	if err != nil {
		return err
	}
	hbs, data := mobile.NewHandlebars(opts.App)
	return Generate(GenerateOptions{
		TauriConfig:        opts.TauriConfig,
		Config:             cfg,
		Metadata:           meta,
		Handlebars:         hbs,
		Data:               data,
		Wrapper:            opts.Wrapper,
		Runner:             opts.Runner,
		Prompter:           opts.Prompter,
		Out:                opts.Out,
		ErrOut:             opts.ErrOut,
		GOOS:               opts.GOOS,
		GOARCH:             opts.GOARCH,
		DeviceCtlAvailable: opts.DeviceCtlAvailable,
		NonInteractive:     opts.CI,
		ReinstallDeps:      opts.ReinstallDeps,
		SkipTargetsInstall: opts.SkipTargetsInstall,
		BuildPhaseMode:     opts.BuildPhaseMode,
		Binary:             opts.Binary,
		BuildArgs:          opts.BuildArgs,
		ActiveSDK:          opts.ActiveSDK,
		ActiveArchs:        opts.ActiveArchs,
	})
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilPods(s []cmutil.Pod) []cmutil.Pod {
	if s == nil {
		return []cmutil.Pod{}
	}
	return s
}
