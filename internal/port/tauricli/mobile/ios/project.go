// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/project.rs.
//
// The Go host implements mobile/I1.md:8–19. Generate writes one main.mm
// that calls start_app on the entry thread through libapp.h. The build
// phase links libapp.a with UIKit, Foundation, CoreFoundation, libobjc,
// WebKit and Security. The SDK and architecture select the archive directory.
// The Go entry package owns start_ios.go and the non-ARC native_ios.m
// boundary. Xcode must not compile that source again.
//
// Init writes input manifests. Call PrepareGoBuild before planning later
// Xcode builds to pick up added or removed files. The script assigns the
// Go caches beneath TARGET_TEMP_DIR. C5 owns the Go build command.
//
// Upstream comparison mode keeps the published Rust templates unchanged.
//
// Explicitly retired (Rust-only):
//   - Target::install() / rustup target add when SkipTargetsInstall is false.

package ios

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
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
	// BuildPhaseGoCArchive generates the Go build phase, target settings,
	// file lists and native entry point.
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

// UpstreamFileGroupsLine is the exact fileGroups line in
// templates/mobile/ios/project.yml (line 6).
const UpstreamFileGroupsLine = `fileGroups: [{{join file-groups}}]`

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

// DefaultGoBinary is the default command name written into the Go build phase.
const DefaultGoBinary = "gouri"

// DefaultGoBuildArgs are the default arguments written into the Go build phase.
var DefaultGoBuildArgs = []string{"ios", "xcode-script"}

// goTarget describes the architectures supported by one generated project.
// An empty SDK permits both platforms. Devices always require arm64.
type goTarget struct {
	sdk            string
	archs          []string
	omitFileGroups bool
}

func newGoTarget(sdk string, archs []string) (goTarget, error) {
	if sdk != "" && sdk != "iphoneos" && sdk != "iphonesimulator" {
		return goTarget{}, fmt.Errorf("invalid active SDK %q", sdk)
	}
	var arm, intel bool
	for _, a := range archs {
		switch a {
		case "arm64":
			arm = true
		case "x86_64":
			intel = sdk != "iphoneos"
		default:
			return goTarget{}, fmt.Errorf("unsupported iOS architecture %q", a)
		}
	}
	t := goTarget{sdk: sdk}
	if arm {
		t.archs = append(t.archs, "arm64")
	}
	if intel {
		t.archs = append(t.archs, "x86_64")
	}
	if len(t.archs) == 0 {
		return goTarget{}, fmt.Errorf("no valid active architectures for SDK %q", sdk)
	}
	if !arm {
		t.sdk = "iphonesimulator"
	}
	return t, nil
}

func (t goTarget) platforms() []string {
	if t.sdk != "" {
		return []string{t.sdk}
	}
	return []string{"iphoneos", "iphonesimulator"}
}

func (t goTarget) architectures(sdk string) []string {
	if sdk == "iphoneos" {
		return []string{"arm64"}
	}
	return t.archs
}

// Xcode can narrow ARCHS at build time. Supply a list for each possible
// nonempty selection, including either ordering of a universal simulator.
func (t goTarget) writeOutputs(dir string) error {
	for _, sdk := range t.platforms() {
		names := t.architectures(sdk)
		if len(names) == 2 {
			names = []string{"arm64", "x86_64", "arm64 x86_64", "x86_64 arm64"}
		}
		for _, name := range names {
			var b strings.Builder
			for _, arch := range strings.Fields(name) {
				for _, file := range []string{LibOutputFileName, "libapp.h"} {
					fmt.Fprintf(&b, "$(SRCROOT)/Externals/%s/%s/$(CONFIGURATION)/%s\n", sdk, arch, file)
				}
			}
			if err := writeManifest(filepath.Join(dir, "Externals", sdk, "go-outputs-"+name+".xcfilelist"), b.String()); err != nil {
				return err
			}
		}
	}
	return nil
}

// ApplyGoBuildContractFor patches the upstream template for the chosen target.
func ApplyGoBuildContractFor(projectYMLTemplate, activeSDK string, activeArchs, inputFiles []string) (string, error) {
	target, err := newGoTarget(activeSDK, activeArchs)
	if err != nil {
		return "", err
	}
	return target.render(projectYMLTemplate, inputFiles)
}

