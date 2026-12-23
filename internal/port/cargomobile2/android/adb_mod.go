// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/adb/mod.rs.

package android

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

const adbQueryTimeout = 3 * time.Second

// ADBCommand mirrors cargo_mobile2::android::adb::adb (adds explicit env to
// inherited environment; never replaces it).
func ADBCommand(env *Env, args ...string) util.Command {
	return util.Cmd(util.AddEnv(env.ExplicitEnv()), util.PrefixPathForOS(env.PlatformToolsPath(), "adb", env.goos), args...)
}

// RunCheckedErrorKind tags RunCheckedError.
type RunCheckedErrorKind int

const (
	RunCheckedErrInvalidUTF8 RunCheckedErrorKind = iota
	RunCheckedErrUnauthorized
)

// RunCheckedError mirrors cargo_mobile2::android::adb::RunCheckedError.
type RunCheckedError struct {
	Kind RunCheckedErrorKind
	Err  error
}

func (e *RunCheckedError) Error() string {
	if e.Kind == RunCheckedErrInvalidUTF8 {
		return e.Err.Error()
	}
	return `This device doesn't yet trust this computer. On the device, you should see a prompt like "Allow USB debugging?". Pressing "Allow" should fix this.`
}

func (e *RunCheckedError) Unwrap() error { return e.Err }

func (e *RunCheckedError) ReportWithMsg(msg string) util.Report {
	if e.Kind == RunCheckedErrInvalidUTF8 {
		return util.ReportError(msg, e.Err)
	}
	return util.ReportActionRequest(msg, e)
}

type invalidUTF8Error struct{}

func (invalidUTF8Error) Error() string { return "invalid utf-8 sequence" }

// runAllowExit runs cmd through util.RunCommand with Unchecked=true so adb
// callers can inspect non-zero stdout/stderr (e.g. checkAuthorized, pidof).
func runAllowExit(runner util.Runner, cmd util.Command) (util.CommandOutput, error) {
	cmd.Unchecked = true
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		var exitErr *util.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.Output, nil
		}
		return out, err
	}
	return out, nil
}

// runTimed executes cmd with a deadline using util.Executor (Start + WaitTimeout + Kill),
// falling back to runAllowExit for plain util.Runner doubles.
func runTimed(runner util.Runner, cmd util.Command, timeout time.Duration) (util.CommandOutput, error) {
	ex, ok := runner.(util.Executor)
	if !ok {
		return runAllowExit(runner, cmd)
	}
	h, err := ex.Start(cmd)
	if err != nil {
		return util.CommandOutput{}, err
	}
	out, err := h.WaitTimeout(timeout)
	if err != nil {
		var exitErr *util.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.Output, nil
		}
		return util.CommandOutput{}, err
	}
	if out == nil {
		_ = h.Kill()
		return util.CommandOutput{}, fmt.Errorf("command %s timed out after %s", cmd.Program, timeout)
	}
	return *out, nil
}

// checkAuthorized mirrors cargo_mobile2::android::adb::check_authorized.
func checkAuthorized(out util.CommandOutput) (string, error) {
	if out.ExitCode != 0 && utf8.Valid(out.Stderr) {
		if strings.Contains(string(out.Stderr), "error: device unauthorized") {
			return "", &RunCheckedError{Kind: RunCheckedErrUnauthorized}
		}
	}
	if !utf8.Valid(out.Stdout) {
		return "", &RunCheckedError{Kind: RunCheckedErrInvalidUTF8, Err: invalidUTF8Error{}}
	}
	return strings.TrimSpace(string(out.Stdout)), nil
}
