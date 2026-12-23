// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/adb/mod.rs.

package android

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// ADBCommand mirrors cargo_mobile2::android::adb::adb.
func ADBCommand(env *Env, args ...string) util.Command {
	return util.Command{
		Program: util.PrefixPathForOS(env.PlatformToolsPath(), "adb", env.goos),
		Args:    args,
		Env:     env.ExplicitEnv(),
	}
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

// runAllowExit runs cmd through util.RunCommand and unwraps *util.ExitError so
// adb callers can inspect non-zero stdout/stderr (e.g. checkAuthorized, pidof, bootanim).
func runAllowExit(runner util.Runner, cmd util.Command) (util.CommandOutput, error) {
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
