// Copyright (c) 2022 Brendan Allan and The swift-rs contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from swift-rs 1.0.9, src-rs/build.rs (lines 1-574).
// All external command executions, filesystem probes, and environment accesses
// are routed through Deps so every branch is testable without macOS or Xcode.

// Package swiftrs translates swift-rs 1.0.9 build.rs (SwiftLinker and Xcode 27
// compatibility helpers).
package swiftrs

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// CmdSpec describes a subprocess invocation.
type CmdSpec struct {
	Program string
	Args    []string
	Dir     string
	// Env replaces the child environment when non-nil (matches Command::env_clear).
	Env []string
}

// CmdResult holds the captured output and exit status of a command.
type CmdResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Env provides environment access without mutating process globals during tests.
type Env interface {
	Lookup(key string) (string, bool)
	Set(key, value string) error
	Unset(key string) error
}

// Deps supplies host, environment, command runner, and filesystem hooks.
type Deps struct {
	Env      Env
	HostArch string // Rust std::env::consts::ARCH style ("aarch64", "x86_64"); Go "arm64"/"amd64" accepted.
	Run      func(CmdSpec) (CmdResult, error)
	Exists   func(path string) bool
	ReadDir  func(path string) ([]os.DirEntry, error)
}

// OSEnv backs Env with os.LookupEnv, os.Setenv, and os.Unsetenv.
type OSEnv struct{}

func (OSEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }
func (OSEnv) Set(key, value string) error      { return os.Setenv(key, value) }
func (OSEnv) Unset(key string) error           { return os.Unsetenv(key) }

// DefaultDeps returns Deps wired to the real operating system.
func DefaultDeps() Deps {
	return Deps{
		Env:      OSEnv{},
		HostArch: goToRustArch(runtime.GOARCH),
		Run:      execRunner,
		Exists:   fileExists,
		ReadDir:  os.ReadDir,
	}
}

func (d Deps) withDefaults() Deps {
	def := DefaultDeps()
	if d.Env == nil {
		d.Env = def.Env
	}
	if d.HostArch == "" {
		d.HostArch = def.HostArch
	} else {
		d.HostArch = goToRustArch(d.HostArch)
	}
	if d.Run == nil {
		d.Run = def.Run
	}
	if d.Exists == nil {
		d.Exists = def.Exists
	}
	if d.ReadDir == nil {
		d.ReadDir = def.ReadDir
	}
	return d
}

func goToRustArch(arch string) string {
	switch arch {
	case "arm64":
		return "aarch64"
	case "amd64":
		return "x86_64"
	default:
		return arch
	}
}

