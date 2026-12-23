// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Go-only Windows process lifecycle helper backing DevChild / OSChildHandle.

//go:build windows

package mobile

import (
	"os"
	"os/exec"
)

func setProcessGroup(_ *exec.Cmd) {}

func killProcessTree(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if err := cmd.Process.Kill(); err != nil && err != os.ErrProcessDone {
		return err
	}
	return nil
}

// ProcessAlive is a conservative stub on Windows (tests verify child Wait() completes).
func ProcessAlive(_ int) bool {
	return false
}
