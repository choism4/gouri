// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/windows/env.rs.
// The Windows Env construction and `;` PATH separator live in
// cargomobile2.NewEnvForOS(envLookup, "windows") and Env.PrependToPathForOS(dir, "windows")
// so they are testable on macOS and Linux without import cycles.

package osutil

// WindowsRequiredEnvVars lists the environment variables required by
// src/os/windows/env.rs::Env::new (lookup name -> stored key).
var WindowsRequiredEnvVars = [][2]string{
	{"Path", "PATH"},
	{"PATHEXT", "PATHEXT"},
	{"ProgramData", "ProgramData"},
	{"SystemRoot", "SystemRoot"},
	{"TEMP", "TEMP"},
	{"TMP", "TMP"},
	{"USERPROFILE", "USERPROFILE"},
}
