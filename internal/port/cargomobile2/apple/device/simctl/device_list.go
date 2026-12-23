// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/simctl/device_list.rs.
// All external commands go through util.Runner (never invokes xcrun directly).

package simctl

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// DeviceListErrorKind tags DeviceListError.
type DeviceListErrorKind int

const (
	ErrDetectionFailed DeviceListErrorKind = iota
	ErrInvalidDeviceList
)

// DeviceListError mirrors cargo_mobile2::apple::device::simctl::device_list::DeviceListError.
type DeviceListError struct {
	Kind    DeviceListErrorKind
	Command string
	Cause   error
}

func (e *DeviceListError) Error() string {
	switch e.Kind {
	case ErrDetectionFailed:
		return fmt.Sprintf("Failed to request device list from `%s`: %v", e.Command, e.Cause)
	case ErrInvalidDeviceList:
		return fmt.Sprintf("`simctl list` returned an invalid JSON: %v", e.Cause)
	default:
		return "simctl device list error"
	}
}

func (e *DeviceListError) Unwrap() error { return e.Cause }

func (e *DeviceListError) Report() util.Report {
	return util.ReportError("Failed to detect connected iOS simulators", e)
}

type outputDevice struct {
	Name string `json:"name"`
	UDID string `json:"udid"`
}

type deviceListOutput struct {
	Devices map[string][]outputDevice `json:"devices"`
}

// ParseDeviceList parses JSON stdout from `xcrun simctl list --json devices available`.
func ParseDeviceList(stdout []byte) ([]Device, error) {
	var parsed deviceListOutput
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: err}
	}
	if parsed.Devices == nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: fmt.Errorf("missing or null field `devices`")}
	}
	seen := make(map[Device]struct{})
	var devices []Device
	for key, list := range parsed.Devices {
		var platform Platform
		var version string
		if _, v, ok := strings.Cut(key, "iOS-"); ok {
			platform = PlatformIOS
			version = strings.ReplaceAll(v, "-", ".")
		} else if _, v, ok := strings.Cut(key, "xrOS-"); ok {
			platform = PlatformXrOS
			version = strings.ReplaceAll(v, "-", ".")
		} else {
			continue
		}
		for _, item := range list {
			d := Device{
				Name:      item.Name,
				UDID:      item.UDID,
				Platform:  platform,
				OSVersion: version,
			}
			if _, dup := seen[d]; dup {
				continue
			}
			seen[d] = struct{}{}
			devices = append(devices, d)
		}
	}
	// Match Rust BTreeSet ordering (Name, UDID, Platform, OSVersion).
	sort.Slice(devices, func(i, j int) bool {
		a, b := devices[i], devices[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.UDID != b.UDID {
			return a.UDID < b.UDID
		}
		if a.Platform != b.Platform {
			return a.Platform < b.Platform
		}
		return a.OSVersion < b.OSVersion
	})
	return devices, nil
}

// DeviceList mirrors simctl::device_list using runner.
func DeviceList(runner util.Runner, env *cm.Env) ([]Device, error) {
	cmd := util.Command{
		Program: "xcrun",
		Args:    []string{"simctl", "list", "--json", "devices", "available"},
		Env:     env.ExplicitEnv(),
	}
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
	return ParseDeviceList(out.Stdout)
}
