// Copyright (c) 2023 The swift-rs Developers
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from swift-rs 1.0.9, src-rs/build.rs (lines 1-574).
// All external command executions, filesystem probes, and environment accesses
// are routed through Deps so every branch is testable without macOS or Xcode.

// Package swiftrs translates swift-rs 1.0.9 build.rs (SwiftLinker and Xcode 27
// compatibility helpers).
package swiftrs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
// Environ must return the complete KEY=VALUE snapshot for child processes so
// PATH, HOME, DEVELOPER_DIR, and other variables are preserved without leaking
// ambient host variables.
type Env interface {
	Lookup(key string) (string, bool)
	Set(key, value string) error
	Unset(key string) error
	Environ() []string
}

// Deps supplies host, environment, command runner, and filesystem hooks.
type Deps struct {
	Env      Env
	HostArch string // Rust std::env::consts::ARCH style ("aarch64", "x86_64"); Go "arm64"/"amd64" accepted.
	Run      func(CmdSpec) (CmdResult, error)
	Exists   func(path string) bool
	ReadDir  func(path string) ([]os.DirEntry, error)
}

// OSEnv backs Env with os.LookupEnv, os.Setenv, os.Unsetenv, and os.Environ.
type OSEnv struct{}

func (OSEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }
func (OSEnv) Set(key, value string) error      { return os.Setenv(key, value) }
func (OSEnv) Unset(key string) error           { return os.Unsetenv(key) }
func (OSEnv) Environ() []string                { return os.Environ() }

// WithUnsetEnv returns an Env view that hides key from both Lookup and Environ
// without mutating the underlying Env or host process environment.
func WithUnsetEnv(base Env, key string) Env {
	return unsetEnv{base: base, key: key}
}

type unsetEnv struct {
	base Env
	key  string
}

func (u unsetEnv) Lookup(k string) (string, bool) {
	if k == u.key {
		return "", false
	}
	return u.base.Lookup(k)
}

func (u unsetEnv) Set(k, v string) error {
	return u.base.Set(k, v)
}

func (u unsetEnv) Unset(k string) error {
	return u.base.Unset(k)
}

func (u unsetEnv) Environ() []string {
	prefix := u.key + "="
	baseEnv := envSlice(u.base)
	out := make([]string, 0, len(baseEnv))
	for _, kv := range baseEnv {
		if strings.HasPrefix(kv, prefix) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func envSlice(env Env) []string {
	if env == nil {
		return []string{}
	}
	return env.Environ()
}

// JoinPath mirrors Rust Path::join on POSIX without cleaning or canonicalizing
// "." or ".." components or symlinks. If elem is absolute it replaces base;
// joining "" onto a non-empty path without a trailing separator appends one.
func JoinPath(base, elem string) string {
	// Swift/Apple linking runs on macOS only, so always use POSIX "/" semantics
	// regardless of host os.PathSeparator.
	if strings.HasPrefix(elem, "/") {
		return elem
	}
	if base == "" {
		return elem
	}
	if strings.HasSuffix(base, "/") {
		return base + elem
	}
	return base + "/" + elem
}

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

// WithDefaults fills each unset field of d independently with OS defaults.
func (d Deps) WithDefaults() Deps {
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

func lookupInEnvPath(prog string, env []string, dir string) (string, error) {
	if strings.ContainsRune(prog, os.PathSeparator) || strings.ContainsRune(prog, '/') {
		return prog, nil
	}
	var pathVal string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathVal = v
		}
	}
	if pathVal == "" {
		return "", &exec.Error{Name: prog, Err: exec.ErrNotFound}
	}
	for _, entry := range filepath.SplitList(pathVal) {
		if entry == "" {
			entry = "."
		}
		candidate := JoinPath(entry, prog)
		probe := candidate
		if !filepath.IsAbs(entry) && dir != "" {
			probe = JoinPath(dir, candidate)
		}
		if info, err := os.Stat(probe); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if !filepath.IsAbs(entry) && filepath.IsAbs(dir) {
				return probe, nil
			}
			return candidate, nil
		}
	}
	return "", &exec.Error{Name: prog, Err: exec.ErrNotFound}
}

