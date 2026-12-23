// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/ios_deploy/device_list.rs.
// All external commands go through util.Runner (never invokes ios-deploy directly).

package ios_deploy

import (
	"fmt"
	"log/slog"
	"sort"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// FoundDevice holds raw device fields parsed from ios-deploy before target lookup.
type FoundDevice struct {
	ID    string
	Name  string
	Model string
	Arch  string
}

// DeviceListErrorKind tags DeviceListError.
type DeviceListErrorKind int

const (
	ErrDetectionFailed DeviceListErrorKind = iota
	ErrArchInvalid
)

// DeviceListError mirrors cargo_mobile2::apple::device::ios_deploy::DeviceListError.
type DeviceListError struct {
	Kind    DeviceListErrorKind
	Command string
	Arch    string
	Cause   error
}

func (e *DeviceListError) Error() string {
	switch e.Kind {
	case ErrDetectionFailed:
		return fmt.Sprintf("Failed to request device list from `%s`: %v", e.Command, e.Cause)
	case ErrArchInvalid:
		return fmt.Sprintf("%q isn't a valid target arch.", e.Arch)
	default:
		return "ios-deploy device list error"
	}
}

func (e *DeviceListError) Unwrap() error { return e.Cause }

func (e *DeviceListError) Report() util.Report {
	return util.ReportError("Failed to detect connected iOS devices", e)
}

// ParseDeviceList parses concatenated JSON events emitted by `ios-deploy --detect --json`.
// validateArch checks that modelArch resolves to a known target arch.
func ParseDeviceList(stdout []byte, validateArch func(arch string) bool) ([]FoundDevice, error) {
	events := parseEventList(string(stdout))
	seen := make(map[FoundDevice]struct{})
	var out []FoundDevice
	for _, ev := range events {
		info := ev.deviceInfo()
		if info == nil {
			continue
		}
		if validateArch != nil && !validateArch(info.ModelArch) {
			return nil, &DeviceListError{Kind: ErrArchInvalid, Arch: info.ModelArch}
		}
		fd := FoundDevice{
			ID:    info.DeviceIdentifier,
			Name:  info.DeviceName,
			Model: info.ModelName,
			Arch:  info.ModelArch,
		}
		if _, dup := seen[fd]; dup {
			continue
		}
		seen[fd] = struct{}{}
		out = append(out, fd)
	}
	// Match Rust BTreeSet ordering (ID, Name, Model, Arch).
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.Arch < b.Arch
	})
	return out, nil
}

// DeviceList mirrors ios_deploy::device_list using runner.
func DeviceList(runner util.Runner, env *cm.Env, validateArch func(arch string) bool) ([]FoundDevice, error) {
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "ios-deploy", "--detect", "--timeout", "1", "--json", "--no-wifi")
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &DeviceListError{
			Kind:    ErrDetectionFailed,
			Command: fmt.Sprintf("%s %v", cmd.Program, cmd.Args),
			Cause:   err,
		}
	}
	if len(out.Stdout) == 0 && len(out.Stderr) == 0 {
		// Upstream log message preserved verbatim (logged in Ok branch).
		slog.Info("device detection returned a non-zero exit code, but stdout and stderr are both empty; interpreting as a successful run with no devices connected")
		return nil, nil
	}
	return ParseDeviceList(out.Stdout, validateArch)
}
