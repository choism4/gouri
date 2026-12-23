// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/lib.rs (Unix run_and_detach).
// Go uses Setsid at fork and a background waiter instead of a pre_exec fork.

//go:build unix

package util

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func platformCommand(program, dir string, args []string, env map[string]string, detach bool) (*exec.Cmd, error) {
	// exec.Command searches the parent's PATH. Unix execvp searches the
	// environment set by duct, including a replacement or empty PATH.
	path := program
	if !strings.Contains(program, "/") {
		search, ok := env["PATH"]
		if !ok {
			search = "/usr/bin:/bin"
		}
		var failure error = syscall.ENOENT
		path = ""
		for _, part := range strings.Split(search, ":") {
			// Keep .. until the kernel traverses preceding symbolic links.
			if part == "" {
				part = "."
			}
			file := part + "/" + program
			if !filepath.IsAbs(file) && dir != "" {
				file = dir + "/" + file
			}
			info, err := os.Stat(file)
			if err != nil {
				if os.IsPermission(err) {
					failure = syscall.EACCES
				}
				continue
			}
			if info.IsDir() || syscall.Access(file, 1) != nil {
				failure = syscall.EACCES
				continue
			}
			if !filepath.IsAbs(file) {
				cwd, err := os.Getwd()
				if err != nil {
					return nil, err
				}
				file = cwd + "/" + file
			}
			path = file
			break
		}
		if path == "" {
			return nil, failure
		}
	}
	cmd := exec.Command(path, args...)
	cmd.Args[0] = program
	if detach {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	return cmd, nil
}

func exitSignal(s *os.ProcessState) int {
	if status, ok := s.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return int(status.Signal())
	}
	return 0
}
