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

// Run mirrors simctl::run and waits for the final child handle.
func Run(runner util.Runner, cfg *config.Config, env *cm.Env, nonInteractive bool, noiseLevel cm.NoiseLevel, id string, out io.Writer) error {
	h, err := RunHandle(runner, cfg, env, nonInteractive, noiseLevel, id, out)
	if err != nil {
		return err
	}
	if h != nil {
		if _, err := h.Wait(); err != nil {
			return &RunError{Command: "simctl", Cause: err}
		}
	}
	return nil
}

// RunHandle mirrors simctl::run returning the live handle of the final process
// (launch --console when nonInteractive, log stream otherwise).
// Returns (nil, nil) only if runner does not implement util.Executor.
func RunHandle(runner util.Runner, cfg *config.Config, env *cm.Env, nonInteractive bool, noiseLevel cm.NoiseLevel, id string, out io.Writer) (*util.Handle, error) {
	if out != nil {
		_, _ = fmt.Fprintln(out, "Deploying app to device...")
	}

	appDir := filepath.Join(
		cfg.ExportDir(),
		fmt.Sprintf("%s_iOS.xcarchive", cfg.App().Name()),
		"Products", "Applications",
		fmt.Sprintf("%s.app", cfg.App().StylizedName()),
	)
	installCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "simctl", "install", id, appDir).DupStdio()
	if _, err := util.RunCommand(runner, installCmd); err != nil {
		return nil, &RunError{Command: fmt.Sprintf("%s %v", installCmd.Program, installCmd.Args), Cause: err}
	}

	appID := cfg.App().Identifier()
	launchArgs := []string{"simctl", "launch", id, appID}
	if nonInteractive {
		launchArgs = append(launchArgs, "--console")
	}
	launchCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", launchArgs...).DupStdio()
	launchCmdStr := fmt.Sprintf("%s %v", launchCmd.Program, launchCmd.Args)

	exec, hasExec := runner.(util.Executor)
	if nonInteractive {
		if hasExec {
			h, err := exec.Start(launchCmd)
			if err != nil {
				return nil, &RunError{Command: launchCmdStr, Cause: err}
			}
			return h, nil
		}
		if _, err := util.RunCommand(runner, launchCmd); err != nil {
			return nil, &RunError{Command: launchCmdStr, Cause: err}
		}
		return nil, nil
	}

	if hasExec {
		h, err := exec.Start(launchCmd)
		if err != nil {
			return nil, &RunError{Command: launchCmdStr, Cause: err}
		}
		if _, err := h.Wait(); err != nil {
			return nil, &RunError{Command: launchCmdStr, Cause: err}
		}
	} else {
		if _, err := util.RunCommand(runner, launchCmd); err != nil {
			return nil, &RunError{Command: launchCmdStr, Cause: err}
		}
	}

	predicate := fmt.Sprintf("subsystem = %q", cfg.App().Identifier())
	if noiseLevel.Pedantic() {
		predicate = fmt.Sprintf("process == %q", cfg.App().StylizedName())
	}
	logCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "simctl", "spawn", id, "log", "stream", "--level", "debug", "--predicate", predicate).DupStdio()
	logCmdStr := fmt.Sprintf("%s %v", logCmd.Program, logCmd.Args)
	if hasExec {
		h, err := exec.Start(logCmd)
		if err != nil {
			return nil, &RunError{Command: logCmdStr, Cause: err}
		}
		return h, nil
	}
	if _, err := util.RunCommand(runner, logCmd); err != nil {
		return nil, &RunError{Command: logCmdStr, Cause: err}
	}
	return nil, nil
}