func swiftArch(rustArch string) string {
	if rustArch == "aarch64" {
		return "arm64"
	}
	return rustArch
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func execRunner(spec CmdSpec) (CmdResult, error) {
	cmd := exec.Command(spec.Program, spec.Args...)
	cmd.Dir = spec.Dir
	if spec.Env != nil {
		cmd.Env = spec.Env
	}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := CmdResult{
		Stdout: []byte(stdout.String()),
		Stderr: []byte(stderr.String()),
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, err
	}
	return res, nil
}

func envOrErr(env Env, key string) (string, error) {
	v, ok := env.Lookup(key)
	if !ok {
		return "", fmt.Errorf("environment variable %q is not set", key)
	}
	return v, nil
}

type swiftTargetInfo struct {
	Target struct {
		Triple                string `json:"triple"`
		UnversionedTriple     string `json:"unversionedTriple"`
		ModuleTriple          string `json:"moduleTriple"`
		LibrariesRequireRPath bool   `json:"librariesRequireRPath"`
	} `json:"target"`
	Paths struct {
		RuntimeLibraryPaths       []string `json:"runtimeLibraryPaths"`
		RuntimeLibraryImportPaths []string `json:"runtimeLibraryImportPaths"`
		RuntimeResourcePath       string   `json:"runtimeResourcePath"`
	} `json:"paths"`
}

type rustTargetOS int

const (
	osMacOS rustTargetOS = iota
	osIOS
	osVisionOS
)

func parseRustTargetOS(env Env) (rustTargetOS, error) {
	v, err := envOrErr(env, "CARGO_CFG_TARGET_OS")
	if err != nil {
		return 0, err
	}
	switch v {
	case "macos":
		return osMacOS, nil
	case "ios":
		return osIOS, nil
	case "visionos":
		return osVisionOS, nil
	default:
		return 0, fmt.Errorf("unexpected target operating system")
	}
}

func (o rustTargetOS) toSwift() string {
	switch o {
	case osMacOS:
		return "macosx"
	case osIOS:
		return "ios"
	case osVisionOS:
		return "xros"
	default:
		return ""
	}
}

type swiftSDK int

const (
	sdkMacOS swiftSDK = iota
	sdkIOS
	sdkIOSSimulator
	sdkVisionOS
	sdkVisionOSSimulator
)

func parseSwiftSDK(env Env, osKind rustTargetOS) (swiftSDK, error) {
	target, err := envOrErr(env, "TARGET")
	if err != nil {
		return 0, err
	}
	simulator := strings.HasSuffix(target, "ios-sim") ||
		strings.HasSuffix(target, "visionos-sim") ||
		(strings.HasPrefix(target, "x86_64") && strings.HasSuffix(target, "ios"))
	switch osKind {
	case osMacOS:
		return sdkMacOS, nil
	case osIOS:
		if simulator {
			return sdkIOSSimulator, nil
		}
		return sdkIOS, nil
	case osVisionOS:
		if simulator {
			return sdkVisionOSSimulator, nil
		}
		return sdkVisionOS, nil
	default:
		return 0, fmt.Errorf("unexpected target operating system")
	}
}

func (s swiftSDK) String() string {
	switch s {
	case sdkMacOS:
		return "macosx"
	case sdkIOSSimulator:
		return "iphonesimulator"
	case sdkIOS:
		return "iphoneos"
	case sdkVisionOSSimulator:
		return "xrsimulator"
	case sdkVisionOS:
		return "xros"
	default:
		return ""
	}
}

func (s swiftSDK) clangLibExtension() string {
	switch s {
	case sdkMacOS:
		return "osx"
	case sdkIOS:
		return "ios"
	case sdkIOSSimulator:
		return "iossim"
	case sdkVisionOS:
		return "xros"
	case sdkVisionOSSimulator:
		return "xrsimulator"
	default:
		return ""
	}
}

type rustTarget struct {
	arch string
	os   rustTargetOS
	sdk  swiftSDK
}

func readRustTarget(env Env) (rustTarget, error) {
	arch, err := envOrErr(env, "CARGO_CFG_TARGET_ARCH")
	if err != nil {
		return rustTarget{}, err
	}
	osKind, err := parseRustTargetOS(env)
	if err != nil {
		return rustTarget{}, err
	}
	sdk, err := parseSwiftSDK(env, osKind)
	if err != nil {
		return rustTarget{}, err
	}
	return rustTarget{arch: arch, os: osKind, sdk: sdk}, nil
}

func (t rustTarget) unversionedTriple() string {
	return swiftArch(t.arch) + "-apple-" + t.os.toSwift()
}

func (t rustTarget) swiftTargetTriple(macosMin string, iosMin, visionosMin *string) (string, error) {
	unversioned := t.unversionedTriple()
	var ver string
	switch t.os {
	case osMacOS:
		ver = macosMin
	case osIOS:
		if iosMin == nil {
			return "", fmt.Errorf("iOS minimum deployment target is not set")
		}
		ver = *iosMin
	case osVisionOS:
		if visionosMin == nil {
			return "", fmt.Errorf("visionOS minimum deployment target is not set")
		}
		ver = *visionosMin
	}
	suffix := ""
	if t.sdk == sdkIOSSimulator || t.sdk == sdkVisionOSSimulator {
		suffix = "-simulator"
	}
	return unversioned + ver + suffix, nil
}

type swiftPackage struct {
	name string
	path string
}

// SwiftLinker mirrors swift_rs::SwiftLinker from swift-rs 1.0.9.
type SwiftLinker struct {
	packages        []swiftPackage
	macosMinVersion string
	iosMinVersion   *string
	visionosMinVer  *string
}

// NewSwiftLinker creates a SwiftLinker with the given minimum macOS version.
func NewSwiftLinker(macosMinVersion string) *SwiftLinker {
	return &SwiftLinker{macosMinVersion: macosMinVersion}
}

// WithIOS configures the minimum iOS deployment target.
func (l *SwiftLinker) WithIOS(minVersion string) *SwiftLinker {
	v := minVersion
	l.iosMinVersion = &v
	return l
}

// WithVisionOS configures the minimum visionOS deployment target.
func (l *SwiftLinker) WithVisionOS(minVersion string) *SwiftLinker {
	v := minVersion
	l.visionosMinVer = &v
	return l
}

// WithPackage registers a Swift package to compile and statically link.
func (l *SwiftLinker) WithPackage(name, path string) *SwiftLinker {
	l.packages = append(l.packages, swiftPackage{name: name, path: path})
	return l
}

// Link executes the SwiftLinker steps and returns the emitted cargo lines.
func (l *SwiftLinker) Link(deps Deps) ([]string, error) {
	deps = deps.withDefaults()
	var lines []string

	rustTgt, err := readRustTarget(deps.Env)
	if err != nil {
		return lines, err
	}
	infoTarget, err := rustTgt.swiftTargetTriple(l.macosMinVersion, l.iosMinVersion, l.visionosMinVer)
	if err != nil {
		return lines, err
	}
	infoRes, err := deps.Run(CmdSpec{
		Program: "swift",
		Args:    []string{"-target", infoTarget, "-print-target-info"},
	})
	if err != nil {
		return lines, fmt.Errorf("failed to run swift -print-target-info: %w", err)
	}
	var swiftEnv swiftTargetInfo
	if err := json.Unmarshal(infoRes.Stdout, &swiftEnv); err != nil {
		return lines, fmt.Errorf("failed to parse swift target info: %w", err)
	}
	for _, p := range swiftEnv.Paths.RuntimeLibraryPaths {
		lines = append(lines, "cargo:rustc-link-search=native="+p)
	}

	debugVal, err := envOrErr(deps.Env, "DEBUG")
	if err != nil {
		return lines, err
	}
	configuration := "release"
	if debugVal == "true" {
		configuration = "debug"
	}

	// link_clang_rt
	clangSearch, err := clangLinkSearchPath(deps)
	if err != nil {
		return lines, err
	}
	lines = append(lines,
		"cargo:rustc-link-lib=clang_rt."+rustTgt.sdk.clangLibExtension(),
		"cargo:rustc-link-search="+clangSearch,
	)

	for _, pkg := range l.packages {
		manifestDir, err := envOrErr(deps.Env, "CARGO_MANIFEST_DIR")
		if err != nil {
			return lines, err
		}
		outDir, err := envOrErr(deps.Env, "OUT_DIR")
		if err != nil {
			return lines, err
		}
		packagePath := filepath.Join(manifestDir, pkg.path)
		outPath := filepath.Join(outDir, "swift-rs", pkg.name)

		sdkRes, err := deps.Run(CmdSpec{
			Program: "xcrun",
			Args:    []string{"--sdk", rustTgt.sdk.String(), "--show-sdk-path"},
		})
		if err != nil || sdkRes.ExitCode != 0 {
			return lines, fmt.Errorf("Failed to get SDK path with `xcrun --sdk %s --show-sdk-path`", rustTgt.sdk.String())
		}
		sdkPath := strings.TrimSpace(string(sdkRes.Stdout))

		arch := swiftArch(deps.HostArch)
		triple, err := rustTgt.swiftTargetTriple(l.macosMinVersion, l.iosMinVersion, l.visionosMinVer)
		if err != nil {
			return lines, err
		}

		xcodeMajor, hasXcode := xcodeMajorVersion(deps)
		xcode27 := hasXcode && xcodeMajor >= 27
		crossCompiling := rustTgt.os != osMacOS
		useTriple := crossCompiling && xcode27

		if xcode27 {
			triple = clampIOSDeploymentTarget(triple, 15)
		}

		args := []string{"build", "--sdk", sdkPath, "-c", configuration}
		if useTriple {
			args = append(args, "--triple", triple)
		} else {
			args = append(args, "--arch", arch)
		}
		args = append(args, "--build-path", outPath)
		if !useTriple {
			args = append(args, "-Xswiftc", "-sdk", "-Xswiftc", sdkPath, "-Xswiftc", "-target", "-Xswiftc", triple)
		}
		args = append(args, "-Xcc", "--target="+triple, "-Xcxx", "--target="+triple)

		buildRes, err := deps.Run(CmdSpec{
			Program: "swift",
			Args:    args,
			Dir:     pkg.path,
		})
		if err != nil || buildRes.ExitCode != 0 {
			return lines, fmt.Errorf("Failed to compile swift package %s", pkg.name)
		}

		var searchPath string
		if xcode27 {
			libFile := "lib" + pkg.name + ".a"
			direct := filepath.Join(outPath, configuration)
			if deps.Exists(filepath.Join(direct, libFile)) {
				searchPath = direct
			} else if found, ok := xcode27ProductsDir(deps, outPath, configuration, libFile); ok {
				searchPath = found
			} else {
				searchPath = direct
			}
		} else {
			searchPath = filepath.Join(outPath, arch+"-apple-macosx", configuration)
		}

		if xcode27 {
			if warn := globalizeCdeclSymbols(deps, filepath.Join(searchPath, "lib"+pkg.name+".a"), pkg.name); warn != "" {
				lines = append(lines, warn)
			}
		}

		lines = append(lines,
			"cargo:rerun-if-changed="+packagePath,
			"cargo:rustc-link-search=native="+searchPath,
			"cargo:rustc-link-lib=static="+pkg.name,
		)
	}

	return lines, nil
}

func clangLinkSearchPath(deps Deps) (string, error) {
	clang := "/usr/bin/clang"
	if v, ok := deps.Env.Lookup("SWIFT_RS_CLANG"); ok {
		clang = v
	}
	res, err := deps.Run(CmdSpec{
		Program: clang,
		Args:    []string{"--print-search-dirs"},
	})
	if err != nil || res.ExitCode != 0 {
		return "", fmt.Errorf("Can't get search paths from clang")
	}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.Contains(line, "libraries: =") {
			parts := strings.SplitN(line, "=", 2)
			return parts[1] + "/lib/darwin", nil
		}
	}
	return "", fmt.Errorf("clang is missing search paths")
}