func (t goTarget) render(projectYMLTemplate string, inputFiles []string) (string, error) {
	for _, block := range []string{UpstreamRustBuildPhaseBlock, UpstreamLibrarySearchPathsBlock, UpstreamExternalsSourcesBlock} {
		if !strings.Contains(projectYMLTemplate, block) {
			return "", fmt.Errorf("expected upstream iOS build block missing from project.yml")
		}
	}
	searchLines := []string{
		"        SUPPORTED_PLATFORMS: " + strings.Join(t.platforms(), " "),
		"        OTHER_LDFLAGS: $(inherited) -lobjc",
	}
	for _, sdk := range t.platforms() {
		for _, arch := range t.architectures(sdk) {
			cond := "[arch=" + arch + "][sdk=" + sdk + "*]"
			dir := "$(PROJECT_DIR)/Externals/" + sdk + "/" + arch + "/$(CONFIGURATION)"
			searchLines = append(searchLines,
				"        LIBRARY_SEARCH_PATHS"+cond+`: '$(inherited) "`+dir+`" $(SDKROOT)/usr/lib/swift $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift/$(PLATFORM_NAME) $(DEVELOPER_DIR)/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-5.0/$(PLATFORM_NAME)'`,
				"        HEADER_SEARCH_PATHS"+cond+`: '$(inherited) "`+dir+`"'`)
		}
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
        outputFileLists:
          - $(SRCROOT)/Externals/${PLATFORM_NAME}/go-outputs-$(ARCHS).xcfilelist`

	projectYMLTemplate = strings.Replace(projectYMLTemplate, "      - sdk: UIKit.framework", "      - sdk: Foundation.framework\n      - sdk: CoreFoundation.framework\n      - sdk: UIKit.framework", 1)
	if t.omitFileGroups {
		// XcodeGen refuses a fileGroups path that does not exist on disk and offers
		// no excludes filter on fileGroups, so omit the Rust-assumed ../../src entry
		// in Go mode when <root>/src is absent.
		if strings.Contains(projectYMLTemplate, UpstreamFileGroupsLine+"\r\n") {
			projectYMLTemplate = strings.Replace(projectYMLTemplate, UpstreamFileGroupsLine+"\r\n", "", 1)
		} else {
			projectYMLTemplate = strings.Replace(projectYMLTemplate, UpstreamFileGroupsLine+"\n", "", 1)
		}
	}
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

// resolveRootAndProject resolves a symlinked appRoot so WalkDir descends into
// it instead of returning empty lists, and aligns projectDir relative to root.
func resolveRootAndProject(appRoot, projectDir string) (string, string, error) {
	root, err := filepath.EvalSymlinks(appRoot)
	if err != nil {
		return "", "", err
	}
	if proj, err := filepath.EvalSymlinks(projectDir); err == nil {
		return root, proj, nil
	}
	if rel, err := filepath.Rel(appRoot, projectDir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return root, filepath.Join(root, rel), nil
	}
	if proj, err := filepath.Abs(projectDir); err == nil {
		return root, proj, nil
	}
	return root, projectDir, nil
}

type goListModule struct {
	Path    string        `json:"Path"`
	Version string        `json:"Version"`
	Main    bool          `json:"Main"`
	Dir     string        `json:"Dir"`
	GoMod   string        `json:"GoMod"`
	Replace *goListModule `json:"Replace"`
}

type goListError struct {
	Pos string `json:"Pos"`
	Err string `json:"Err"`
}

type goListPackage struct {
	Dir          string         `json:"Dir"`
	Standard     bool           `json:"Standard"`
	Module       *goListModule  `json:"Module"`
	Error        *goListError   `json:"Error"`
	DepsErrors   []*goListError `json:"DepsErrors"`
	GoFiles      []string       `json:"GoFiles"`
	CgoFiles     []string       `json:"CgoFiles"`
	CFiles       []string       `json:"CFiles"`
	CXXFiles     []string       `json:"CXXFiles"`
	MFiles       []string       `json:"MFiles"`
	HFiles       []string       `json:"HFiles"`
	FFiles       []string       `json:"FFiles"`
	SFiles       []string       `json:"SFiles"`
	SwigFiles    []string       `json:"SwigFiles"`
	SwigCXXFiles []string       `json:"SwigCXXFiles"`
	SysoFiles    []string       `json:"SysoFiles"`
	EmbedFiles   []string       `json:"EmbedFiles"`
}

var goBuildConfigFiles = []string{
	"go.mod",
	"go.sum",
	"go.work",
	"tauri.conf.json",
	"tauri.conf.json5",
	"Tauri.toml",
	"tauri.ios.conf.json",
	"tauri.ios.conf.json5",
	"Tauri.ios.toml",
}

func goListEnv(env []string, goarch string, simulator bool) []string {
	out := make([]string, 0, len(env)+4)
	for _, entry := range env {
		if strings.HasPrefix(entry, "GOOS=") ||
			strings.HasPrefix(entry, "GOARCH=") ||
			strings.HasPrefix(entry, "CGO_ENABLED=") ||
			strings.HasPrefix(entry, "GOURI_IOS_SIMULATOR=") {
			continue
		}
		out = append(out, entry)
	}
	out = append(out, "GOOS=ios", "GOARCH="+goarch, "CGO_ENABLED=1")
	if simulator {
		out = append(out, "GOURI_IOS_SIMULATOR=1")
	}
	return out
}

func isUnderDir(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func xcodeArchToGOARCH(arch string) string {
	if arch == "x86_64" {
		return "amd64"
	}
	return arch
}

func activeVendorDir(root string, env []string) (string, error) {
	cmd := exec.Command("go", "env", "-json", "GOWORK", "GOMOD")
	cmd.Dir = root
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return "", fmt.Errorf("go env -json GOWORK GOMOD failed: %w", err)
		}
		return "", fmt.Errorf("go env -json GOWORK GOMOD failed: %w: %s", err, msg)
	}
	var info struct {
		GoWork string `json:"GOWORK"`
		GoMod  string `json:"GOMOD"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil {
		return "", fmt.Errorf("failed to decode go env output: %w", err)
	}
	var vendorDir string
	switch {
	case info.GoWork != "" && info.GoWork != "off":
		vendorDir = filepath.Join(filepath.Dir(info.GoWork), "vendor")
	case info.GoMod != "" && info.GoMod != os.DevNull:
		vendorDir = filepath.Join(filepath.Dir(info.GoMod), "vendor")
	default:
		vendorDir = filepath.Join(root, "vendor")
	}
	if resolved, err := filepath.EvalSymlinks(vendorDir); err == nil {
		return resolved, nil
	}
	return vendorDir, nil
}

func goListFailure(goarch string, simulator bool, runErr error, detail string) error {
	hint := ""
	if strings.Contains(detail, "source files not allowed when not using cgo or SWIG:") {
		hint = fmt.Sprintf(" (even with CGO_ENABLED=1, Go requires at least one active .go file with import \"C\" in that package for GOOS=ios GOARCH=%s simulator=%v; check build tags on the package's cgo files or move standalone native files out of the Go package directory)", goarch, simulator)
	}
	switch {
	case runErr != nil && detail != "":
		return fmt.Errorf("go list -deps -json . (GOARCH=%s simulator=%v) failed: %w: %s%s", goarch, simulator, runErr, detail, hint)
	case runErr != nil:
		return fmt.Errorf("go list -deps -json . (GOARCH=%s simulator=%v) failed: %w%s", goarch, simulator, runErr, hint)
	default:
		return fmt.Errorf("go list -deps -json . (GOARCH=%s simulator=%v) failed: %s%s", goarch, simulator, detail, hint)
	}
}

func goListInputFiles(root string, goarch string, simulator bool) ([]string, error) {
	env := goListEnv(os.Environ(), goarch, simulator)
	vendorDir, err := activeVendorDir(root, env)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "list", "-deps", "-json", ".")
	cmd.Dir = root
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, goListFailure(goarch, simulator, err, strings.TrimSpace(stderr.String()))
	}
	var files []string
	dec := json.NewDecoder(&stdout)
	for {
		var pkg goListPackage
		if err := dec.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("failed to decode go list output: %w", err)
		}
		if pkg.Error != nil && pkg.Error.Err != "" {
			return nil, goListFailure(goarch, simulator, nil, pkg.Error.Err)
		}
		for _, de := range pkg.DepsErrors {
			if de != nil && de.Err != "" {
				return nil, goListFailure(goarch, simulator, nil, de.Err)
			}
		}
		if pkg.Standard {
			continue
		}
		pkgDir := pkg.Dir
		if resolvedPkgDir, err := filepath.EvalSymlinks(pkgDir); err == nil {
			pkgDir = resolvedPkgDir
		}
		isVendored := isUnderDir(pkgDir, vendorDir)
		isMain := pkg.Module != nil && pkg.Module.Main
		localReplace := pkg.Module != nil && pkg.Module.Replace != nil && pkg.Module.Replace.Version == "" && pkg.Module.Replace.Dir != ""
		if !isMain && !localReplace && !isVendored {
			continue
		}
		if (isMain || localReplace) && pkg.Module != nil && pkg.Module.GoMod != "" {
			files = append(files, pkg.Module.GoMod)
		}
		for _, list := range [][]string{
			pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles,
			pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles,
			pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles,
		} {
			for _, name := range list {
				files = append(files, filepath.Join(pkg.Dir, name))
			}
		}
	}
	return files, nil
}

