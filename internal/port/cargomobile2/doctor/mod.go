// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/doctor/mod.rs.

package doctor

import (
	"io"

	"github.com/choism4/gouri/internal/port/cargomobile2/doctor/section"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Hooks supplies platform-specific checks from M2 (Android) and M3 (Apple).
type Hooks struct {
	InstallDir     string
	Home           string
	GOOS           string
	OSInfo         func() (string, string, error)
	Runner         util.Runner
	AppleStatus    *section.AppleStatus
	AndroidStatus  *section.AndroidStatus
	AppleDevices   func() ([]string, error)
	AndroidDevices func() ([]string, error)
}

// Exec mirrors cargo_mobile2::doctor::exec, printing each section to out.
func Exec(wrapper util.TextWrapper, out io.Writer, hooks Hooks) error {
	if err := section.CheckCargoMobile(hooks.InstallDir, hooks.Home, hooks.GOOS, hooks.OSInfo).Print(wrapper, out); err != nil {
		return err
	}
	if hooks.AppleStatus != nil {
		if err := section.CheckApple(hooks.Runner, *hooks.AppleStatus).Print(wrapper, out); err != nil {
			return err
		}
	}
	if hooks.AndroidStatus != nil {
		if err := section.CheckAndroid(*hooks.AndroidStatus, hooks.Home, hooks.GOOS).Print(wrapper, out); err != nil {
			return err
		}
	}
	return section.CheckDeviceList(hooks.AppleDevices, hooks.AndroidDevices).Print(wrapper, out)
}
