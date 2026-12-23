// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/mod.rs.
// All external commands go through util.Runner.

package device

import (
	"fmt"
	"io"
	"os"
	"sort"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device/devicectl"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device/ios_deploy"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device/simctl"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Simulator mirrors `pub use simctl::Device as Simulator;`.
type Simulator = simctl.Device

// RunErrorKind tags RunError.
type RunErrorKind int

const (
	ErrBuildFailed RunErrorKind = iota
	ErrArchiveFailed
	ErrExportFailed
	ErrIPAMissing
	ErrUnzipFailed
	ErrDeployFailed
)

// RunError mirrors cargo_mobile2::apple::device::RunError.
type RunError struct {
	Kind  RunErrorKind
	Old   string
	New   string
	Msg   string
	Cause error
}

func (e *RunError) Error() string {
	switch e.Kind {
	case ErrBuildFailed, ErrArchiveFailed, ErrExportFailed:
		return e.Cause.Error()
	case ErrIPAMissing:
		return fmt.Sprintf("IPA appears to be missing. Not found at either %s or %s", e.Old, e.New)
	case ErrUnzipFailed:
		return fmt.Sprintf("Failed to unzip IPA archive: %v", e.Cause)
	case ErrDeployFailed:
		return e.Msg
	default:
		return "apple device run error"
	}
}

func (e *RunError) Unwrap() error { return e.Cause }

func (e *RunError) Report() util.Report {
	switch e.Kind {
	case ErrBuildFailed, ErrArchiveFailed, ErrExportFailed:
		if r, ok := e.Cause.(util.Reportable); ok {
			return r.Report()
		}
		return util.ReportError("Failed to deploy app", e.Cause)
	case ErrIPAMissing:
		return util.ReportError("IPA appears to be missing", fmt.Sprintf("Not found at either %q or %q", e.Old, e.New))
	case ErrUnzipFailed:
		return util.ReportError("Failed to unzip archive", e.Cause)
	case ErrDeployFailed:
		return util.ReportError("Failed to deploy app", e.Msg)
	default:
		return util.ReportError("Failed to deploy app", e.Error())
	}
}

// DeviceKind mirrors cargo_mobile2::apple::device::DeviceKind.
type DeviceKind int

const (
	DeviceKindSimulator DeviceKind = iota
	DeviceKindIOSDeployDevice
	DeviceKindDeviceCtlDevice
)

// TargetInfo carries target metadata without importing package apple.
type TargetInfo struct {
	Key    string
	Triple string
	Arch   string
	SDK    string
}

// TargetOps performs build/archive/export for a Device.
// apple.Target satisfies this adapter via a small wrapper in package apple.
type TargetOps interface {
	Build(runner util.Runner, dev *Device, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, profile cm.Profile, allowProvisioningUpdates bool) error
	Archive(runner util.Runner, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, profile cm.Profile, newVersion *string, allowProvisioningUpdates bool) error
	Export(runner util.Runner, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, allowProvisioningUpdates bool) error
}

// Device mirrors cargo_mobile2::apple::device::Device.
type Device struct {
	id     string
	name   string
	model  string
	target TargetInfo
	kind   DeviceKind
	paired bool
}

// NewDevice mirrors Device::new (defaults paired to true).
func NewDevice(id, name, model string, target TargetInfo, kind DeviceKind) Device {
	return Device{
		id:     id,
		name:   name,
		model:  model,
		target: target,
		kind:   kind,
		paired: true,
	}
}

// WithPaired mirrors Device::paired.
func (d Device) WithPaired(paired bool) Device {
	d.paired = paired
	return d
}

func (d Device) String() string {
	return fmt.Sprintf("%s (%s)", d.name, d.model)
}

func (d Device) Target() TargetInfo { return d.target }
func (d Device) Name() string       { return d.name }
func (d Device) Model() string      { return d.model }
func (d Device) ID() string         { return d.id }
func (d Device) Kind() DeviceKind   { return d.kind }
func (d Device) IsPaired() bool     { return d.paired }

// DeviceFromSimulator mirrors `From<simctl::Device> for AppleDevice`.
func DeviceFromSimulator(sim Simulator, goarch string, lookupTarget func(arch string) (TargetInfo, bool)) (Device, error) {
	arch := simctl.SimulatorArchForHost(goarch)
	t, ok := lookupTarget(arch)
	if !ok {
		return Device{}, fmt.Errorf("invalid simulator target arch %q", arch)
	}
	return NewDevice(sim.UDID, sim.Name, "", t, DeviceKindSimulator), nil
}

// Run mirrors Device::run using runner and TargetOps, waiting for the final child handle.
func (d Device) Run(runner util.Runner, goos string, ops TargetOps, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, nonInteractive bool, profile cm.Profile, out io.Writer) error {
	h, err := d.RunWithTempDirHandle(runner, goos, ops, cfg, env, noiseLevel, nonInteractive, profile, os.TempDir(), out)
	if err != nil {
		return err
	}
	if h != nil {
		if _, err := h.Wait(); err != nil {
			return &RunError{Kind: ErrDeployFailed, Msg: err.Error(), Cause: err}
		}
	}
	return nil
}

// RunHandle mirrors Device::run returning the live handle of the final process
// (matches device/mod.rs:131-211). Returns (nil, nil) only when runner does not
// implement util.Executor (legacy synchronous Runner fakes).
func (d Device) RunHandle(runner util.Runner, goos string, ops TargetOps, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, nonInteractive bool, profile cm.Profile, out io.Writer) (*util.Handle, error) {
	return d.RunWithTempDirHandle(runner, goos, ops, cfg, env, noiseLevel, nonInteractive, profile, os.TempDir(), out)
}

// RunWithTempDir mirrors Device::run using an explicit temp dir and waiting for completion.
func (d Device) RunWithTempDir(runner util.Runner, goos string, ops TargetOps, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, nonInteractive bool, profile cm.Profile, tempDir string, out io.Writer) error {
	h, err := d.RunWithTempDirHandle(runner, goos, ops, cfg, env, noiseLevel, nonInteractive, profile, tempDir, out)
	if err != nil {
		return err
	}
	if h != nil {
		if _, err := h.Wait(); err != nil {
			return &RunError{Kind: ErrDeployFailed, Msg: err.Error(), Cause: err}
		}
	}
	return nil
}

// RunWithTempDirHandle mirrors Device::run returning the live handle of the final process.
func (d Device) RunWithTempDirHandle(runner util.Runner, goos string, ops TargetOps, cfg *config.Config, env *cm.Env, noiseLevel cm.NoiseLevel, nonInteractive bool, profile cm.Profile, tempDir string, out io.Writer) (*util.Handle, error) {
	if out != nil {
		_, _ = fmt.Fprintln(out, "Building app...")
	}
	if err := ops.Build(runner, &d, cfg, env, noiseLevel, profile, true); err != nil {
		return nil, &RunError{Kind: ErrBuildFailed, Cause: err}
	}
	if out != nil {
		_, _ = fmt.Fprintln(out, "Archiving app...")
	}
	if err := ops.Archive(runner, cfg, env, noiseLevel, profile, nil, false); err != nil {
		return nil, &RunError{Kind: ErrArchiveFailed, Cause: err}
	}

	if d.kind == DeviceKindSimulator {
		h, err := simctl.RunHandle(runner, cfg, env, nonInteractive, noiseLevel, d.id, out)
		if err != nil {
			return nil, &RunError{Kind: ErrDeployFailed, Msg: err.Error(), Cause: err}
		}
		return h, nil
	}

	if out != nil {
		_, _ = fmt.Fprintln(out, "Exporting app...")
	}
	if err := ops.Export(runner, cfg, env, noiseLevel, true); err != nil {
		return nil, &RunError{Kind: ErrExportFailed, Cause: err}
	}
	if out != nil {
		_, _ = fmt.Fprintln(out, "Extracting IPA...")
	}

	ipaPath, err := cfg.IpaPath()
	if err != nil {
		if missing, ok := err.(*config.IpaMissingError); ok {
			return nil, &RunError{Kind: ErrIPAMissing, Old: missing.Old, New: missing.New}
		}
		return nil, &RunError{Kind: ErrIPAMissing, Old: err.Error(), New: err.Error()}
	}
	exportDir := cfg.ExportDir()
	unzipArgs := []string{}
	// Upstream quirk preserved: passes -q when noise_level.pedantic().
	if noiseLevel.Pedantic() {
		unzipArgs = append(unzipArgs, "-q")
	}
	unzipArgs = append(unzipArgs, "-o", ipaPath, "-d", exportDir)
	unzipCmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "unzip", unzipArgs...).DupStdio()
	if _, err := util.RunCommand(runner, unzipCmd); err != nil {
		return nil, &RunError{Kind: ErrUnzipFailed, Cause: err}
	}

	if d.kind == DeviceKindIOSDeployDevice {
		h, err := ios_deploy.RunAndDebugHandle(runner, goos, cfg, env, nonInteractive, d.id, noiseLevel, out)
		if err != nil {
			return nil, &RunError{Kind: ErrDeployFailed, Msg: err.Error(), Cause: err}
		}
		return h, nil
	}
	h, err := devicectl.RunWithTempDirHandle(runner, goos, cfg, env, nonInteractive, d.id, d.paired, noiseLevel, tempDir, out)
	if err != nil {
		return nil, &RunError{Kind: ErrDeployFailed, Msg: err.Error(), Cause: err}
	}
	return h, nil
}

