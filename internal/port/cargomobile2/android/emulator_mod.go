// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/emulator/mod.rs.

package android

import "github.com/choism4/gouri/internal/port/cargomobile2/util"

// StartOptions mirrors cargo_mobile2::android::emulator::StartOptions.
type StartOptions struct {
	fullBoot bool
}

// NewStartOptions mirrors StartOptions::new.
func NewStartOptions() StartOptions {
	return StartOptions{}
}

// FullBoot mirrors StartOptions::full_boot.
func (o StartOptions) FullBoot() StartOptions {
	o.fullBoot = true
	return o
}

// IsFullBoot reports whether snapshot loading is disabled.
func (o StartOptions) IsFullBoot() bool {
	return o.fullBoot
}

// Emulator mirrors cargo_mobile2::android::emulator::Emulator.
type Emulator struct {
	name string
}

// NewEmulator mirrors Emulator::new.
func NewEmulator(name string) Emulator {
	return Emulator{name: name}
}

// Name mirrors Emulator::name.
func (e Emulator) Name() string { return e.name }

// String mirrors Display for Emulator.
func (e Emulator) String() string { return e.name }

func (e Emulator) command(env *Env, extraArgs []string, detach bool) util.Command {
	args := make([]string, 0, 3+len(extraArgs))
	args = append(args, "-avd", e.name, "-restart-when-stalled")
	args = append(args, extraArgs...)
	cmd := util.Cmd(util.AddEnv(env.ExplicitEnv()), util.PrefixPathForOS(env.AndroidHome(), "emulator/emulator", env.goos), args...).DupStdio()
	cmd.Detach = detach
	return cmd
}

// StartLive mirrors Emulator::start returning the live *util.Handle immediately.
func (e Emulator) StartLive(ex util.Executor, env *Env) (*util.Handle, error) {
	return ex.Start(e.command(env, nil, false))
}

// Start mirrors Emulator::start using runner.
func (e Emulator) Start(runner util.Runner, env *Env) (util.CommandOutput, error) {
	return util.RunCommand(runner, e.command(env, nil, false))
}

// StartDetached mirrors Emulator::start_detached using runner.
func (e Emulator) StartDetached(runner util.Runner, env *Env) error {
	_, err := util.RunCommand(runner, e.command(env, nil, true))
	return err
}

// StartDetachedWithOptions mirrors Emulator::start_detached_with_options using runner.
func (e Emulator) StartDetachedWithOptions(runner util.Runner, env *Env, opts StartOptions) error {
	var extra []string
	if opts.fullBoot {
		extra = append(extra, "-no-snapshot-load")
	}
	_, err := util.RunCommand(runner, e.command(env, extra, true))
	return err
}
