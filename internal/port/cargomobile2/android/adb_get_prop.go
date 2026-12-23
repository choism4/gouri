// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/adb/get_prop.rs.

package android

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// GetPropErrorKind tags GetPropError.
type GetPropErrorKind int

const (
	GetPropErrLookupFailed GetPropErrorKind = iota
	GetPropErrCommandFailed
)

// GetPropError mirrors cargo_mobile2::android::adb::get_prop::Error.
type GetPropError struct {
	Kind    GetPropErrorKind
	Prop    string
	Command string
	Err     error
}

func (e *GetPropError) Error() string {
	if e.Kind == GetPropErrLookupFailed {
		return fmt.Sprintf("Failed to run `adb shell getprop %s`: %v", e.Prop, e.Err)
	}
	return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Err)
}

func (e *GetPropError) Unwrap() error { return e.Err }

func (e *GetPropError) Report() util.Report {
	if e.Kind == GetPropErrLookupFailed {
		msg := fmt.Sprintf("Failed to run `adb shell getprop %s`", e.Prop)
		if rce, ok := e.Err.(*RunCheckedError); ok {
			return rce.ReportWithMsg(msg)
		}
		return util.ReportError(msg, e.Err)
	}
	return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Err)
}

// GetProp mirrors cargo_mobile2::android::adb::get_prop::get_prop using runner.
func GetProp(runner util.Runner, env *Env, serialNo, prop string) (string, error) {
	cmd := ADBCommand(env, "-s", serialNo, "shell", "getprop", prop)
	cmd.Stdin = util.Inherit
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmd.Unchecked = true
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := runTimed(runner, cmd, adbQueryTimeout)
	if err != nil {
		return "", &GetPropError{Kind: GetPropErrCommandFailed, Command: cmdStr, Err: err}
	}
	val, err := checkAuthorized(out)
	if err != nil {
		return "", &GetPropError{Kind: GetPropErrLookupFailed, Prop: prop, Err: err}
	}
	if out.ExitCode != 0 {
		return "", &GetPropError{
			Kind: GetPropErrLookupFailed,
			Prop: prop,
			Err:  &util.ExitError{Command: cmd, Output: out},
		}
	}
	return val, nil
}
