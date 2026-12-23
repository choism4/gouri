// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/apk.rs.

package android

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// ApkErrorKind tags ApkError.
type ApkErrorKind int

const (
	ApkErrLibSymlinkCleaningFailed ApkErrorKind = iota
	ApkErrAssembleFailed
)

// ApkError mirrors cargo_mobile2::android::apk::ApkError.
type ApkError struct {
	Kind    ApkErrorKind
	Command string
	Err     error
}

func (e *ApkError) Error() string {
	if e.Kind == ApkErrLibSymlinkCleaningFailed {
		return e.Err.Error()
	}
	return fmt.Sprintf("Failed to assemble APK with %s: %v", e.Command, e.Err)
}

func (e *ApkError) Unwrap() error { return e.Err }

func (e *ApkError) Report() util.Report {
	if e.Kind == ApkErrLibSymlinkCleaningFailed {
		if r, ok := e.Err.(util.Reportable); ok {
			return r.Report()
		}
	}
	return util.ReportError(fmt.Sprintf("Failed to assemble APK with %s", e.Command), e.Err)
}

// APKsPaths mirrors cargo_mobile2::android::apk::apks_paths.
func APKsPaths(cfg *Config, profile cm.Profile, flavor, goos string) []string {
	suffixes := profile.Suffixes()
	out := make([]string, len(suffixes))
	for i, suffix := range suffixes {
		rel := fmt.Sprintf("app/build/outputs/apk/%s/%s/app-%s-%s.apk",
			flavor, profile.String(), flavor, suffix)
		out[i] = util.PrefixPathForOS(cfg.ProjectDir(), rel, goos)
	}
	return out
}

func latestModified(paths []string) string {
	cur := paths[0]
	for _, p := range paths[1:] {
		cur = util.LastModified(cur, p)
	}
	return cur
}

// BuildAPK mirrors cargo_mobile2::android::apk::build using runner and util.GradlewCommand.
func BuildAPK(
	runner util.Runner,
	cfg *Config,
	env *Env,
	noiseLevel cm.NoiseLevel,
	profile cm.Profile,
	targets []Target,
	splitPerABI bool,
	exists func(string) bool,
	goos string,
) ([]string, error) {
	if err := RemoveBrokenLinks(cfg); err != nil {
		return nil, &ApkError{Kind: ApkErrLibSymlinkCleaningFailed, Err: err}
	}
	if exists == nil {
		exists = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}
	cmd := util.GradlewCommand(runner, cfg.ProjectDir(), env.ExplicitEnv(), exists, goos)
	args := gradleBuildArgs("assemble", profile, targets, splitPerABI)
	args = append(args, noiseLevelGradleFlag(noiseLevel))
	cmd.Args = append(cmd.Args, args...)
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)

	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			slog.Error("cargo-mobile2: `gradlew` not found. Make sure you have the Android SDK installed and added to your PATH")
		}
		return nil, &ApkError{Kind: ApkErrAssembleFailed, Command: cmdStr, Err: err}
	}
	if out.ExitCode != 0 {
		return nil, &ApkError{Kind: ApkErrAssembleFailed, Command: cmdStr, Err: fmt.Errorf("exit status %d", out.ExitCode)}
	}

	var outputs []string
	if splitPerABI {
		for _, t := range targets {
			outputs = append(outputs, latestModified(APKsPaths(cfg, profile, t.Arch, goos)))
		}
	} else {
		outputs = append(outputs, latestModified(APKsPaths(cfg, profile, "universal", goos)))
	}
	return outputs, nil
}

// CLIBuildAPK mirrors cargo_mobile2::android::apk::cli::build.
func CLIBuildAPK(
	runner util.Runner,
	cfg *Config,
	env *Env,
	noiseLevel cm.NoiseLevel,
	profile cm.Profile,
	targets []Target,
	splitPerABI bool,
	exists func(string) bool,
	goos string,
	out io.Writer,
) error {
	if out != nil {
		shortTargets := make([]string, len(targets))
		for i, t := range targets {
			shortTargets[i] = strings.SplitN(t.Triple, "-", 2)[0]
		}
		uni, plural := " universal", ""
		if splitPerABI {
			uni, plural = "", "(s)"
		}
		fmt.Fprintf(out, "Building%s APK%s for %s ...\n\n", uni, plural, strings.Join(shortTargets, ", "))
	}
	outputs, err := BuildAPK(runner, cfg, env, noiseLevel, profile, targets, splitPerABI, exists, goos)
	if err != nil {
		return err
	}
	if out != nil {
		fmt.Fprintln(out, "\nFinished building APK(s):")
		for _, p := range outputs {
			fmt.Fprintf(out, "    %s\n", p)
		}
	}
	return nil
}
