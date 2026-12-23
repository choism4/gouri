// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/cli.rs.
//
// Explicitly retired (structopt/clap CLI wrapper; Gouri exposes commands in
// cmd/gouri in later slices C2/C4/C6):
//   - Input, Command, ApkSubcommand, AabSubcommand, Exec impl
//   - Command::Check and Command::Build (Cargo/rustup compilation)
//   - bundletool::install (Linux/Windows need a clear missing-bundletool error
//     and an explicit owner decision on installation)
//   - Early NDK API-level compiler check during project generation
//   - Rust linker/toolchain equivalents Go projects still need:
//     `-landroid -llog -lOpenSLES`, CXX/AR, API level in compiler name,
//     GOARM=7 for 32-bit ARM, and required output name `lib<name>.so`
//   - EmulatorConsoleFn production TCP implementation (currently nil fallback)
//
// Preserved here as pure helpers for later slices:
//   - EnsureInit, GetTargetsOrAll, ApplyMetadataEnvVars

package android

import (
	"fmt"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// CLIErrorKind tags CLIError.
type CLIErrorKind int

const (
	CLIErrTargetInvalid CLIErrorKind = iota
	CLIErrUnsupported
	CLIErrProjectDirAbsent
)

// CLIError mirrors cargo_mobile2::android::cli::Error (pure non-clap variants).
type CLIError struct {
	Kind       CLIErrorKind
	ProjectDir string
	Err        error
}

func (e *CLIError) Error() string {
	switch e.Kind {
	case CLIErrTargetInvalid:
		return fmt.Sprintf("Specified target was invalid: %v", e.Err)
	case CLIErrUnsupported:
		return "Android is marked as unsupported in your Cargo.toml metadata"
	default:
		return fmt.Sprintf("Android Studio project directory %q doesn't exist.", e.ProjectDir)
	}
}

func (e *CLIError) Unwrap() error { return e.Err }

func (e *CLIError) Report() util.Report {
	switch e.Kind {
	case CLIErrTargetInvalid:
		return util.ReportError("Specified target was invalid", e.Err)
	case CLIErrUnsupported:
		return util.ReportError(
			"Android is marked as unsupported in your Cargo.toml metadata",
			"If your project should support Android, modify your Cargo.toml, then run `cargo mobile init` and try again.",
		)
	default:
		return util.ReportActionRequest(
			"Please run `cargo mobile init` and try again!",
			fmt.Sprintf("Android Studio project directory %q doesn't exist.", e.ProjectDir),
		)
	}
}

// EnsureInit mirrors cli.rs::ensure_init.
func EnsureInit(cfg *Config) error {
	if !cfg.ProjectDirExists() {
		return &CLIError{Kind: CLIErrProjectDirAbsent, ProjectDir: cfg.ProjectDir()}
	}
	return nil
}

// GetTargetsOrAll mirrors cli.rs::get_targets_or_all.
func GetTargetsOrAll(targets []string) ([]Target, error) {
	if len(targets) == 0 {
		return All(), nil
	}
	out := make([]Target, 0, len(targets))
	possible := NameList()
	for _, name := range targets {
		t, ok := ForName(name)
		if !ok {
			return nil, &CLIError{
				Kind: CLIErrTargetInvalid,
				Err:  &cm.TargetInvalid{Name: name, Possible: possible},
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// ApplyMetadataEnvVars mirrors the `<android-project-dir>` substitution in cli.rs::with_config.
func ApplyMetadataEnvVars(env *Env, cfg *Config, meta *Metadata) {
	if meta == nil || len(meta.EnvVars) == 0 {
		return
	}
	projDir := stripVerbatimDisk(cfg.ProjectDir())
	expanded := make(map[string]string, len(meta.EnvVars))
	for k, v := range meta.EnvVars {
		expanded[k] = strings.ReplaceAll(v, "<android-project-dir>", projDir)
	}
	env.Base = env.Base.ExplicitEnvVars(expanded)
}
