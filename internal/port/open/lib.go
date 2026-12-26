// Copyright 2015 Sebastian Thiel
// SPDX-License-Identifier: MIT
//
// Translated from open 5.4.5, src/lib.rs, with the feature shellexecute-on-windows.

// Package open opens addresses and files with the programs of the system.
package open

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

const detachedFailureCheckTimeout = 250 * time.Millisecond

// launcher is one program that can open a target. The next one is tried if it is missing, and also if it fails when
// retry is set.
type launcher struct {
	cmd   *exec.Cmd
	env   []string // what is added to the environment of this process
	retry bool
}

// ThatDetached is that_detached.
func ThatDetached(path string) error { return thatDetached(path) }

// WithDetached is with_detached.
func WithDetached(path, app string) error { return withDetached(path, app) }

// osError has the text that Rust gives an error of the system.
type osError struct{ syscall.Errno }

func (e osError) Unwrap() error { return e.Errno }
func (e osError) Error() string {
	text := e.Errno.Error()
	return fmt.Sprintf("%s%s (os error %d)", strings.ToUpper(text[:1]), text[1:], uint(e.Errno))
}

// IOError gives an error of package os the text that it has in Rust.
func IOError(err error) error { return spawnError(err) }

func spawnError(err error) error {
	var errno syscall.Errno
	switch {
	case errors.As(err, &errno):
		return osError{errno}
	case errors.Is(err, exec.ErrNotFound):
		return osError{syscall.ENOENT}
	}
	return err
}

// tryLaunchers is try_launchers. launch returns no state if the program still runs, and started if an error is not that
// of the start.
func tryLaunchers(all []launcher, launch func(*exec.Cmd) (state *os.ProcessState, started bool, err error)) error {
	var firstExit, lastSpawn error
	for _, l := range all {
		if len(l.env) > 0 {
			l.cmd.Env = append(os.Environ(), l.env...)
		}
		state, started, err := launch(l.cmd)
		switch {
		case err != nil && started:
			return err // it may have opened the target, so no other one does it again
		case err != nil:
			lastSpawn = spawnError(err)
		case state == nil || state.Success():
			return nil
		case !l.retry:
			return exitError(l, state)
		case firstExit == nil:
			firstExit = exitError(l, state)
		}
	}
	if firstExit != nil {
		return firstExit
	}
	return lastSpawn
}

func exitError(l launcher, state *os.ProcessState) error {
	return fmt.Errorf("Launcher %s failed with %s", l.debug(), exitStatus(state)) //nolint:staticcheck // the text of open
}

// debug is the {:?} text of the Command.
func (l launcher) debug() string {
	var words []string
	for _, v := range l.env {
		name, value, _ := strings.Cut(v, "=")
		words = append(words, name+"="+ipc.DebugString(value))
	}
	for _, arg := range l.cmd.Args {
		words = append(words, ipc.DebugString(arg))
	}
	return strings.Join(words, " ")
}

// exitStatus is the {:?} text of the ExitStatus.
func exitStatus(state *os.ProcessState) string {
	if status, ok := rawStatus(state); ok {
		return fmt.Sprintf("ExitStatus(unix_wait_status(%d))", status)
	}
	return fmt.Sprintf("ExitStatus(ExitStatus(%d))", uint32(state.ExitCode()))
}

// status is status_without_output.
func status(cmd *exec.Cmd) (*os.ProcessState, bool, error) {
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	return wait(cmd)
}

func wait(cmd *exec.Cmd) (*os.ProcessState, bool, error) {
	err := cmd.Wait()
	if exit := new(exec.ExitError); errors.As(err, &exit) {
		err = nil
	}
	return cmd.ProcessState, true, err
}

// statusWithTimeout is status_detached_with_timeout: it waits so long for a failure and leaves the program running.
func statusWithTimeout(timeout time.Duration) func(*exec.Cmd) (*os.ProcessState, bool, error) {
	return func(cmd *exec.Cmd) (*os.ProcessState, bool, error) {
		detach(cmd)
		if err := cmd.Start(); err != nil {
			return nil, false, err
		}
		type result struct {
			state *os.ProcessState
			err   error
		}
		done := make(chan result, 1)
		go func() {
			state, _, err := wait(cmd)
			done <- result{state, err}
		}()
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case r := <-done:
			return r.state, true, r.err
		case <-timer.C:
			return nil, true, nil
		}
	}
}

// spawnDetached is spawn_detached.
func spawnDetached(cmd *exec.Cmd) error {
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return spawnError(err)
	}
	go func() { _ = cmd.Wait() }() // no zombie
	return nil
}

func isUnixPath(path string) bool { return runtime.GOOS != "windows" && strings.HasPrefix(path, "-") }