func xcodeMajorVersion(deps Deps) (int, bool) {
	res, err := deps.Run(CmdSpec{
		Program: "xcrun",
		Args:    []string{"xcodebuild", "-version"},
	})
	if err != nil || res.ExitCode != 0 {
		return 0, false
	}
	firstLine, _, _ := strings.Cut(string(res.Stdout), "\n")
	firstLine = strings.TrimRight(firstLine, "\r")
	ver, ok := strings.CutPrefix(firstLine, "Xcode ")
	if !ok {
		return 0, false
	}
	ver = strings.TrimSpace(ver)
	majorStr, _, _ := strings.Cut(ver, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil || major < 0 {
		return 0, false
	}
	return major, true
}

func clampIOSDeploymentTarget(triple string, minMajor int) string {
	const needle = "apple-ios"
	idx := strings.Index(triple, needle)
	if idx < 0 {
		return triple
	}
	headEnd := idx + len(needle)
	rest := triple[headEnd:]
	ver, suffix := rest, ""
	if dash := strings.IndexByte(rest, '-'); dash >= 0 {
		ver = rest[:dash]
		suffix = rest[dash:]
	}
	majorStr, _, _ := strings.Cut(ver, ".")
	major, err := strconv.Atoi(majorStr)
	if err == nil && major > 0 && major < minMajor {
		return fmt.Sprintf("%s%d.0%s", triple[:headEnd], minMajor, suffix)
	}
	return triple
}

func xcode27ProductsDir(deps Deps, outPath, configuration, libFile string) (string, bool) {
	configLower := strings.ToLower(configuration)
	bases := []string{
		filepath.Join(outPath, "Products"),
		filepath.Join(outPath, "out", "Products"),
	}
	for _, base := range bases {
		entries, err := deps.ReadDir(base)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := strings.ToLower(entry.Name())
			candidate := filepath.Join(base, entry.Name())
			if strings.HasPrefix(name, configLower) && deps.Exists(filepath.Join(candidate, libFile)) {
				return candidate, true
			}
		}
	}
	return "", false
}

