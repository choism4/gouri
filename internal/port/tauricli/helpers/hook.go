// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// From tauri-cli 2.12.6 helpers/mod.rs::run_hook and interface/rust.rs::env.

package helpers

import (
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// HostVersion returns the host OS version string, or empty if unavailable.
func HostVersion() string { return hostVersion() }

// HookCommand preserves the script as one shell argument. The caller resolves
// the working directory and owns secret filtering. Output inherits the parent
// streams to match tauri-cli 2.12.6 helpers/mod.rs::run_hook (.piped()).
func HookCommand(host, script, cwd, triple, platformVersion string, debug bool) util.Command {
	if platformVersion == "" {
		platformVersion = hostVersion()
	}
	if platformVersion == "" {
		platformVersion = "Unknown"
	}
	env := map[string]string{"TAURI_ENV_TARGET_TRIPLE": triple, "TAURI_ENV_PLATFORM_VERSION": platformVersion}
	if debug {
		env["TAURI_ENV_DEBUG"] = "true"
	}
	if parts := strings.Split(triple, "-"); len(parts) == 3 || len(parts) == 4 {
		env["TAURI_ENV_ARCH"] = parts[0]
		env["TAURI_ENV_PLATFORM"] = parts[2]
		env["TAURI_ENV_FAMILY"] = "unix"
		if parts[2] == "windows" {
			env["TAURI_ENV_FAMILY"] = "windows"
		}
	}
	cmd := util.Command{Program: "sh", Args: []string{"-c", script}, Dir: cwd, Env: env, Stdout: util.Inherit, Stderr: util.Inherit}
	if host == "windows" {
		cmd.Program = "cmd"
		cmd.Args = []string{"/S", "/C", script}
	}
	return cmd
}
