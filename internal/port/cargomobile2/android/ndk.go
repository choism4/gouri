// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/ndk.rs.

package android

import (
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"runtime"
	"sort"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// MinNDKVersion mirrors cargo_mobile2::android::ndk::MIN_NDK_VERSION.
var MinNDKVersion = NDKVersion{Version: util.VersionDouble{Major: 19, Minor: 0}}

var neededLibRegex = regexp.MustCompile(`(?m)\(NEEDED\)\s+Shared library: \[(.+)\]`)

// HostTag mirrors cargo_mobile2::android::ndk::host_tag for runtime GOOS/GOARCH.
func HostTag() string {
	return HostTagForOS(runtime.GOOS, runtime.GOARCH)
}

// HostTagForOS mirrors cargo_mobile2::android::ndk::host_tag for an explicit GOOS/GOARCH.
// Note upstream always returns "darwin-x86_64" on macOS (even arm64) and "linux-x86_64" on Linux.
func HostTagForOS(goos, goarch string) string {
	switch goos {
	case "darwin":
		return "darwin-x86_64"
	case "linux":
		return "linux-x86_64"
	case "windows":
		if goarch == "386" {
			return "windows"
		}
		return "windows-x86_64"
	default:
		return ""
	}
}

// Compiler mirrors cargo_mobile2::android::ndk::Compiler.
type Compiler int

const (
	CompilerClang Compiler = iota
	CompilerClangxx
)

func (c Compiler) asStr(consts OSConsts) string {
	if c == CompilerClangxx {
		return consts.Clangxx
	}
	return consts.Clang
}

// Binutil mirrors cargo_mobile2::android::ndk::Binutil.
type Binutil int

const (
	BinutilLd Binutil = iota
)

func (b Binutil) asStr(consts OSConsts) string {
	return consts.Ld
}

// MissingToolError mirrors cargo_mobile2::android::ndk::MissingToolError.
type MissingToolError struct {
	Name      string
	TriedPath string
}

func (e *MissingToolError) Error() string {
	return fmt.Sprintf("Missing tool `%s`; tried at %q.", e.Name, e.TriedPath)
}

func checkToolFile(path, name string, isFile func(string) bool) (string, error) {
	if isFile(path) {
		return path, nil
	}
	return "", &MissingToolError{Name: name, TriedPath: path}
}

func checkToolDir(path, name string, isDir func(string) bool) (string, error) {
	if isDir(path) {
		return path, nil
	}
	return "", &MissingToolError{Name: name, TriedPath: path}
}

// NDKVersion mirrors cargo_mobile2::android::ndk::NdkVersion.
type NDKVersion struct {
	Version util.VersionDouble
}

// NDKVersionFromRevision mirrors From<source_props::Revision> for NdkVersion.
func NDKVersionFromRevision(rev Revision) NDKVersion {
	return NDKVersion{Version: util.VersionDouble{Major: rev.Triple.Major, Minor: rev.Triple.Minor}}
}

// Compare compares v with other (<0, 0, >0) matching Rust Ord.
func (v NDKVersion) Compare(other NDKVersion) int {
	if v.Version.Major != other.Version.Major {
		if v.Version.Major < other.Version.Major {
			return -1
		}
		return 1
	}
	if v.Version.Minor != other.Version.Minor {
		if v.Version.Minor < other.Version.Minor {
			return -1
		}
		return 1
	}
	return 0
}

// String mirrors Display for NdkVersion.
// Note upstream quirk: minor is 0-indexed into ('a'..'z'), so minor=1 yields 'b' and minor=2 yields 'c'.
func (v NDKVersion) String() string {
	if v.Version.Minor == 0 {
		return fmt.Sprintf("r%d", v.Version.Major)
	}
	if v.Version.Minor >= 26 {
		panic("NDK minor version exceeded the number of letters in the alphabet")
	}
	return fmt.Sprintf("r%d%c", v.Version.Major, byte('a')+byte(v.Version.Minor))
}

// NDKEnvErrorKind tags NDKEnvError.
type NDKEnvErrorKind int

const (
	NDKErrHomeNotSet NDKEnvErrorKind = iota
	NDKErrHomeNotADir
	NDKErrVersionLookupFailed
	NDKErrVersionTooLow
)

// NDKEnvError mirrors cargo_mobile2::android::ndk::Error.
type NDKEnvError struct {
	Kind    NDKEnvErrorKind
	YouHave NDKVersion
	YouNeed NDKVersion
	Err     error
}

func (e *NDKEnvError) Error() string {
	switch e.Kind {
	case NDKErrHomeNotSet:
		return fmt.Sprintf("Have you installed the NDK? The `NDK_HOME` environment variable isn't set, and is required: %v", e.Err)
	case NDKErrHomeNotADir:
		return "Have you installed the NDK? The `NDK_HOME` environment variable is set, but doesn't point to an existing directory."
	case NDKErrVersionLookupFailed:
		return fmt.Sprintf("Failed to lookup version of installed NDK: %v", e.Err)
	default:
		return fmt.Sprintf("At least NDK %s is required (you currently have NDK %s)", e.YouNeed.String(), e.YouHave.String())
	}
}

func (e *NDKEnvError) Unwrap() error { return e.Err }

func (e *NDKEnvError) Report() util.Report {
	return util.ReportError("Failed to initialize NDK environment", e)
}

// RequiredLibsErrorKind tags RequiredLibsError.
type RequiredLibsErrorKind int

const (
	RequiredLibsErrMissingTool RequiredLibsErrorKind = iota
	RequiredLibsErrCommandFailed
	RequiredLibsErrInvalidUTF8
)

// RequiredLibsError mirrors cargo_mobile2::android::ndk::RequiredLibsError.
type RequiredLibsError struct {
	Kind    RequiredLibsErrorKind
	Command string
	Err     error
}

func (e *RequiredLibsError) Error() string {
	switch e.Kind {
	case RequiredLibsErrMissingTool:
		return e.Err.Error()
	case RequiredLibsErrCommandFailed:
		return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Err)
	default:
		return fmt.Sprintf("`readelf` output contained invalid UTF-8: %v", e.Err)
	}
}

