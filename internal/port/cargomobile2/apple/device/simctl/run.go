// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/simctl/run.rs.
// All external commands go through util.Runner (never invokes xcrun directly).

package simctl

import (
	"fmt"
	"io"
	"path/filepath"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// RunError mirrors cargo_mobile2::apple::device::simctl::run::RunError.
type RunError struct {
	Command string
	Cause   error
}

func (e *RunError) Error() string {
	return fmt.Sprintf("Failed to run command %s: %v", e.Command, e.Cause)
}

func (e *RunError) Unwrap() error { return e.Cause }

func (e *RunError) Report() util.Report {
	return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Cause)
}

// Run mirrors simctl::run using runner.
func Run(runner util.Runner, cfg *config.Config, env *cm.Env, nonInteractive bool, noiseLevel cm.NoiseLevel, id string, out io.Writer) error {
	if out != nil {
		_, _ = fmt.Fprintln(out, "Deploying app to device...")
	}

	appDir := filepath.Join(
		cfg.ExportDir(),
		fmt.Sprintf("%s_iOS.xcarchive", cfg.App().Name()),
		"Products", "Applications",
		fmt.Sprintf("%s.app", cfg.App().StylizedName()),
	)
	installCmd := util.Command{
		Program:      "xcrun",
		Args:         []string{"simctl", "install", id, appDir},
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	}
	if _, err := util.RunCommand(runner, installCmd); err != nil {
		return &RunError{Command: fmt.Sprintf("%s %v", installCmd.Program, installCmd.Args), Cause: err}
	}

	appID := cfg.App().Identifier()
	launchArgs := []string{"simctl", "launch", id, appID}
	if nonInteractive {
		launchArgs = append(launchArgs, "--console")
	}
	launchCmd := util.Command{
		Program:      "xcrun",
		Args:         launchArgs,
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	}
	if _, err := util.RunCommand(runner, launchCmd); err != nil {
		return &RunError{Command: fmt.Sprintf("%s %v", launchCmd.Program, launchCmd.Args), Cause: err}
	}
	if nonInteractive {
		return nil
	}

	predicate := fmt.Sprintf("subsystem = %q", cfg.App().Identifier())
	if noiseLevel.Pedantic() {
		predicate = fmt.Sprintf("process == %q", cfg.App().StylizedName())
	}
	logCmd := util.Command{
		Program:      "xcrun",
		Args:         []string{"simctl", "spawn", id, "log", "stream", "--level", "debug", "--predicate", predicate},
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	}
	if _, err := util.RunCommand(runner, logCmd); err != nil {
		return &RunError{Command: fmt.Sprintf("%s %v", logCmd.Program, logCmd.Args), Cause: err}
	}
	return nil
}
