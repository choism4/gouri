// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/adb/device_name.rs.

package android

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var bluetoothNameRegex = regexp.MustCompile(`\bname: (?P<name>.*)`)

// DeviceNameErrorKind tags DeviceNameError.
type DeviceNameErrorKind int

const (
	DeviceNameErrEmuFailed DeviceNameErrorKind = iota
	DeviceNameErrGetPropFailed
	DeviceNameErrDumpsysFailed
	DeviceNameErrNotMatched
	DeviceNameErrCommandFailed
)

// DeviceNameError mirrors cargo_mobile2::android::adb::device_name::Error.
type DeviceNameError struct {
	Kind    DeviceNameErrorKind
	Command string
	Err     error
}

func (e *DeviceNameError) Error() string {
	switch e.Kind {
	case DeviceNameErrEmuFailed:
		return fmt.Sprintf("Failed to run `adb emu avd name`: %v", e.Err)
	case DeviceNameErrGetPropFailed:
		return e.Err.Error()
	case DeviceNameErrDumpsysFailed:
		return fmt.Sprintf("Failed to run `adb shell dumpsys bluetooth_manager`: %v", e.Err)
	case DeviceNameErrNotMatched:
		return "Name regex didn't match anything."
	default:
		return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Err)
	}
}

func (e *DeviceNameError) Unwrap() error { return e.Err }

func (e *DeviceNameError) Report() util.Report {
	switch e.Kind {
	case DeviceNameErrEmuFailed:
		if rce, ok := e.Err.(*RunCheckedError); ok {
			return rce.ReportWithMsg("Failed to run `adb emu avd name`")
		}
		return util.ReportError("Failed to run `adb emu avd name`", e.Err)
	case DeviceNameErrGetPropFailed:
		if r, ok := e.Err.(util.Reportable); ok {
			return r.Report()
		}
		return util.ReportError("Failed to get device name", e.Err)
	case DeviceNameErrDumpsysFailed:
		if rce, ok := e.Err.(*RunCheckedError); ok {
			return rce.ReportWithMsg("Failed to run `adb shell dumpsys bluetooth_manager`")
		}
		return util.ReportError("Failed to run `adb shell dumpsys bluetooth_manager`", e.Err)
	case DeviceNameErrNotMatched:
		return util.ReportError("Failed to get device name", e)
	default:
		return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Err)
	}
}

// EmulatorConsoleFn is an injectable fallback for emulator TCP console queries
// (so tests never connect to real localhost ports).
type EmulatorConsoleFn func(port uint16) (string, bool)

// DeviceName mirrors cargo_mobile2::android::adb::device_name::device_name using runner.
// If consoleFn is nil, the emulator console TCP fallback is skipped.
func DeviceName(runner util.Runner, env *Env, serialNo string, consoleFn EmulatorConsoleFn) (string, error) {
	if strings.HasPrefix(serialNo, "emulator") {
		cmd := ADBCommand(env, "-s", serialNo, "emu", "avd", "name")
		cmd.Stdin = util.Discard
		cmd.Stdout = util.Capture
		cmd.Stderr = util.Capture
		cmd.Unchecked = true
		cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
		out, err := runTimed(runner, cmd, adbQueryTimeout)
		if err != nil {
			return "", &DeviceNameError{Kind: DeviceNameErrCommandFailed, Command: cmdStr, Err: err}
		}
		stdout, err := checkAuthorized(out)
		if err != nil {
			return "", &DeviceNameError{Kind: DeviceNameErrEmuFailed, Err: err}
		}
		if out.ExitCode != 0 {
			return "", &DeviceNameError{Kind: DeviceNameErrEmuFailed, Err: &util.ExitError{Command: cmd, Output: out}}
		}
		name := strings.TrimSpace(strings.SplitN(stdout, "\n", 2)[0])
		if name == "" {
			if strings.HasPrefix(serialNo, "emulator-") && consoleFn != nil {
				portStr := strings.TrimPrefix(serialNo, "emulator-")
				if port, err := strconv.ParseUint(portStr, 10, 16); err == nil {
					if cname, ok := consoleFn(uint16(port)); ok && cname != "" {
						return cname, nil
					}
				}
			}
			val, err := GetProp(runner, env, serialNo, "ro.boot.qemu.avd_name")
			if err != nil {
				return "", &DeviceNameError{Kind: DeviceNameErrGetPropFailed, Err: err}
			}
			return val, nil
		}
		return name, nil
	}

	cmd := ADBCommand(env, "-s", serialNo, "shell", "dumpsys", "bluetooth_manager")
	cmd.Stdin = util.Discard
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmd.Unchecked = true
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := runTimed(runner, cmd, adbQueryTimeout)
	if err != nil {
		return "", &DeviceNameError{Kind: DeviceNameErrCommandFailed, Command: cmdStr, Err: err}
	}
	stdout, err := checkAuthorized(out)
	if err != nil {
		return "", &DeviceNameError{Kind: DeviceNameErrDumpsysFailed, Err: err}
	}
	if out.ExitCode != 0 {
		return "", &DeviceNameError{Kind: DeviceNameErrDumpsysFailed, Err: &util.ExitError{Command: cmd, Output: out}}
	}
	caps := bluetoothNameRegex.FindStringSubmatch(stdout)
	if caps == nil {
		return "", &DeviceNameError{Kind: DeviceNameErrNotMatched}
	}
	return caps[bluetoothNameRegex.SubexpIndex("name")], nil
}

// ParseEmulatorConsoleResponse filters "OK" and "Android Console" lines matching
// device_name_from_emulator_console in upstream src/android/adb/device_name.rs.
func ParseEmulatorConsoleResponse(buf string) (string, bool) {
	var parts []string
	normalized := strings.ReplaceAll(buf, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		if strings.Contains(line, "OK") || strings.Contains(line, "Android Console") {
			continue
		}
		parts = append(parts, line)
	}
	name := strings.TrimSpace(strings.Join(parts, ""))
	if name == "" {
		return "", false
	}
	return name, true
}
