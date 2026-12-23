// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/lib.rs (Windows run_and_detach).

//go:build windows

package util

import (
	"os"
	"os/exec"
	"syscall"
)

func platformCommand(program, dir string, args []string, env map[string]string, detach bool) (*exec.Cmd, error) {
	cmd := exec.Command(program, args...)
	if cmd.Err != nil {
		return nil, syscall.ERROR_FILE_NOT_FOUND
	}
	if detach {
		const createNoWindow = 0x08000000
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow}
	}
	return cmd, nil
}

func exitSignal(*os.ProcessState) int { return 0 }
