// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/devicectl/device_list.rs.
// All external commands go through util.Runner (never invokes xcrun directly).

package devicectl

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// cpuTypeARM64 is mach-o CPU_TYPE_ARM64 (CPU_TYPE_ARM | CPU_ARCH_ABI64).
const cpuTypeARM64 int64 = 0x0100_000C

// FoundDevice holds raw device fields parsed from devicectl before target lookup.
type FoundDevice struct {
	ID     string
	Name   string
	Model  string
	Arch   string
	Paired bool
}

// DeviceListErrorKind tags DeviceListError.
type DeviceListErrorKind int

const (
	ErrDetectionFailed DeviceListErrorKind = iota
	ErrInvalidDeviceList
	ErrReadFile
	ErrWriteFile
)

// DeviceListError mirrors cargo_mobile2::apple::device::devicectl::device_list::DeviceListError.
type DeviceListError struct {
	Kind    DeviceListErrorKind
	Command string
	Path    string
	Cause   error
}

func (e *DeviceListError) Error() string {
	switch e.Kind {
	case ErrDetectionFailed:
		return fmt.Sprintf("Failed to request device list from `%s`: %v", e.Command, e.Cause)
	case ErrInvalidDeviceList:
		// Upstream copy-paste quirk preserved verbatim (says `simctl list`).
		return fmt.Sprintf("`simctl list` returned an invalid JSON: %v", e.Cause)
	case ErrReadFile:
		return fmt.Sprintf("Failed to read file %q: %v", e.Path, e.Cause)
	case ErrWriteFile:
		return fmt.Sprintf("Failed to write file %q: %v", e.Path, e.Cause)
	default:
		return "devicectl device list error"
	}
}

func (e *DeviceListError) Unwrap() error { return e.Cause }

func (e *DeviceListError) Report() util.Report {
	// Upstream copy-paste quirk preserved verbatim (says "simulators").
	return util.ReportError("Failed to detect connected iOS simulators", e)
}

type deviceProperties struct {
	Name *string `json:"name"`
}

type cpuType struct {
	Name string `json:"name"`
}

type hardwareProperties struct {
	UDID        string  `json:"udid"`
	Platform    string  `json:"platform"`
	ProductType string  `json:"productType"`
	CPUType     cpuType `json:"cpuType"`
}

type connectionProperties struct {
	PairingState *string `json:"pairingState"`
	TunnelState  *string `json:"tunnelState"`
}

type propertiesConnection struct {
	PairingState *string `json:"pairingState"`
	State        *string `json:"state"`
}

type propertiesCPUType struct {
	Type *int64 `json:"type"`
}

type propertiesHardware struct {
	UDID        *string            `json:"udid"`
	Platform    *string            `json:"platform"`
	ProductType *string            `json:"productType"`
	CPUType     *propertiesCPUType `json:"cpuType"`
}

type propertiesState struct {
	Name *string `json:"name"`
}

// properties represents the Xcode 27+ consolidated `properties` dictionary.
type properties struct {
	Connection *propertiesConnection `json:"connection"`
	Hardware   *propertiesHardware   `json:"hardware"`
	State      *propertiesState      `json:"state"`
}

type maybeDeviceListDevice struct {
	ConnectionProperties *connectionProperties `json:"connectionProperties"`
	DeviceProperties     *deviceProperties     `json:"deviceProperties"`
	HardwareProperties   json.RawMessage       `json:"hardwareProperties"`
	Properties           *properties           `json:"properties"`
	VisibilityClass      *string               `json:"visibilityClass"`
}

type resolvedDevice struct {
	name        string
	udid        string
	platform    string
	productType string
	paired      bool
	arm64       bool
}

func (d *maybeDeviceListDevice) connection() *propertiesConnection {
	if d.Properties == nil {
		return nil
	}
	return d.Properties.Connection
}

func (d *maybeDeviceListDevice) legacyHardware() *hardwareProperties {
	if len(d.HardwareProperties) == 0 || string(d.HardwareProperties) == "null" {
		return nil
	}
	var hw hardwareProperties
	if err := json.Unmarshal(d.HardwareProperties, &hw); err != nil {
		return nil
	}
	// Mirror serde strictness: all 4 fields are required in Rust HardwareProperties.
	if hw.UDID == "" && hw.Platform == "" && hw.ProductType == "" && hw.CPUType.Name == "" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(d.HardwareProperties, &raw); err != nil {
		return nil
	}
	if _, ok := raw["udid"]; !ok {
		return nil
	}
	if _, ok := raw["platform"]; !ok {
		return nil
	}
	if _, ok := raw["productType"]; !ok {
		return nil
	}
	cpuRaw, ok := raw["cpuType"]
	if !ok {
		return nil
	}
	var cpuMap map[string]json.RawMessage
	if err := json.Unmarshal(cpuRaw, &cpuMap); err != nil {
		return nil
	}
	if _, ok := cpuMap["name"]; !ok {
		return nil
	}
	return &hw
}

func (d *maybeDeviceListDevice) hardware() *propertiesHardware {
	if d.Properties == nil {
		return nil
	}
	return d.Properties.Hardware
}