func execRunner(spec CmdSpec) (CmdResult, error) {
	prog := spec.Program
	if spec.Env != nil {
		var err error
		prog, err = lookupInEnvPath(prog, spec.Env, spec.Dir)
		if err != nil {
			return CmdResult{}, err
		}
	}
	cmd := exec.Command(prog, spec.Args...)
	cmd.Dir = spec.Dir
	if spec.Env != nil {
		cmd.Env = spec.Env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := CmdResult{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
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
		Triple                string
		UnversionedTriple     string
		ModuleTriple          string
		LibrariesRequireRPath bool
	}
	Paths struct {
		RuntimeLibraryPaths       []string
		RuntimeLibraryImportPaths []string
		RuntimeResourcePath       string
	}
}

func hasLoneSurrogate(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		if i+1 >= len(raw) {
			break
		}
		if raw[i+1] != 'u' {
			i++
			continue
		}
		if i+5 >= len(raw) {
			return true
		}
		hi, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
		if err != nil {
			return true
		}
		if hi >= 0xDC00 && hi <= 0xDFFF {
			return true
		}
		if hi >= 0xD800 && hi <= 0xDBFF {
			if i+11 >= len(raw) || raw[i+6] != '\\' || raw[i+7] != 'u' {
				return true
			}
			lo, err := strconv.ParseUint(string(raw[i+8:i+12]), 16, 16)
			if err != nil || lo < 0xDC00 || lo > 0xDFFF {
				return true
			}
			i += 11
		} else {
			i += 5
		}
	}
	return false
}

func parseJSONString(dec *json.Decoder) (string, error) {
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return "", err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 || trimmed[0] != '"' || trimmed[len(trimmed)-1] != '"' {
		return "", fmt.Errorf("expected string, got %s", string(trimmed))
	}
	if hasLoneSurrogate(trimmed[1 : len(trimmed)-1]) {
		return "", fmt.Errorf("invalid lone UTF-16 surrogate in string")
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", err
	}
	return s, nil
}

func parseJSONBool(dec *json.Decoder) (bool, error) {
	tok, err := dec.Token()
	if err != nil {
		return false, err
	}
	b, ok := tok.(bool)
	if !ok {
		return false, fmt.Errorf("expected bool, got %T", tok)
	}
	return b, nil
}

func parseJSONStringArray(dec *json.Decoder) ([]string, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, fmt.Errorf("expected array, got %v", tok)
	}
	out := []string{}
	for dec.More() {
		s, err := parseJSONString(dec)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return out, nil
}

func skipJSONValue(dec *json.Decoder) error {
	var raw json.RawMessage
	return dec.Decode(&raw)
}

// parseStructFields mirrors serde's Deserialize for structs: accepts both object
// form (exact field names, duplicate check on known fields only, unknown extra
// fields allowed and repeatable) and positional array form in field order.
func parseStructFields(dec *json.Decoder, label string, required []string, handle func(key string, dec *json.Decoder) error) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return fmt.Errorf("%s: expected object or array, got %v", label, tok)
	}
	switch delim {
	case '{':
		isKnown := make(map[string]bool, len(required))
		for _, r := range required {
			isKnown[r] = true
		}
		seen := make(map[string]bool, len(required))
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyTok.(string)
			if !ok {
				return fmt.Errorf("%s: expected string key, got %T", label, keyTok)
			}
			if isKnown[key] {
				if seen[key] {
					return fmt.Errorf("%s: duplicate field %q", label, key)
				}
				seen[key] = true
				if err := handle(key, dec); err != nil {
					return err
				}
			} else {
				if err := skipJSONValue(dec); err != nil {
					return err
				}
			}
		}
		if _, err := dec.Token(); err != nil {
			return err
		}
		for _, req := range required {
			if !seen[req] {
				return fmt.Errorf("%s: missing field `%s`", label, req)
			}
		}
		return nil
	case '[':
		for _, req := range required {
			if !dec.More() {
				return fmt.Errorf("%s: missing field `%s` in sequence", label, req)
			}
			if err := handle(req, dec); err != nil {
				return err
			}
		}
		if dec.More() {
			return fmt.Errorf("%s: unexpected trailing element in sequence", label)
		}
		if _, err := dec.Token(); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%s: expected object or array, got %v", label, delim)
	}
}

