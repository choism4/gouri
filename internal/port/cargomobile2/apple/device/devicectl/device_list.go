// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/devicectl/device_list.rs.
// All external commands go through util.Runner (never invokes xcrun directly).

package devicectl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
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
	trimmed := bytes.TrimSpace(d.HardwareProperties)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return nil
	}
	seen := make(map[string]bool)
	var hw hardwareProperties
	var hasUDID, hasPlatform, hasProductType, hasCPUType bool
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil
		}
		key, ok := kTok.(string)
		if !ok {
			return nil
		}
		switch key {
		case "udid", "platform", "productType":
			if seen[key] {
				return nil
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return nil
			}
			s, ok := vTok.(string)
			if !ok {
				return nil
			}
			switch key {
			case "udid":
				hw.UDID = s
				hasUDID = true
			case "platform":
				hw.Platform = s
				hasPlatform = true
			case "productType":
				hw.ProductType = s
				hasProductType = true
			}
		case "cpuType":
			if seen[key] {
				return nil
			}
			seen[key] = true
			var rawCPU json.RawMessage
			if err := dec.Decode(&rawCPU); err != nil {
				return nil
			}
			name, ok := decodeStrictLegacyCPUType(rawCPU)
			if !ok {
				return nil
			}
			hw.CPUType.Name = name
			hasCPUType = true
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return nil
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return nil
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil
	}
	if !hasUDID || !hasPlatform || !hasProductType || !hasCPUType {
		return nil
	}
	return &hw
}

func decodeStrictLegacyCPUType(raw []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return "", false
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return "", false
	}
	seen := make(map[string]bool)
	var name string
	hasName := false
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return "", false
		}
		key, ok := kTok.(string)
		if !ok {
			return "", false
		}
		if key == "name" {
			if seen[key] {
				return "", false
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return "", false
			}
			s, ok := vTok.(string)
			if !ok {
				return "", false
			}
			name = s
			hasName = true
		} else {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return "", false
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return "", false
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false
	}
	if !hasName {
		return "", false
	}
	return name, true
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

func decodeStrictDeviceListOutput(data []byte) ([]maybeDeviceListDevice, error) {
	if err := handlebars.ValidateSerdeJSONIgnoreOverflow(data); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if dl, ok := tok.(json.Delim); !ok || dl != '{' {
		return nil, fmt.Errorf("expected object for devicectl device list")
	}
	seenRoot := make(map[string]bool)
	hasResult := false
	var devices []maybeDeviceListDevice
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key")
		}
		if key != "result" {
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
		hasResult = true
		rTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if dl, ok := rTok.(json.Delim); !ok || dl != '{' {
			return nil, fmt.Errorf("expected object for `result`")
		}
		seenRes := make(map[string]bool)
		hasDevices := false
		for dec.More() {
			rkTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			rKey, ok := rkTok.(string)
			if !ok {
				return nil, fmt.Errorf("expected string key in `result`")
			}
			if rKey != "devices" {
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return nil, err
				}
				continue
			}
			if seenRes[rKey] {
				return nil, fmt.Errorf("duplicate field `%s`", rKey)
			}
			seenRes[rKey] = true
			hasDevices = true
			aTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if dl, ok := aTok.(json.Delim); !ok || dl != '[' {
				return nil, fmt.Errorf("expected array for `devices`")
			}
			for dec.More() {
				var rawDev json.RawMessage
				if err := dec.Decode(&rawDev); err != nil {
					return nil, err
				}
				trimmed := bytes.TrimSpace(rawDev)
				if len(trimmed) == 0 || trimmed[0] != '{' {
					return nil, fmt.Errorf("expected object for device entry")
				}
				var dev maybeDeviceListDevice
				if err := json.Unmarshal(trimmed, &dev); err != nil {
					return nil, err
				}
				devices = append(devices, dev)
			}
			endArr, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if dl, ok := endArr.(json.Delim); !ok || dl != ']' {
				return nil, fmt.Errorf("expected end of `devices` array")
			}
		}
		endRes, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if dl, ok := endRes.(json.Delim); !ok || dl != '}' {
			return nil, fmt.Errorf("expected end of `result` object")
		}
		if !hasDevices {
			return nil, fmt.Errorf("missing field `devices`")
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if dl, ok := endObj.(json.Delim); !ok || dl != '}' {
		return nil, fmt.Errorf("expected end of object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON object")
	}
	if !hasResult {
		return nil, fmt.Errorf("missing field `result`")
	}
	return devices, nil
}

// ParseDeviceList parses the JSON file written by `xcrun devicectl list devices --json-output`.
func ParseDeviceList(data []byte) ([]FoundDevice, error) {
	rawDevices, err := decodeStrictDeviceListOutput(data)
	if err != nil {
		return nil, &DeviceListError{Kind: ErrInvalidDeviceList, Cause: err}
	}
	seen := make(map[FoundDevice]struct{})
	var out []FoundDevice
	for i := range rawDevices {
		dev := &rawDevices[i]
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
		fd := FoundDevice{
			ID:     resolved.udid,
			Name:   resolved.name,
			Model:  resolved.productType,
			Arch:   arch,
			Paired: resolved.paired,
		}
		if _, dup := seen[fd]; dup {
			continue
		}
		seen[fd] = struct{}{}
		out = append(out, fd)
	}
	// Match Rust BTreeSet ordering (ID, Name, Model, Arch, Paired).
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
		if a.Arch != b.Arch {
			return a.Arch < b.Arch
		}
		return !a.Paired && b.Paired
	})
	return out, nil
}

// DeviceList mirrors devicectl::device_list using runner and os.TempDir().
func DeviceList(runner util.Runner, env *cm.Env) ([]FoundDevice, error) {
	return DeviceListWithTempDir(runner, env, os.TempDir())
}

// DeviceListWithTempDir mirrors devicectl::device_list using an explicit temp directory.
// Documented safety departure from upstream: creates a private subdirectory per invocation
// and cleans it up on return instead of writing a shared fixed `devicelist.json` path.
func DeviceListWithTempDir(runner util.Runner, env *cm.Env, tempDir string) ([]FoundDevice, error) {
	subDir, err := os.MkdirTemp(tempDir, "gouri-devicectl-*")
	if err != nil {
		return nil, &DeviceListError{Kind: ErrWriteFile, Path: tempDir, Cause: err}
	}
	defer func() { _ = os.RemoveAll(subDir) }()
	jsonOutputPath := filepath.Join(subDir, "devicelist.json")
	if err := os.WriteFile(jsonOutputPath, nil, 0o600); err != nil {
		return nil, &DeviceListError{Kind: ErrWriteFile, Path: jsonOutputPath, Cause: err}
	}
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "devicectl", "list", "devices", "--json-output", jsonOutputPath)
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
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