func writeGoBuildInputsForTarget(appRoot, projectDir string, deviceArchs, simArchs []string) ([]string, error) {
	root, proj, err := resolveRootAndProject(appRoot, projectDir)
	if err != nil {
		return nil, err
	}
	manifestSeen := make(map[string]struct{}, 2)
	var manifest []string

	writeForSDK := func(sdk string, archs []string, simulator bool) error {
		seen := make(map[string]struct{})
		var entries []string
		addPath := func(path string, isManifest bool) error {
			resolved := path
			if r, statErr := filepath.EvalSymlinks(path); statErr == nil {
				resolved = r
			}
			rel, relErr := filepath.Rel(proj, resolved)
			if relErr != nil {
				return relErr
			}
			if strings.ContainsAny(rel, "\r\n") {
				return fmt.Errorf("cannot represent %q in an Xcode file list", rel)
			}
			if strings.Contains(rel, "$(") || strings.Contains(rel, "${") || rel != strings.TrimRight(rel, " \t") {
				return fmt.Errorf("cannot safely represent %q in an Xcode file list", rel)
			}
			entry := "$(SRCROOT)/" + filepath.ToSlash(rel)
			if _, dup := seen[entry]; !dup {
				seen[entry] = struct{}{}
				entries = append(entries, entry)
			}
			if isManifest {
				if _, dup := manifestSeen[entry]; !dup {
					manifestSeen[entry] = struct{}{}
					manifest = append(manifest, entry)
				}
			}
			return nil
		}
		for _, arch := range archs {
			listed, listErr := goListInputFiles(root, xcodeArchToGOARCH(arch), simulator)
			if listErr != nil {
				return listErr
			}
			for _, p := range listed {
				info, statErr := os.Stat(p)
				if statErr != nil {
					if errors.Is(statErr, os.ErrNotExist) {
						continue
					}
					return statErr
				}
				if !info.Mode().IsRegular() {
					continue
				}
				if err := addPath(p, false); err != nil {
					return err
				}
			}
		}
		for _, name := range goBuildConfigFiles {
			p := filepath.Join(root, name)
			info, statErr := os.Stat(p)
			if statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					continue
				}
				return statErr
			}
			if !info.Mode().IsRegular() {
				continue
			}
			if err := addPath(p, name == "go.mod" || name == "go.sum"); err != nil {
				return err
			}
		}
		sort.Strings(entries)
		content := strings.Join(entries, "\n")
		if len(entries) > 0 {
			content += "\n"
		}
		return writeManifest(filepath.Join(projectDir, "Externals", sdk, "go-sources.xcfilelist"), content)
	}

	if err := writeForSDK("iphoneos", deviceArchs, false); err != nil {
		return nil, err
	}
	if err := writeForSDK("iphonesimulator", simArchs, true); err != nil {
		return nil, err
	}
	sort.Strings(manifest)
	return manifest, nil
}