func normAlnumLower(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isCNamedExport(bare string) bool {
	if bare == "" || bare[0] == '_' {
		return false
	}
	for i := 0; i < len(bare); i++ {
		c := bare[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && c != '_' {
			return false
		}
	}
	return !strings.Contains(bare, "block_copy_helper") && !strings.Contains(bare, "block_destroy_helper")
}

func globalizeCdeclSymbols(deps Deps, archive, packageName string) string {
	if !deps.Exists(archive) {
		return ""
	}
	nmRes, err := deps.Run(CmdSpec{Program: "nm", Args: []string{archive}})
	if err != nil {
		return ""
	}
	pkg := normAlnumLower(packageName)
	inOwnMember := false
	var candidates []string
	occurrences := make(map[string]int)

	for _, line := range strings.Split(string(nmRes.Stdout), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasSuffix(line, ":") {
			header := strings.TrimSuffix(strings.TrimSuffix(line, ":"), ")")
			member := header
			if idx := strings.LastIndexByte(header, '('); idx >= 0 {
				member = header[idx+1:]
			}
			if module, ok := strings.CutSuffix(member, ".o"); ok {
				inOwnMember = normAlnumLower(module) == pkg
				continue
			}
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		kind, name := fields[1], fields[2]
		occurrences[name]++
		if !inOwnMember || kind != "t" || !strings.HasPrefix(name, "_") {
			continue
		}
		if isCNamedExport(name[1:]) && !slices.Contains(candidates, name) {
			candidates = append(candidates, name)
		}
	}

	var syms []string
	for _, s := range candidates {
		if occurrences[s] <= 1 {
			syms = append(syms, s)
		}
	}
	if len(syms) == 0 {
		return ""
	}
	objcopy, ok := rustupLLVMObjcopy(deps)
	if !ok {
		return "cargo:warning=swift-rs: llvm-objcopy not found (run `rustup component add llvm-tools`); @_cdecl symbols stay internalized on Xcode 27"
	}
	args := make([]string, 0, len(syms)+1)
	for _, s := range syms {
		args = append(args, "--globalize-symbol="+s)
	}
	args = append(args, archive)
	_, _ = deps.Run(CmdSpec{Program: objcopy, Args: args})
	return ""
}

func rustupLLVMObjcopy(deps Deps) (string, bool) {
	res, err := deps.Run(CmdSpec{Program: "rustc", Args: []string{"--print", "sysroot"}})
	if err != nil || res.ExitCode != 0 {
		return "", false
	}
	sysroot := strings.TrimSpace(string(res.Stdout))
	host := deps.HostArch + "-apple-darwin"
	p := filepath.Join(sysroot, "lib/rustlib", host, "bin/llvm-objcopy")
	if deps.Exists(p) {
		return p, true
	}
	return "", false
}