func (e *RequiredLibsError) Unwrap() error { return e.Err }

func (e *RequiredLibsError) Report() util.Report {
	return util.ReportError("Failed to get list of required libs", e)
}

// NDKEnv mirrors cargo_mobile2::android::ndk::Env.
type NDKEnv struct {
	ndkHome string
	goos    string
	goarch  string
	isDir   func(string) bool
	isFile  func(string) bool
	readVer func(path string) (Revision, error)
}

func defaultIsDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func defaultIsFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func defaultReadVersion(path string) (Revision, error) {
	props, err := SourcePropsFromPath(path)
	if err != nil {
		return Revision{}, err
	}
	return props.Pkg.Revision, nil
}

// NewNDKEnv mirrors ndk::Env::new.
func NewNDKEnv() (*NDKEnv, error) {
	return NewNDKEnvFrom(os.LookupEnv, defaultIsDir, defaultIsFile, defaultReadVersion, runtime.GOOS, runtime.GOARCH)
}

// NewNDKEnvFrom creates an NDKEnv with injectable env, filesystem, version reader, and OS/arch.
func NewNDKEnvFrom(
	envLookup func(string) (string, bool),
	isDir func(string) bool,
	isFile func(string) bool,
	readVer func(string) (Revision, error),
	goos, goarch string,
) (*NDKEnv, error) {
	if isDir == nil {
		isDir = defaultIsDir
	}
	if isFile == nil {
		isFile = defaultIsFile
	}
	if readVer == nil {
		readVer = defaultReadVersion
	}
	ndkHome, ok := envLookup("NDK_HOME")
	if !ok {
		return nil, &NDKEnvError{Kind: NDKErrHomeNotSet, Err: fmt.Errorf("environment variable not found")}
	}
	if !isDir(ndkHome) {
		return nil, &NDKEnvError{Kind: NDKErrHomeNotADir}
	}
	env := &NDKEnv{
		ndkHome: ndkHome,
		goos:    goos,
		goarch:  goarch,
		isDir:   isDir,
		isFile:  isFile,
		readVer: readVer,
	}
	rev, err := env.Version()
	if err != nil {
		return nil, &NDKEnvError{Kind: NDKErrVersionLookupFailed, Err: err}
	}
	ver := NDKVersionFromRevision(rev)
	if ver.Compare(MinNDKVersion) >= 0 {
		return env, nil
	}
	return nil, &NDKEnvError{
		Kind:    NDKErrVersionTooLow,
		YouHave: ver,
		YouNeed: MinNDKVersion,
	}
}

// Home mirrors ndk::Env::home.
func (e *NDKEnv) Home() string { return e.ndkHome }

// Version mirrors ndk::Env::version.
func (e *NDKEnv) Version() (Revision, error) {
	return e.readVer(util.PrefixPathForOS(e.ndkHome, "source.properties", e.goos))
}

// PrebuiltDir mirrors ndk::Env::prebuilt_dir.
func (e *NDKEnv) PrebuiltDir() (string, error) {
	rel := fmt.Sprintf("toolchains/llvm/prebuilt/%s", HostTagForOS(e.goos, e.goarch))
	return checkToolDir(util.PrefixPathForOS(e.ndkHome, rel, e.goos), "prebuilt toolchain", e.isDir)
}

// ToolDir mirrors ndk::Env::tool_dir.
func (e *NDKEnv) ToolDir() (string, error) {
	pb, err := e.PrebuiltDir()
	if err != nil {
		return "", err
	}
	return checkToolDir(util.PrefixPathForOS(pb, "bin", e.goos), "tools", e.isDir)
}

// CompilerPath mirrors ndk::Env::compiler_path.
func (e *NDKEnv) CompilerPath(compiler Compiler, triple string, minAPI uint32) (string, error) {
	td, err := e.ToolDir()
	if err != nil {
		return "", err
	}
	name := compiler.asStr(OSConstsForOS(e.goos))
	bin := fmt.Sprintf("%s%d-%s", triple, minAPI, name)
	return checkToolFile(util.PrefixPathForOS(td, bin, e.goos), name, e.isFile)
}

