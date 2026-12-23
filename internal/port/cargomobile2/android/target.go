// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/target.rs.
//
// Explicitly retired (Rust/Cargo/rustup-only; Go projects need `go build`
// with GOOS=android/GOARCH/CGO_ENABLED=1/CC=<ndk clang> instead):
//   - Target::generate_cargo_config (writes .cargo/config.toml linker settings)
//   - Target::compile_lib (invokes `cargo build` / `cargo check`)
//   - Target::check (calls compile_lib in Check mode)
//   - Target::build (calls compile_lib in Build mode and symlink_libs)
//   - Target::install_all (invokes `rustup target add`)

package android

import (
	"fmt"
	"os"
	"path/filepath"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// DefaultTargetKey mirrors Target::DEFAULT_KEY.
const DefaultTargetKey = "aarch64"

// Target mirrors cargo_mobile2::android::target::Target.
type Target struct {
	Key                    string `json:"-"`
	Triple                 string `json:"triple"`
	clangTripleOverride    string
	binutilsTripleOverride string
	ABI                    string `json:"abi"`
	Arch                   string `json:"arch"`
}

// allTargets is ordered by BTreeMap key order ("aarch64", "armv7", "i686", "x86_64").
var allTargets = []Target{
	{
		Key:    "aarch64",
		Triple: "aarch64-linux-android",
		ABI:    "arm64-v8a",
		Arch:   "arm64",
	},
	{
		Key:                    "armv7",
		Triple:                 "armv7-linux-androideabi",
		clangTripleOverride:    "armv7a-linux-androideabi",
		binutilsTripleOverride: "arm-linux-androideabi",
		ABI:                    "armeabi-v7a",
		Arch:                   "arm",
	},
	{
		Key:    "i686",
		Triple: "i686-linux-android",
		ABI:    "x86",
		Arch:   "x86",
	},
	{
		Key:    "x86_64",
		Triple: "x86_64-linux-android",
		ABI:    "x86_64",
		Arch:   "x86_64",
	},
}

// All returns all Android targets in deterministic BTreeMap key order.
func All() []Target {
	out := make([]Target, len(allTargets))
	copy(out, allTargets)
	return out
}

// NameList mirrors Target::name_list.
func NameList() []string {
	out := make([]string, len(allTargets))
	for i, t := range allTargets {
		out[i] = t.Key
	}
	return out
}

// ForName mirrors TargetTrait::for_name.
func ForName(name string) (Target, bool) {
	for _, t := range allTargets {
		if t.Key == name {
			return t, true
		}
	}
	return Target{}, false
}

// ForArch mirrors TargetTrait::for_arch.
func ForArch(arch string) (Target, bool) {
	for _, t := range allTargets {
		if t.Arch == arch {
			return t, true
		}
	}
	return Target{}, false
}

// ForABI mirrors Target::for_abi.
func ForABI(abi string) (Target, bool) {
	for _, t := range allTargets {
		if t.ABI == abi {
			return t, true
		}
	}
	return Target{}, false
}

// DefaultTarget mirrors TargetTrait::default_ref.
func DefaultTarget() Target {
	return allTargets[0]
}

// TargetSet implements cargomobile2.TargetSet for Android targets.
type TargetSet struct{}

func (TargetSet) DefaultKey() string              { return DefaultTargetKey }
func (TargetSet) Keys() []string                  { return NameList() }
func (TargetSet) ForName(n string) (Target, bool) { return ForName(n) }
func (TargetSet) Default() Target                 { return DefaultTarget() }

var _ cm.TargetSet[Target] = TargetSet{}

// ClangTriple mirrors Target::clang_triple.
func (t Target) ClangTriple() string {
	if t.clangTripleOverride != "" {
		return t.clangTripleOverride
	}
	return t.Triple
}

// BinutilsTriple mirrors Target::binutils_triple.
func (t Target) BinutilsTriple() string {
	if t.binutilsTripleOverride != "" {
		return t.binutilsTripleOverride
	}
	return t.Triple
}

// ArchUpperCamelCase mirrors Target::arch_upper_camel_case.
func (t Target) ArchUpperCamelCase() string {
	switch t.Arch {
	case "arm":
		return "Arm"
	case "arm64":
		return "Arm64"
	case "x86_64":
		return "X86_64"
	case "x86":
		return "X86"
	default:
		return t.Arch
	}
}

// SymlinkLibsErrorKind tags SymlinkLibsError.
type SymlinkLibsErrorKind int

const (
	SymlinkLibsErrRequiredLibsFailed SymlinkLibsErrorKind = iota
	SymlinkLibsErrLibcxxSharedPathFailed
	SymlinkLibsErrSymlinkFailed
)

// SymlinkLibsError mirrors cargo_mobile2::android::target::SymlinkLibsError.
type SymlinkLibsError struct {
	Kind SymlinkLibsErrorKind
	Err  error
}

func (e *SymlinkLibsError) Error() string {
	switch e.Kind {
	case SymlinkLibsErrRequiredLibsFailed:
		return fmt.Sprintf("Failed to get required libs: %v", e.Err)
	case SymlinkLibsErrLibcxxSharedPathFailed:
		return e.Err.Error()
	default:
		return e.Err.Error()
	}
}

func (e *SymlinkLibsError) Unwrap() error { return e.Err }

func (e *SymlinkLibsError) Report() util.Report {
	return util.ReportError("Failed to symlink libs", e)
}

// SymlinkLibs mirrors Target::symlink_libs.
// Given an already-built shared library path `src` (in Go, built by `go build -buildmode=c-shared`),
// creates jniLibs/<abi>/<so_name> and, if `libc++_shared.so` is listed as DT_NEEDED by readelf,
// also symlinks libc++_shared.so from the NDK into jniLibs/<abi>/.
func (t Target) SymlinkLibs(runner util.Runner, cfg *Config, ndkEnv *NDKEnv, src string) error {
	libs, err := NewJniLibs(cfg, t)
	if err != nil {
		return &SymlinkLibsError{Kind: SymlinkLibsErrSymlinkFailed, Err: err}
	}
	if err := libs.SymlinkLib(runner, src); err != nil {
		return &SymlinkLibsError{Kind: SymlinkLibsErrSymlinkFailed, Err: err}
	}
	destDir := JniLibsPath(cfg, t)
	destLib := filepath.Join(destDir, filepath.Base(src))
	if _, err := os.Stat(destLib); err != nil {
		destLib = src
	}
	required, err := ndkEnv.RequiredLibs(runner, destLib, t.BinutilsTriple())
	if err != nil {
		return &SymlinkLibsError{Kind: SymlinkLibsErrRequiredLibsFailed, Err: err}
	}
	needsLibcxx := false
	for _, r := range required {
		if r == "libc++_shared.so" {
			needsLibcxx = true
			break
		}
	}
	if needsLibcxx {
		libcxx, err := ndkEnv.LibcxxSharedPath(t)
		if err != nil {
			return &SymlinkLibsError{Kind: SymlinkLibsErrLibcxxSharedPathFailed, Err: err}
		}
		if err := libs.SymlinkLib(runner, libcxx); err != nil {
			return &SymlinkLibsError{Kind: SymlinkLibsErrSymlinkFailed, Err: err}
		}
	}
	return nil
}
