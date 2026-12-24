// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/open.rs.

package tauripluginopener

import (
	"os"
	"os/exec"
	"runtime"
)

func openTarget(target string, with *string) error {
	var cmd *exec.Cmd
	program := ""
	if with != nil {
		program = *with
	}
	switch runtime.GOOS {
	case "darwin":
		if program != "" {
			cmd = exec.Command("/usr/bin/open", "-a", program, "--", target)
		} else {
			cmd = exec.Command("/usr/bin/open", "--", target)
		}
	case "windows":
		if program != "" {
			cmd = exec.Command("cmd", "/c", "start", "", program, target)
		} else {
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
		}
	default:
		if program != "" {
			cmd = exec.Command(program, target)
		} else {
			cmd = exec.Command("xdg-open", target)
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// OpenURL mirrors tauri_plugin_opener::open_url.
func OpenURL(url string, with *string) error {
	return openTarget(url, with)
}

// OpenPath mirrors tauri_plugin_opener::open_path.
func OpenPath(p string, with *string) error {
	if with == nil {
		if _, err := os.Stat(p); err != nil {
			return err
		}
	}
	return openTarget(p, with)
}