// BinutilPath mirrors ndk::Env::binutil_path.
func (e *NDKEnv) BinutilPath(binutil Binutil, triple string) (string, error) {
	td, err := e.ToolDir()
	if err != nil {
		return "", err
	}
	name := binutil.asStr(OSConstsForOS(e.goos))
	bin := fmt.Sprintf("%s-%s", triple, name)
	return checkToolFile(util.PrefixPathForOS(td, bin, e.goos), name, e.isFile)
}

// LibcxxSharedPath mirrors ndk::Env::libcxx_shared_path.
func (e *NDKEnv) LibcxxSharedPath(target Target) (string, error) {
	const lib = "libc++_shared.so"
	ndkVer, _ := e.Version()
	var soDir string
	if ndkVer.Triple.Major >= 22 {
		ndkTriple := target.Triple
		if target.Triple == "armv7-linux-androideabi" {
			ndkTriple = "arm-linux-androideabi"
		}
		pb, err := e.PrebuiltDir()
		if err != nil {
			return "", err
		}
		soDir = util.PrefixPathForOS(util.PrefixPathForOS(pb, "sysroot/usr/lib", e.goos), ndkTriple, e.goos)
	} else {
		soDir = util.PrefixPathForOS(util.PrefixPathForOS(e.ndkHome, "sources/cxx-stl/llvm-libc++/libs", e.goos), target.ABI, e.goos)
	}
	return checkToolFile(util.PrefixPathForOS(soDir, lib, e.goos), lib, e.isFile)
}

// ArPath mirrors ndk::Env::ar_path.
func (e *NDKEnv) ArPath(triple string) (string, error) {
	ndkVer, _ := e.Version()
	ar := OSConstsForOS(e.goos).Ar
	var bin string
	if ndkVer.Triple.Major >= 23 {
		bin = "llvm-" + ar
	} else {
		bin = triple + "-" + ar
	}
	td, err := e.ToolDir()
	if err != nil {
		return "", err
	}
	return checkToolFile(util.PrefixPathForOS(td, bin, e.goos), "ar", e.isFile)
}

// ReadelfPath mirrors ndk::Env::readelf_path.
func (e *NDKEnv) ReadelfPath(triple string) (string, error) {
	ndkVer, _ := e.Version()
	re := OSConstsForOS(e.goos).Readelf
	var bin string
	if ndkVer.Triple.Major >= 23 {
		bin = "llvm-" + re
	} else {
		bin = triple + "-" + re
	}
	td, err := e.ToolDir()
	if err != nil {
		return "", err
	}
	return checkToolFile(util.PrefixPathForOS(td, bin, e.goos), "readelf", e.isFile)
}

// RequiredLibs mirrors ndk::Env::required_libs using runner (returns sorted unique slice for determinism).
func (e *NDKEnv) RequiredLibs(runner util.Runner, elf, triple string) ([]string, error) {
	readelf, err := e.ReadelfPath(triple)
	if err != nil {
		return nil, &RequiredLibsError{Kind: RequiredLibsErrMissingTool, Err: err}
	}
	elfPath := stripVerbatimDisk(elf)
	cmd := util.Cmd(util.AddEnv(nil), readelf, "-d", elfPath)
	cmd.Stdin = util.Discard
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &RequiredLibsError{
			Kind:    RequiredLibsErrCommandFailed,
			Command: fmt.Sprintf("%s %v", cmd.Program, cmd.Args),
			Err:     err,
		}
	}
	if out.ExitCode != 0 {
		return nil, &RequiredLibsError{
			Kind:    RequiredLibsErrCommandFailed,
			Command: fmt.Sprintf("%s %v", cmd.Program, cmd.Args),
			Err:     fmt.Errorf("exit status %d: %s", out.ExitCode, string(out.Stderr)),
		}
	}
	if !utf8.Valid(out.Stdout) {
		return nil, &RequiredLibsError{
			Kind:    RequiredLibsErrCommandFailed,
			Command: fmt.Sprintf("%s %v", cmd.Program, cmd.Args),
			Err:     fmt.Errorf("invalid utf-8 sequence"),
		}
	}
	seen := make(map[string]struct{})
	matches := neededLibRegex.FindAllStringSubmatch(string(out.Stdout), -1)
	for _, caps := range matches {
		lib := caps[1]
		slog.Info("cargo-mobile2: ELF requires shared lib", "elf", elf, "lib", lib)
		seen[lib] = struct{}{}
	}
	libs := make([]string, 0, len(seen))
	for lib := range seen {
		libs = append(libs, lib)
	}
	sort.Strings(libs)
	return libs, nil
}

func stripVerbatimDisk(p string) string {
	if len(p) >= 6 && (p[:4] == `\\?\` || p[:4] == `//?/`) {
		rest := p[4:]
		if ((rest[0] >= 'a' && rest[0] <= 'z') || (rest[0] >= 'A' && rest[0] <= 'Z')) && rest[1] == ':' {
			return rest
		}
	}
	return p
}
