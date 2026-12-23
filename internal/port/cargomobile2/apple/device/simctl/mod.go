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
// in favor of Device Hub).
// Runner contract: non-zero exit status is always returned as a non-nil error.
func simulatorAppAvailable(runner util.Runner, env *cm.Env) bool {
	_, err := util.RunCommand(runner, util.Command{
		Program: "open",
		Args:    []string{"-Ra", "Simulator"},
		Env:     env.ExplicitEnv(),
	})
	return err == nil
}

// boot waits for the simulator to boot via simctl (needed for Device Hub).
func (d Device) boot(runner util.Runner, env *cm.Env) error {
	_, err := util.RunCommand(runner, util.Command{
		Program:      "xcrun",
		Args:         []string{"simctl", "bootstatus", d.UDID, "-b"},
		Env:          env.ExplicitEnv(),
		InheritStdio: true,
	})
	return err
}

func (d Device) openSimulatorCommand(env *cm.Env, detach bool) util.Command {
	return util.Command{
		Program:      "open",
		Args:         []string{"-a", "Simulator", "--args", "-CurrentDeviceUDID", d.UDID},
		Env:          env.ExplicitEnv(),
		Detach:       detach,
		InheritStdio: !detach,
	}
}

func (d Device) openDeviceHubCommand(env *cm.Env, detach bool) util.Command {
	// Deep link handled by DeviceKit's DeviceURLActionProvider, focusing this
	// device in Device Hub (launching the app first if needed).
	return util.Command{
		Program:      "open",
		Args:         []string{fmt.Sprintf("devices://device/open?id=%s", d.UDID)},
		Env:          env.ExplicitEnv(),
		Detach:       detach,
		InheritStdio: !detach,
	}
}

// Start mirrors simctl::Device::start using runner.
func (d Device) Start(runner util.Runner, env *cm.Env) error {
	if simulatorAppAvailable(runner, env) {
		_, err := util.RunCommand(runner, d.openSimulatorCommand(env, false))
		return err
	}
	if err := d.boot(runner, env); err != nil {
		return err
	}
	_, err := util.RunCommand(runner, d.openDeviceHubCommand(env, false))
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