func (d *maybeDeviceListDevice) tunnelState() *string {
	if d.ConnectionProperties != nil && d.ConnectionProperties.TunnelState != nil {
		return d.ConnectionProperties.TunnelState
	}
	if c := d.connection(); c != nil {
		return c.State
	}
	return nil
}

func (d *maybeDeviceListDevice) resolve() *resolvedDevice {
	var name *string
	if d.DeviceProperties != nil && d.DeviceProperties.Name != nil {
		name = d.DeviceProperties.Name
	} else if d.Properties != nil && d.Properties.State != nil {
		name = d.Properties.State.Name
	}
	if name == nil {
		return nil
	}

	lhw := d.legacyHardware()
	hw := d.hardware()

	var udid *string
	if lhw != nil {
		udid = &lhw.UDID
	} else if hw != nil {
		udid = hw.UDID
	}
	if udid == nil {
		return nil
	}

	var platform *string
	if lhw != nil {
		platform = &lhw.Platform
	} else if hw != nil {
		platform = hw.Platform
	}
	if platform == nil {
		return nil
	}

	var productType *string
	if lhw != nil {
		productType = &lhw.ProductType
	} else if hw != nil {
		productType = hw.ProductType
	}
	if productType == nil {
		return nil
	}

	arm64 := false
	if lhw != nil {
		arm64 = strings.HasPrefix(lhw.CPUType.Name, "arm64")
	} else if hw != nil && hw.CPUType != nil && hw.CPUType.Type != nil {
		arm64 = *hw.CPUType.Type == cpuTypeARM64
	}

	var pairingState *string
	if d.ConnectionProperties != nil && d.ConnectionProperties.PairingState != nil {
		pairingState = d.ConnectionProperties.PairingState
	} else if c := d.connection(); c != nil {
		pairingState = c.PairingState
	}
	paired := pairingState != nil && *pairingState == "paired"

	return &resolvedDevice{
		name:        *name,
		udid:        *udid,
		platform:    *platform,
		productType: *productType,
		paired:      paired,
		arm64:       arm64,
	}
}

type deviceListResult struct {
	Devices []maybeDeviceListDevice `json:"devices"`
}

type deviceListOutput struct {
	Result *deviceListResult `json:"result"`
}

// ParseDeviceList parses the JSON file written by `xcrun devicectl list devices --json-output`.
func ParseDeviceList(data []byte) ([]FoundDevice, error) {
	var parsed deviceListOutput
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: err}
	}
	if parsed.Result == nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: fmt.Errorf("missing field `result`")}
	}
	if parsed.Result.Devices == nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: fmt.Errorf("missing or null field `devices`")}
	}
	var out []FoundDevice
	for i := range parsed.Result.Devices {
		dev := &parsed.Result.Devices[i]
		if ts := dev.tunnelState(); ts != nil && *ts == "unavailable" {
			continue
		}
		// Xcode 27+ includes simulators in `devicectl list devices`; those are listed via simctl instead.
		if dev.VisibilityClass != nil && *dev.VisibilityClass == "simulators" {
			continue
		}
		resolved := dev.resolve()
		if resolved == nil {
			slog.Warn("skipping device, missing device or hardware properties")
			continue
		}
		if !strings.Contains(resolved.platform, "iOS") && !strings.Contains(resolved.platform, "xrOS") {
			continue
		}
		arch := "x86_64"
		if resolved.arm64 {
			arch = "arm64"
		}
		out = append(out, FoundDevice{
			ID:     resolved.udid,
			Name:   resolved.name,
			Model:  resolved.productType,
			Arch:   arch,
			Paired: resolved.paired,
		})
	}
	return out, nil
}

// DeviceList mirrors devicectl::device_list using runner and os.TempDir().
func DeviceList(runner util.Runner, env *cm.Env) ([]FoundDevice, error) {
	return DeviceListWithTempDir(runner, env, os.TempDir())
}

// DeviceListWithTempDir mirrors devicectl::device_list using an explicit temp directory.
func DeviceListWithTempDir(runner util.Runner, env *cm.Env, tempDir string) ([]FoundDevice, error) {
	jsonOutputPath := filepath.Join(tempDir, "devicelist.json")
	if err := os.WriteFile(jsonOutputPath, nil, 0o644); err != nil {
		return nil, &DeviceListError{Kind: ErrWriteFile, Path: jsonOutputPath, Cause: err}
	}
	cmd := util.Command{
		Program: "xcrun",
		Args:    []string{"devicectl", "list", "devices", "--json-output", jsonOutputPath},
		Env:     env.ExplicitEnv(),
	}
	if _, err := util.RunCommand(runner, cmd); err != nil {
		return nil, &DeviceListError{
			Kind:    ErrDetectionFailed,
			Command: fmt.Sprintf("%s %v", cmd.Program, cmd.Args),
			Cause:   err,
		}
	}
	contents, err := os.ReadFile(jsonOutputPath)
	if err != nil {
		return nil, &DeviceListError{Kind: ErrReadFile, Path: jsonOutputPath, Cause: err}
	}
	return ParseDeviceList(contents)
}