// WriteGoBuildInputs writes go-sources.xcfilelist for both SDKs containing only
// the files that the Go iOS build actually reads: sources and embedded files
// reported by `go list -deps -json .` for every supported architecture (arm64
// for iphoneos, arm64 and amd64 for iphonesimulator) across the main module,
// local `replace` modules on disk, and active vendor directory packages, plus
// go.mod, go.sum, go.work, and the Tauri configuration files present in appRoot.
// Inherited GOFLAGS (such as -tags=...) are preserved. It never walks appRoot,
// so unrelated files (.env*, keys, profiles, .git files, arbitrary symlinks)
// and external module cache packages are excluded.
func WriteGoBuildInputs(appRoot, projectDir string) ([]string, error) {
	return writeGoBuildInputsForTarget(appRoot, projectDir, []string{"arm64"}, []string{"arm64", "x86_64"})
}

// Replace the manifest as a unit without following a pre-existing file link.
func writeManifest(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".xcfilelist-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		return err
	}
	_, err = f.WriteString(content)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// PrepareGoBuild regenerates go-sources.xcfilelist and the 5 fixed
// go-outputs-*.xcfilelist files right before Xcode plans a build.
// C5/C7 callers must invoke it before xcodebuild.
func PrepareGoBuild(appRoot, projectDir string) ([]string, error) {
	manifest, err := WriteGoBuildInputs(appRoot, projectDir)
	if err != nil {
		return nil, err
	}
	if err := (goTarget{archs: []string{"arm64", "x86_64"}}).writeOutputs(projectDir); err != nil {
		return nil, err
	}
	return manifest, nil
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
	// RootDir and dest are real host filesystem paths, so relativize with host OS rules
	// (opts.GOOS may simulate another target OS in tests such as Windows running GOOS="darwin").
	relPrefix := cmos.ReplacePathSeparator(cmutil.RelativizePath(opts.Config.App().RootDir(), dest))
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

	var target goTarget
	if opts.BuildPhaseMode == BuildPhaseGoCArchive {
		archs := opts.ActiveArchs
		if len(archs) == 0 {
			archs = defaultArchs
		}
		var targetErr error
		target, targetErr = newGoTarget(opts.ActiveSDK, archs)
		if targetErr != nil {
			return targetErr
		}
		if info, statErr := os.Stat(filepath.Join(opts.Config.App().RootDir(), "src")); statErr != nil || !info.IsDir() {
			target.omitFileGroups = true
		}
		defaultArchs = target.archs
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

	if opts.BuildPhaseMode == BuildPhaseGoCArchive {
		// Keep go.mod and go.sum in the refreshable lists. A second static
		// declaration would outlive a removed file after PrepareGoBuild.
		if _, inpErr := writeGoBuildInputsForTarget(opts.Config.App().RootDir(), dest, target.architectures("iphoneos"), target.architectures("iphonesimulator")); inpErr != nil {
			return fmt.Errorf("failed to write Go build input lists: %w", inpErr)
		}
		if err := target.writeOutputs(dest); err != nil {
			return err
		}
		if opts.TauriConfig.Bundle.IOS.Template == nil {
			projPath := filepath.Join(dest, "project.yml")
			if existing, readErr := os.ReadFile(projPath); readErr == nil {
				text := string(existing)
				if strings.Contains(text, "name: Build Rust Code") {
					msg := "existing project.yml uses Build Rust Code; keeping it unchanged. Remove or update it to build with Go."
					slog.Warn(msg, "path", projPath)
					_, _ = fmt.Fprintf(errOut, "warning: %s\n", msg)
				} else if opts.ActiveSDK != "" {
					wantLine := "SUPPORTED_PLATFORMS: " + strings.Join(target.platforms(), " ")
					for _, line := range strings.Split(text, "\n") {
						trimmed := strings.TrimSpace(line)
						if strings.HasPrefix(trimmed, "SUPPORTED_PLATFORMS:") && trimmed != wantLine {
							msg := fmt.Sprintf("existing project.yml has %q, ignoring requested ActiveSDK %q; keeping it unchanged", trimmed, opts.ActiveSDK)
							slog.Warn(msg, "path", projPath)
							_, _ = fmt.Fprintf(errOut, "warning: %s\n", msg)
							break
						}
					}
				}
			}
		}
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
			patched, patchErr := target.render(string(rawBytes), nil)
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
		tplStr := string(rawTpl)
		if opts.BuildPhaseMode == BuildPhaseGoCArchive {
			patched, patchErr := target.render(tplStr, nil)
			if patchErr != nil {
				return fmt.Errorf("custom Xcode project template %s is incompatible with Go builds: %w", tplPath, patchErr)
			}
			tplStr = patched
		}
		outFile := filepath.Join(dest, "project.yml")
		f, err := os.Create(outFile)
		if err != nil {
			return fmt.Errorf("failed to create project.yml file %s: %w", outFile, err)
		}
		renderErr := hbs.RenderTemplateToWrite(tplStr, data.Inner(), f)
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

// Use the tracked XcodeGen phase. Externals is ignored on a fresh clone
// and may also contain stale lists when Init keeps an existing Rust project.
func goBuildPhase(projectDir string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(projectDir, "project.yml"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "name: Build Go Code" {
			return true, nil
		}
	}
	return false, nil
}