func sortAndDedupe(devices []Device) []Device {
	seen := make(map[Device]struct{}, len(devices))
	out := make([]Device, 0, len(devices))
	for _, d := range devices {
		if _, dup := seen[d]; dup {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.id != b.id {
			return a.id < b.id
		}
		if a.name != b.name {
			return a.name < b.name
		}
		if a.model != b.model {
			return a.model < b.model
		}
		if a.target != b.target {
			if a.target.Triple != b.target.Triple {
				return a.target.Triple < b.target.Triple
			}
			if a.target.Arch != b.target.Arch {
				return a.target.Arch < b.target.Arch
			}
			return a.target.SDK < b.target.SDK
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return !a.paired && b.paired
	})
	return out
}

// ListDevices mirrors device::list_devices using runner and os.TempDir().
func ListDevices(runner util.Runner, goos string, env *cm.Env, lookupTarget func(arch string) (TargetInfo, bool)) ([]Device, error) {
	return ListDevicesWithTempDir(runner, goos, env, os.TempDir(), lookupTarget)
}

// ListDevicesWithTempDir mirrors device::list_devices with an explicit temp directory.
// Upstream quirk preserved: if devicectl finds no devices (even if it errored),
// installs ios-deploy and returns ios_deploy::device_list.
func ListDevicesWithTempDir(runner util.Runner, goos string, env *cm.Env, tempDir string, lookupTarget func(arch string) (TargetInfo, bool)) ([]Device, error) {
	var devices []Device
	var devicectlErr error

	foundCtl, err := devicectl.DeviceListWithTempDir(runner, env, tempDir)
	if err != nil {
		devicectlErr = err
	} else {
		for _, fd := range foundCtl {
			t, ok := lookupTarget(fd.Arch)
			if !ok {
				return nil, fmt.Errorf("invalid target arch %q", fd.Arch)
			}
			devices = append(devices, NewDevice(fd.ID, fd.Name, fd.Model, t, DeviceKindDeviceCtlDevice).WithPaired(fd.Paired))
		}
	}

	if len(devices) == 0 {
		if _, err := deps.IOSDeployPackage.Install(runner, goos, false, deps.NewGemCache(runner)); err != nil {
			return nil, err
		}
		foundDeploy, err := ios_deploy.DeviceList(runner, env, func(arch string) bool {
			_, ok := lookupTarget(arch)
			return ok
		})
		if err != nil {
			return nil, err
		}
		for _, fd := range foundDeploy {
			t, _ := lookupTarget(fd.Arch)
			devices = append(devices, NewDevice(fd.ID, fd.Name, fd.Model, t, DeviceKindIOSDeployDevice))
		}
		return sortAndDedupe(devices), nil
	}

	if devicectlErr != nil {
		return nil, devicectlErr
	}
	return sortAndDedupe(devices), nil
}

// ListSimulators mirrors device::list_simulators using runner.
func ListSimulators(runner util.Runner, env *cm.Env) ([]Simulator, error) {
	return simctl.DeviceList(runner, env)
}
