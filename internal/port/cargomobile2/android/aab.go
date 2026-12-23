// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/aab.rs.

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

// AabError mirrors cargo_mobile2::android::aab::AabError.
type AabError struct {
	Command string
	Err     error
}

func (e *AabError) Error() string {
	return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Err)
}

func (e *AabError) Unwrap() error { return e.Err }

func (e *AabError) Report() util.Report {
	return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Err)
}

func noiseLevelGradleFlag(noiseLevel cm.NoiseLevel) string {
	switch noiseLevel {
	case cm.NoiseLevelPolite:
		return "--warn"
	case cm.NoiseLevelLoudAndProud:
		return "--info"
	case cm.NoiseLevelFranklyQuitePedantic:
		return "--debug"
	default:
		return "--warn"
	}
}

func gradleBuildArgs(verb string, profile cm.Profile, targets []Target, splitPerABI bool) []string {
	buildTy := profile.AsStrPascalCase()
	if splitPerABI {
		args := make([]string, len(targets))
		for i, t := range targets {
			args[i] = verb + t.ArchUpperCamelCase() + buildTy
		}
		return args
	}
	args := []string{verb + "Universal" + buildTy}
	if len(targets) > 0 {
		abis := make([]string, len(targets))
		arches := make([]string, len(targets))
		shortTargets := make([]string, len(targets))
		for i, t := range targets {
			abis[i] = t.ABI
			arches[i] = t.Arch
			shortTargets[i] = strings.SplitN(t.Triple, "-", 2)[0]
		}
		args = append(args,
			"-PabiList="+strings.Join(abis, ","),
			"-ParchList="+strings.Join(arches, ","),
			"-PtargetList="+strings.Join(shortTargets, ","),
		)
	}
	return args
}

// BuildAAB mirrors cargo_mobile2::android::aab::build using runner and util.GradlewCommand.
func BuildAAB(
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
	if exists == nil {
		exists = func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		}
	}
	cmd := util.GradlewCommand(runner, cfg.ProjectDir(), env.ExplicitEnv(), exists, goos)
	args := gradleBuildArgs("bundle", profile, targets, splitPerABI)
	args = append(args, noiseLevelGradleFlag(noiseLevel))
	cmd.Args = append(cmd.Args, args...)
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)

	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			slog.Error("cargo-mobile2: `gradlew` not found. Make sure you have the Android SDK installed and added to your PATH")
		}
		return nil, &AabError{Command: cmdStr, Err: err}
	}
	if out.ExitCode != 0 {
		return nil, &AabError{Command: cmdStr, Err: fmt.Errorf("exit status %d", out.ExitCode)}
	}

	var outputs []string
	if splitPerABI {
		for _, t := range targets {
			outputs = append(outputs, stripVerbatimDisk(AABPath(cfg, profile, t.Arch, goos)))
		}
	} else {
		outputs = append(outputs, stripVerbatimDisk(AABPath(cfg, profile, "universal", goos)))
	}
	return outputs, nil
}

// AABPath mirrors cargo_mobile2::android::aab::aab_path.
func AABPath(cfg *Config, profile cm.Profile, flavor, goos string) string {
	rel := fmt.Sprintf("app/build/outputs/bundle/%s%s/app-%s-%s.aab",
		flavor, profile.AsStrPascalCase(), flavor, profile.String())
	return util.PrefixPathForOS(cfg.ProjectDir(), rel, goos)
}

// CLIBuildAAB mirrors cargo_mobile2::android::aab::cli::build.
func CLIBuildAAB(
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
		fmt.Fprintf(out, "Building%s AAB%s for %s ...\n\n", uni, plural, strings.Join(shortTargets, ", "))
	}
	outputs, err := BuildAAB(runner, cfg, env, noiseLevel, profile, targets, splitPerABI, exists, goos)
	if err != nil {
		return err
	}
	if out != nil {
		fmt.Fprintln(out, "\nFinished building AAB(s):")
		for _, p := range outputs {
			fmt.Fprintf(out, "    %s\n", p)
		}
	}
	return nil
}
