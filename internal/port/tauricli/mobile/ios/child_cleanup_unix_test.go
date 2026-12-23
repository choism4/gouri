// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build !windows

package ios

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRealChildProcessCleanupOnInterrupt(t *testing.T) {
	// Spawn a small real process tree (parent + 2 grandchildren) with its own
	// process group, interrupt it, and verify 0 processes remain alive.
	pidFile := filepath.Join(t.TempDir(), "pids")
	cmd := exec.Command("sh", "-c", `sleep 60 & p1=$!; sleep 60 & p2=$!; echo "$$ $p1 $p2" > "$1"; wait`, "_", pidFile)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pids []int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(pidFile)
		if err == nil && len(strings.Fields(string(b))) == 3 {
			for _, f := range strings.Fields(string(b)) {
				if pid, err := strconv.Atoi(f); err == nil {
					pids = append(pids, pid)
				}
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(pids) != 3 {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatalf("expected 3 recorded child PIDs, got %v", pids)
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatalf("failed to kill process group: %v", err)
	}
	_ = cmd.Wait()

	alive := 0
	for i := 0; i < 50; i++ {
		alive = 0
		for _, pid := range pids {
			if err := syscall.Kill(pid, 0); err == nil {
				alive++
			}
		}
		if alive == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if alive != 0 {
		t.Fatalf("expected 0 surviving child processes after interrupt, found %d (pids=%v)", alive, pids)
	}
}
