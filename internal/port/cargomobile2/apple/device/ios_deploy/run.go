// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/ios_deploy/run.rs.
// All external commands go through util.Runner (never invokes ios-deploy,
// brew, or idevicesyslog directly).

package ios_deploy

import (
	"fmt"
	"io"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// RunAndDebugError mirrors cargo_mobile2::apple::device::ios_deploy::RunAndDebugError.
type RunAndDebugError struct {
	Command string
	Cause   error
}

func (e *RunAndDebugError) Error() string {
	return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Cause)
}

func (e *RunAndDebugError) Unwrap() error { return e.Cause }

func (e *RunAndDebugError) Report() util.Report {
	return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Cause)
}

// RunAndDebug mirrors ios_deploy::run_and_debug using runner.
func RunAndDebug(runner util.Runner, goos string, cfg *config.Config, env *cm.Env, nonInteractive bool, id string, noiseLevel cm.NoiseLevel, out io.Writer) error {
	if out != nil {
		_, _ = fmt.Fprintln(out, "Deploying app to device...")
	}

	gemCache := deps.NewGemCache(runner)
	if _, err := deps.IOSDeployPackage.Install(runner, goos, false, gemCache); err != nil {
		return &RunAndDebugError{Command: "`brew install ios-deploy`", Cause: err}
	}

	appPath := cfg.AppPath()
	args := []string{"--debug", "--id", id, "--no-wifi", "--bundle", appPath}
	if nonInteractive {
		args = append(args, "--noninteractive")
	} else {
		args = append(args, "--justlaunch")
	}
	deployCmd := util.Command{
		Program:      "ios-deploy",
		Args:         args,
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	}
	if _, err := util.RunCommand(runner, deployCmd); err != nil {
		return &RunAndDebugError{Command: fmt.Sprintf("%s %v", deployCmd.Program, deployCmd.Args), Cause: err}
	}
	if nonInteractive {
		return nil
	}

	appName := cfg.App().StylizedName()
	if _, err := deps.LibimobileDevicePackage.Install(runner, goos, false, deps.NewGemCache(runner)); err != nil {
		return &RunAndDebugError{Command: "`brew install libimobiledevice`", Cause: err}
	}

	logArgs := []string{"--process", appName}
	if !noiseLevel.Pedantic() {
		// Filter out logs not from the actual app (e.g. `App Name(UIKitCore)[pid]:`).
		logArgs = append(logArgs, "--match", appName+"[")
	}
	logCmd := util.Command{
		Program:      "idevicesyslog",
		Args:         logArgs,
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	}
	if _, err := util.RunCommand(runner, logCmd); err != nil {
		return &RunAndDebugError{Command: fmt.Sprintf("%s %v", logCmd.Program, logCmd.Args), Cause: err}
	}
	return nil
}
