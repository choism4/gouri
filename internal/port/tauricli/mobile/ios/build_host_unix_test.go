//go:build darwin || linux

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Both processes are copies of this test binary. The descendant deliberately
// holds the output descriptors after the leader has exited.
func TestHostProcessGroup(t *testing.T) {
	guitest.Headless(t, "Runs this test binary as a pipe and process group helper without a GUI.")
	const selector = "-test.run=^TestHostProcessGroup$"
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	switch os.Getenv("GOURI_TEST_PROCESS_ROLE") {
	case "descendant":
		parent, _ := strconv.Atoi(os.Getenv("LEADER"))
		for os.Getppid() == parent {
			time.Sleep(time.Millisecond)
		}
		if err := os.WriteFile("orphan", []byte("ready"), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		_ = os.WriteFile("late", []byte("unexpected"), 0600)
		return
	case "leader":
		child := exec.Command(exe, selector)
		child.Env = []string{"GOURI_TEST_PROCESS_ROLE=descendant", "LEADER=" + strconv.Itoa(os.Getpid())}
		if os.Getenv("FAIL_LEADER") != "closed-pipes" {
			child.Stdout, child.Stderr = os.Stdout, os.Stderr
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("pid", []byte(fmt.Sprintf("%d %d", child.Process.Pid, os.Getpid())), 0600); err != nil {
			t.Fatal(err)
		}
		if os.Getenv("FAIL_LEADER") == "yes" {
			os.Exit(9)
		}
		os.Exit(0)
	}
	for _, fail := range []string{"no", "yes", "closed-pipes"} {
		t.Run(fail, func(t *testing.T) {
			dir := t.TempDir()
			t.Cleanup(func() {
				raw, e := os.ReadFile(filepath.Join(dir, "pid"))
				if e != nil {
					t.Error(e)
					return
				}
				var pid, group int
				if _, e := fmt.Sscan(string(raw), &pid, &group); e != nil || pid <= 1 || group <= 1 {
					t.Error("invalid child identity")
					return
				}
				if actual, e := syscall.Getpgid(pid); e == nil && actual == group {
					if fail != "closed-pipes" {
						t.Error("child still running after return")
					}
					_ = syscall.Kill(pid, syscall.SIGKILL)
				} else if fail == "closed-pipes" {
					t.Error("successful hook lost its background helper")
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := runHost(ctx, u.Command{Program: exe, Args: []string{selector}, Dir: dir, Env: map[string]string{"GOURI_TEST_PROCESS_ROLE": "leader", "FAIL_LEADER": fail}})
				done <- err
			}()
			if fail == "closed-pipes" {
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if fileExists(filepath.Join(dir, "late")) {
					t.Fatal("waited for a background helper after EOF")
				}
				return
			}
			if fail != "yes" {
				for !fileExists(filepath.Join(dir, "orphan")) {
					select {
					case err := <-done:
						t.Fatalf("returned before child signalled: %v", err)
					case <-ctx.Done():
						t.Fatal("child did not start")
					case <-time.After(5 * time.Millisecond):
					}
				}
				cancel()
			}
			err := <-done
			if fail != "yes" && !errors.Is(err, context.Canceled) || fail == "yes" && err == nil {
				t.Errorf("unexpected group result %v", err)
			}
			if fileExists(filepath.Join(dir, "late")) {
				t.Error("late child write")
			}
		})
	}
}
