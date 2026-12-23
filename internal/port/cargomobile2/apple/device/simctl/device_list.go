// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/simctl/device_list.rs.
// All external commands go through util.Runner (never invokes xcrun directly).

package simctl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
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

// decodeStrictDeviceList mirrors serde_json::from_str::<DeviceListOutput>:
//   - requires non-null `devices` object
//   - validates ALL runtime keys (including watchOS/tvOS) before platform filtering
//   - rejects null/missing/wrong-type/wrong-case `name` and `udid`, and duplicate keys
func decodeStrictDeviceList(data []byte) (map[string][]outputDevice, error) {
	// Validate full JSON syntax using serde_json rules (rejects lone surrogates,
	// raw control chars, non-finite numbers like 2e999, trailing commas, etc.).
	if err := handlebars.ValidateSerdeJSONIgnoreOverflow(data); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("expected object for simctl device list")
	}
	seenRoot := make(map[string]bool)
	var devices map[string][]outputDevice
	hasDevices := false
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key")
		}
		if key != "devices" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		if seenRoot[key] {
			return nil, fmt.Errorf("duplicate field `%s`", key)
		}
		seenRoot[key] = true
		hasDevices = true
		mTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if d, ok := mTok.(json.Delim); !ok || d != '{' {
			return nil, fmt.Errorf("expected object for `devices`")
		}
		devices = make(map[string][]outputDevice)
		for dec.More() {
			rtTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			rtKey, ok := rtTok.(string)
			if !ok {
				return nil, fmt.Errorf("expected string runtime key")
			}
			if _, dup := devices[rtKey]; dup {
				return nil, fmt.Errorf("duplicate key `%s` in `devices`", rtKey)
			}
			aTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if d, ok := aTok.(json.Delim); !ok || d != '[' {
				return nil, fmt.Errorf("expected array for runtime `%s`", rtKey)
			}
			var items []outputDevice
			for dec.More() {
				item, err := decodeStrictOutputDevice(dec)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			endArr, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if d, ok := endArr.(json.Delim); !ok || d != ']' {
				return nil, fmt.Errorf("expected end of array for runtime `%s`", rtKey)
			}
			devices[rtKey] = items
		}
		endMap, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if d, ok := endMap.(json.Delim); !ok || d != '}' {
			return nil, fmt.Errorf("expected end of `devices` object")
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := endObj.(json.Delim); !ok || d != '}' {
		return nil, fmt.Errorf("expected end of object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON object")
	}
	if !hasDevices {
		return nil, fmt.Errorf("missing field `devices`")
	}
	return devices, nil
}

func decodeStrictOutputDevice(dec *json.Decoder) (outputDevice, error) {
	tok, err := dec.Token()
	if err != nil {
		return outputDevice{}, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return outputDevice{}, fmt.Errorf("expected object for simulator device")
	}
	seen := make(map[string]bool)
	var item outputDevice
	var hasName, hasUDID bool
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return outputDevice{}, err
		}
		key, ok := kTok.(string)
		if !ok {
			return outputDevice{}, fmt.Errorf("expected string key")
		}
		switch key {
		case "name":
			if seen[key] {
				return outputDevice{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return outputDevice{}, err
			}
			s, ok := vTok.(string)
			if !ok {
				return outputDevice{}, fmt.Errorf("expected string for `name`")
			}
			item.Name = s
			hasName = true
		case "udid":
			if seen[key] {
				return outputDevice{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return outputDevice{}, err
			}
			s, ok := vTok.(string)
			if !ok {
				return outputDevice{}, fmt.Errorf("expected string for `udid`")
			}
			item.UDID = s
			hasUDID = true
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return outputDevice{}, err
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return outputDevice{}, err
	}
	if d, ok := endObj.(json.Delim); !ok || d != '}' {
		return outputDevice{}, fmt.Errorf("expected end of simulator device object")
	}
	if !hasName {
		return outputDevice{}, fmt.Errorf("missing field `name`")
	}
	if !hasUDID {
		return outputDevice{}, fmt.Errorf("missing field `udid`")
	}
	return item, nil
}

// ParseDeviceList parses JSON stdout from `xcrun simctl list --json devices available`.
func ParseDeviceList(stdout []byte) ([]Device, error) {
	parsedDevices, err := decodeStrictDeviceList(stdout)
	if err != nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: err}
	}
	seen := make(map[Device]struct{})
	var devices []Device
	for key, list := range parsedDevices {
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
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "simctl", "list", "--json", "devices", "available")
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
	return ParseDeviceList(out.Stdout)
}