// parseSwiftTargetInfo strictly validates the schema expected by swift-rs 1.0.9
// (src-rs/build.rs:6-29) following Serde rules: object or positional sequence
// form, exact case-sensitive field names, no nulls, no lone surrogates in
// consumed strings, duplicates forbidden on known fields, unknown extra fields
// allowed and repeatable.
func parseSwiftTargetInfo(data []byte) (swiftTargetInfo, error) {
	var info swiftTargetInfo
	dec := json.NewDecoder(bytes.NewReader(data))
	err := parseStructFields(dec, "swiftTargetInfo", []string{"target", "paths"}, func(key string, dec *json.Decoder) error {
		switch key {
		case "target":
			return parseStructFields(dec, "target", []string{"triple", "unversionedTriple", "moduleTriple", "librariesRequireRPath"}, func(k string, d *json.Decoder) error {
				switch k {
				case "triple":
					v, err := parseJSONString(d)
					if err != nil {
						return fmt.Errorf("target.triple: %w", err)
					}
					info.Target.Triple = v
				case "unversionedTriple":
					v, err := parseJSONString(d)
					if err != nil {
						return fmt.Errorf("target.unversionedTriple: %w", err)
					}
					info.Target.UnversionedTriple = v
				case "moduleTriple":
					v, err := parseJSONString(d)
					if err != nil {
						return fmt.Errorf("target.moduleTriple: %w", err)
					}
					info.Target.ModuleTriple = v
				case "librariesRequireRPath":
					v, err := parseJSONBool(d)
					if err != nil {
						return fmt.Errorf("target.librariesRequireRPath: %w", err)
					}
					info.Target.LibrariesRequireRPath = v
				}
				return nil
			})
		case "paths":
			return parseStructFields(dec, "paths", []string{"runtimeLibraryPaths", "runtimeLibraryImportPaths", "runtimeResourcePath"}, func(k string, d *json.Decoder) error {
				switch k {
				case "runtimeLibraryPaths":
					v, err := parseJSONStringArray(d)
					if err != nil {
						return fmt.Errorf("paths.runtimeLibraryPaths: %w", err)
					}
					info.Paths.RuntimeLibraryPaths = v
				case "runtimeLibraryImportPaths":
					v, err := parseJSONStringArray(d)
					if err != nil {
						return fmt.Errorf("paths.runtimeLibraryImportPaths: %w", err)
					}
					info.Paths.RuntimeLibraryImportPaths = v
				case "runtimeResourcePath":
					v, err := parseJSONString(d)
					if err != nil {
						return fmt.Errorf("paths.runtimeResourcePath: %w", err)
					}
					info.Paths.RuntimeResourcePath = v
				}
				return nil
			})
		}
		return nil
	})
	if err != nil {
		return swiftTargetInfo{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return swiftTargetInfo{}, fmt.Errorf("unexpected trailing JSON token: %v", err)
	}
	return info, nil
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

func formatCmdOutput(stdout, stderr []byte) string {
	var parts []string
	if s := strings.TrimSpace(string(stderr)); s != "" {
		parts = append(parts, "stderr: "+s)
	}
	if s := strings.TrimSpace(string(stdout)); s != "" {
		parts = append(parts, "stdout: "+s)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "; ") + ")"
}

// Link executes the SwiftLinker steps and returns the emitted cargo lines.
func (l *SwiftLinker) Link(deps Deps) ([]string, error) {
	deps = deps.WithDefaults()
	childEnv := envSlice(deps.Env)
	var lines []string

	rustTgt, err := readRustTarget(deps.Env)
	if err != nil {
		return lines, err
	}
	infoTarget, err := rustTgt.swiftTargetTriple(l.macosMinVersion, l.iosMinVersion, l.visionosMinVer)
	if err != nil {
		return lines, err
	}
	// Upstream ignores target-info exit status and parses stdout directly.
	infoRes, err := deps.Run(CmdSpec{
		Program: "swift",
		Args:    []string{"-target", infoTarget, "-print-target-info"},
		Env:     childEnv,
	})
	if err != nil {
		return lines, fmt.Errorf("failed to run swift -print-target-info: %w", err)
	}
	swiftEnv, err := parseSwiftTargetInfo(infoRes.Stdout)
	if err != nil {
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

	rustTgt, err = readRustTarget(deps.Env)
	if err != nil {
		return lines, err
	}
	// Emit clang_rt link-lib before searching for clang's path (matches swift-rs src-rs/build.rs:390-395).
	lines = append(lines, "cargo:rustc-link-lib=clang_rt."+rustTgt.sdk.clangLibExtension())
	clangSearch, err := clangLinkSearchPath(deps, childEnv)
	if err != nil {
		return lines, err
	}
	lines = append(lines, "cargo:rustc-link-search="+clangSearch)

	for _, pkg := range l.packages {
		manifestDir, err := envOrErr(deps.Env, "CARGO_MANIFEST_DIR")
		if err != nil {
			return lines, err
		}
		outDir, err := envOrErr(deps.Env, "OUT_DIR")
		if err != nil {
			return lines, err
		}
		packagePath := JoinPath(manifestDir, pkg.path)
		outPath := JoinPath(JoinPath(outDir, "swift-rs"), pkg.name)

		sdkRes, err := deps.Run(CmdSpec{
			Program: "xcrun",
			Args:    []string{"--sdk", rustTgt.sdk.String(), "--show-sdk-path"},
			Env:     childEnv,
		})
		if err != nil || sdkRes.ExitCode != 0 {
			if err != nil {
				return lines, fmt.Errorf("Failed to get SDK path with `xcrun --sdk %s --show-sdk-path`: %w%s", rustTgt.sdk.String(), err, formatCmdOutput(sdkRes.Stdout, sdkRes.Stderr))
			}
			return lines, fmt.Errorf("Failed to get SDK path with `xcrun --sdk %s --show-sdk-path`%s", rustTgt.sdk.String(), formatCmdOutput(sdkRes.Stdout, sdkRes.Stderr))
		}
		sdkPath := strings.TrimSpace(string(sdkRes.Stdout))

		arch := swiftArch(deps.HostArch)
		triple, err := rustTgt.swiftTargetTriple(l.macosMinVersion, l.iosMinVersion, l.visionosMinVer)
		if err != nil {
			return lines, err
		}

		xcodeMajor, hasXcode := xcodeMajorVersion(deps, childEnv)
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
			Env:     childEnv,
		})
		if err != nil || buildRes.ExitCode != 0 {
			if err != nil {
				return lines, fmt.Errorf("Failed to compile swift package %s: %w%s", pkg.name, err, formatCmdOutput(buildRes.Stdout, buildRes.Stderr))
			}
			return lines, fmt.Errorf("Failed to compile swift package %s%s", pkg.name, formatCmdOutput(buildRes.Stdout, buildRes.Stderr))
		}

		var searchPath string
		if xcode27 {
			libFile := "lib" + pkg.name + ".a"
			direct := JoinPath(outPath, configuration)
			if deps.Exists(JoinPath(direct, libFile)) {
				searchPath = direct
			} else if found, ok := xcode27ProductsDir(deps, outPath, configuration, libFile); ok {
				searchPath = found
			} else {
				searchPath = direct
			}
		} else {
			searchPath = JoinPath(JoinPath(outPath, arch+"-apple-macosx"), configuration)
		}

		if xcode27 {
			if warn := globalizeCdeclSymbols(deps, childEnv, JoinPath(searchPath, "lib"+pkg.name+".a"), pkg.name); warn != "" {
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

func clangLinkSearchPath(deps Deps, childEnv []string) (string, error) {
	clang := "/usr/bin/clang"
	if v, ok := deps.Env.Lookup("SWIFT_RS_CLANG"); ok {
		clang = v
	}
	res, err := deps.Run(CmdSpec{
		Program: clang,
		Args:    []string{"--print-search-dirs"},
		Env:     childEnv,
	})
	if err != nil || res.ExitCode != 0 {
		if err != nil {
			return "", fmt.Errorf("Can't get search paths from clang: %w%s", err, formatCmdOutput(res.Stdout, res.Stderr))
		}
		return "", fmt.Errorf("Can't get search paths from clang%s", formatCmdOutput(res.Stdout, res.Stderr))
	}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.Contains(line, "libraries: =") {
			// Match upstream swift-rs src-rs/build.rs:412: line.split('=').nth(1).unwrap().
			parts := strings.Split(line, "=")
			if len(parts) < 2 {
				continue
			}
			return parts[1] + "/lib/darwin", nil
		}
	}
	return "", fmt.Errorf("clang is missing search paths")
}

func xcodeMajorVersion(deps Deps, childEnv []string) (int, bool) {
	res, err := deps.Run(CmdSpec{
		Program: "xcrun",
		Args:    []string{"xcodebuild", "-version"},
		Env:     childEnv,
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
		JoinPath(outPath, "Products"),
		JoinPath(JoinPath(outPath, "out"), "Products"),
	}
	for _, base := range bases {
		entries, err := deps.ReadDir(base)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := strings.ToLower(entry.Name())
			candidate := JoinPath(base, entry.Name())
			if strings.HasPrefix(name, configLower) && deps.Exists(JoinPath(candidate, libFile)) {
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

func globalizeCdeclSymbols(deps Deps, childEnv []string, archive, packageName string) string {
	if !deps.Exists(archive) {
		return ""
	}
	nmRes, err := deps.Run(CmdSpec{Program: "nm", Args: []string{archive}, Env: childEnv})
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
	objcopy, ok := rustupLLVMObjcopy(deps, childEnv)
	if !ok {
		return "cargo:warning=swift-rs: llvm-objcopy not found (run `rustup component add llvm-tools`); @_cdecl symbols stay internalized on Xcode 27"
	}
	args := make([]string, 0, len(syms)+1)
	for _, s := range syms {
		args = append(args, "--globalize-symbol="+s)
	}
	args = append(args, archive)
	_, _ = deps.Run(CmdSpec{Program: objcopy, Args: args, Env: childEnv})
	return ""
}

func rustupLLVMObjcopy(deps Deps, childEnv []string) (string, bool) {
	res, err := deps.Run(CmdSpec{Program: "rustc", Args: []string{"--print", "sysroot"}, Env: childEnv})
	if err != nil || res.ExitCode != 0 {
		return "", false
	}
	sysroot := strings.TrimSpace(string(res.Stdout))
	host := deps.HostArch + "-apple-darwin"
	p := JoinPath(JoinPath(JoinPath(sysroot, "lib/rustlib"), host), "bin/llvm-objcopy")
	if deps.Exists(p) {
		return p, true
	}
	return "", false
}
