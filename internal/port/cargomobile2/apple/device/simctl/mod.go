// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/device/simctl/mod.rs.
// All external commands go through util.Runner (never invokes open/xcrun directly).

package simctl

import (
	"fmt"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Platform mirrors cargo_mobile2::apple::device::simctl::Platform.
type Platform int

const (
	PlatformIOS Platform = iota
	PlatformXrOS
)

func (p Platform) String() string {
	switch p {
	case PlatformIOS:
		return "iOS"
	case PlatformXrOS:
		return "xrOS"
	default:
		return ""
	}
}

// Device mirrors cargo_mobile2::apple::device::simctl::Device.
type Device struct {
	Name      string
	UDID      string
	Platform  Platform
	OSVersion string
}

func (d Device) String() string {
	return fmt.Sprintf("%s (%s %s)", d.Name, d.Platform, d.OSVersion)
}

// SimulatorArchForHost returns the simulator arch string for a host GOARCH.
// Matches `if cfg!(target_arch = "aarch64") { "arm64-sim" } else { "x86_64" }`.
func SimulatorArchForHost(goarch string) string {
	if goarch == "arm64" {
		return "arm64-sim"
	}
	return "x86_64"
}

// simulatorAppAvailable checks whether Simulator.app exists (Xcode 27 removed it
// in favor of Device Hub). Discards both stdout and stderr and leaves exit status
// unchecked (matching simctl/mod.rs:72-80).
func simulatorAppAvailable(runner util.Runner, env *cm.Env) bool {
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "open", "-Ra", "Simulator")
	cmd.Stdout = util.Discard
	cmd.Stderr = util.Discard
	cmd.Unchecked = true
	out, err := util.RunCommand(runner, cmd)
	return err == nil && out.ExitCode == 0
}

// boot waits for the simulator to boot via simctl (needed for Device Hub).
func (d Device) boot(runner util.Runner, env *cm.Env) error {
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "xcrun", "simctl", "bootstatus", d.UDID, "-b").DupStdio()
	_, err := util.RunCommand(runner, cmd)
	return err
}

func (d Device) openSimulatorCommand(env *cm.Env, detach bool) util.Command {
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "open", "-a", "Simulator", "--args", "-CurrentDeviceUDID", d.UDID).DupStdio()
	cmd.Detach = detach
	return cmd
}

func (d Device) openDeviceHubCommand(env *cm.Env, detach bool) util.Command {
	// Deep link handled by DeviceKit's DeviceURLActionProvider, focusing this
	// device in Device Hub (launching the app first if needed).
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), "open", fmt.Sprintf("devices://device/open?id=%s", d.UDID)).DupStdio()
	cmd.Detach = detach
	return cmd
}

// StartHandle mirrors simctl::Device::start returning a live *util.Handle.
// Returns (nil, nil) only if runner does not implement util.Executor.
func (d Device) StartHandle(runner util.Runner, env *cm.Env) (*util.Handle, error) {
	var cmd util.Command
	if simulatorAppAvailable(runner, env) {
		cmd = d.openSimulatorCommand(env, false)
	} else {
		if err := d.boot(runner, env); err != nil {
			return nil, err
		}
		cmd = d.openDeviceHubCommand(env, false)
	}
	if exec, ok := runner.(util.Executor); ok {
		return exec.Start(cmd)
	}
	_, err := util.RunCommand(runner, cmd)
	return nil, err
}

// Start mirrors simctl::Device::start and waits for completion.
func (d Device) Start(runner util.Runner, env *cm.Env) error {
	h, err := d.StartHandle(runner, env)
	if err != nil {
		return err
	}
	if h != nil {
		_, err = h.Wait()
	}
	return err
}

// StartDetached mirrors simctl::Device::start_detached using runner.
func (d Device) StartDetached(runner util.Runner, env *cm.Env) error {
	if simulatorAppAvailable(runner, env) {
		_, err := util.RunCommand(runner, d.openSimulatorCommand(env, true))
		return err
	}
	if err := d.boot(runner, env); err != nil {
		return err
	}
	_, err := util.RunCommand(runner, d.openDeviceHubCommand(env, true))
	return err
}
