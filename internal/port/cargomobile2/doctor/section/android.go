// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/doctor/section/android.rs.
// M2 plugs in AndroidStatusProvider to inspect SDK and NDK installations.

package section

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// AndroidStatus holds SDK/NDK check results supplied by M2.
type AndroidStatus struct {
	AndroidHome string
	SDKVersion  string
	SDKErr      error
	NDKHome     string
	NDKVersion  string
	NDKErr      error
	EnvErr      error
}

// CheckAndroid mirrors doctor::section::android::check using M2-supplied status.
func CheckAndroid(status AndroidStatus, home, goos string) *Section {
	sec := NewSection("Android developer tools")
	if status.EnvErr != nil {
		return sec.WithFailure(status.EnvErr.Error())
	}
	if status.SDKErr != nil {
		sec.WithFailure(fmt.Sprintf("Failed to get SDK version: %v", status.SDKErr))
	} else {
		sec.WithVictory(fmt.Sprintf("SDK v%s installed at %q", status.SDKVersion, util.ContractHomeForOS(status.AndroidHome, home, goos)))
	}
	if status.NDKErr != nil {
		sec.WithFailure(fmt.Sprintf("Failed to get NDK version: %v", status.NDKErr))
	} else {
		sec.WithVictory(fmt.Sprintf("NDK v%s installed at %q", status.NDKVersion, util.ContractHomeForOS(status.NDKHome, home, goos)))
	}
	return sec
}
