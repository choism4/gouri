// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/adb/device_list.rs.

package android

import (
	"fmt"
	"log/slog"
	"regexp"
	"sort"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// AdbDeviceRegex matches `adb devices` rows (exact literal tab separator).
var AdbDeviceRegex = regexp.MustCompile("(?m)^([\\S]{6,100})\t([\\S]{6,100})\\b")

// DeviceListErrorKind tags DeviceListError.
type DeviceListErrorKind int

const (
	DeviceListErrDevicesFailed DeviceListErrorKind = iota
	DeviceListErrModelFailed
	DeviceListErrABIFailed
	DeviceListErrABIInvalid
	DeviceListErrCommandFailed
)

// DeviceListError mirrors cargo_mobile2::android::adb::device_list::Error.
type DeviceListError struct {
	Kind     DeviceListErrorKind
	SerialNo string
	ABI      string
	Command  string
	Err      error
}

func (e *DeviceListError) Error() string {
	switch e.Kind {
	case DeviceListErrDevicesFailed:
		return fmt.Sprintf("Failed to run `adb devices`: %v", e.Err)
	case DeviceListErrModelFailed:
		return fmt.Sprintf("Failed to run `adb -s %s shell getprop ro.product.model`: %v", e.SerialNo, e.Err)
	case DeviceListErrABIFailed:
		return fmt.Sprintf("Failed to run `adb -s %s shell getprop ro.product.cpu.abi`: %v", e.SerialNo, e.Err)
	case DeviceListErrABIInvalid:
		return fmt.Sprintf("%q isn't a valid target ABI.", e.ABI)
	default:
		return fmt.Sprintf("Failed to run %s: %v", e.Command, e.Err)
	}
}

func (e *DeviceListError) Unwrap() error { return e.Err }

func (e *DeviceListError) Report() util.Report {
	const msg = "Failed to detect connected Android devices"
	switch e.Kind {
	case DeviceListErrDevicesFailed:
		if rce, ok := e.Err.(*RunCheckedError); ok {
			return rce.ReportWithMsg("Failed to run `adb devices`")
		}
		return util.ReportError("Failed to run `adb devices`", e.Err)
	case DeviceListErrModelFailed, DeviceListErrABIFailed:
		return util.ReportError(fmt.Sprintf("Failed to run `adb -s %s shell getprop`", e.SerialNo), e.Err)
	case DeviceListErrABIInvalid:
		return util.ReportError(msg, e)
	default:
		return util.ReportError(fmt.Sprintf("Failed to run %s", e.Command), e.Err)
	}
}

// ParseDeviceLine represents a matched (serial, status) row from `adb devices`.
type ParseDeviceLine struct {
	SerialNo string
	Status   ConnectionStatus
}

// ParseDeviceLines parses raw `adb devices` stdout using AdbDeviceRegex.
func ParseDeviceLines(rawList string) []ParseDeviceLine {
	matches := AdbDeviceRegex.FindAllStringSubmatch(rawList, -1)
	out := make([]ParseDeviceLine, 0, len(matches))
	for _, caps := range matches {
		statusStr := caps[2]
		var status ConnectionStatus
		switch statusStr {
		case "device":
			status = StatusConnected
		case "unauthorized":
			status = StatusUnauthorized
		case "offline":
			status = StatusOffline
		case "authorizing":
			status = StatusAuthorizing
		default:
			slog.Warn("cargo-mobile2: unknown device status", "status", statusStr)
			status = StatusOffline
		}
		out = append(out, ParseDeviceLine{SerialNo: caps[1], Status: status})
	}
	return out
}

// DeviceList mirrors cargo_mobile2::android::adb::device_list::device_list using runner.
// Returns sorted deduplicated Device slice matching Rust BTreeSet<Device>.
func DeviceList(runner util.Runner, env *Env, consoleFn EmulatorConsoleFn) ([]Device, error) {
	cmd := ADBCommand(env, "devices")
	cmd.Stdin = util.Discard
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmd.Unchecked = true
	cmdStr := cmd.Program + " devices"
	out, err := runAllowExit(runner, cmd)
	if err != nil {
		return nil, &DeviceListError{Kind: DeviceListErrCommandFailed, Command: cmdStr, Err: err}
	}
	rawList, err := checkAuthorized(out)
	if err != nil {
		return nil, &DeviceListError{Kind: DeviceListErrDevicesFailed, Err: err}
	}
	rows := ParseDeviceLines(rawList)
	devices := make([]Device, 0, len(rows))
	defaultTarget := DefaultTarget()
	for _, row := range rows {
		if row.Status == StatusConnected {
			model, err := GetProp(runner, env, row.SerialNo, "ro.product.model")
			if err != nil {
				return nil, &DeviceListError{Kind: DeviceListErrModelFailed, SerialNo: row.SerialNo, Err: err}
			}
			name, err := DeviceName(runner, env, row.SerialNo, consoleFn)
			if err != nil {
				name = model
			}
			abi, err := GetProp(runner, env, row.SerialNo, "ro.product.cpu.abi")
			if err != nil {
				return nil, &DeviceListError{Kind: DeviceListErrABIFailed, SerialNo: row.SerialNo, Err: err}
			}
			target, ok := ForABI(abi)
			if !ok {
				return nil, &DeviceListError{Kind: DeviceListErrABIInvalid, ABI: abi}
			}
			devices = append(devices, newDevice(row.SerialNo, name, model, target, row.Status))
		} else {
			name, err := DeviceName(runner, env, row.SerialNo, consoleFn)
			if err != nil {
				name = "unknown"
			}
			devices = append(devices, newDevice(row.SerialNo, name, "unknown", defaultTarget, row.Status))
		}
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Less(devices[j]) })
	// Dedup matching BTreeSet<Device>.
	dedup := devices[:0]
	for _, d := range devices {
		if len(dedup) == 0 || !dedup[len(dedup)-1].Equal(d) {
			dedup = append(dedup, d)
		}
	}
	return dedup, nil
}

// DoctorAndroidDevices returns a provider suitable for doctor/section.CheckDeviceList.
func DoctorAndroidDevices(runner util.Runner, env *Env, consoleFn EmulatorConsoleFn) func() ([]string, error) {
	return func() ([]string, error) {
		devices, err := DeviceList(runner, env, consoleFn)
		if err != nil {
			return nil, err
		}
		out := make([]string, len(devices))
		for i, d := range devices {
			out[i] = d.String()
		}
		return out, nil
	}
}
