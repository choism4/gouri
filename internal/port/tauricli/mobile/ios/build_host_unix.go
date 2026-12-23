//go:build darwin || linux

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
)

func lockBuild(name string) (*os.File, error) {
	f, e := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, errors.New("another iOS build holds the lock")
	}
	return f, nil
}

// Keep the group under supervision independently of the leader. Cmd.Wait
// otherwise stops watching context before it waits for inherited pipes.
func runHost(ctx context.Context, c u.Command) (u.CommandOutput, error) {
	if err := ctx.Err(); err != nil {
		return u.CommandOutput{}, err
	}
	cmd := exec.Command(c.Program, c.Argv()[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Dir = c.Dir
	cmd.Env = []string{}
	for k, v := range c.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if len(c.Input) > 0 {
		cmd.Stdin = bytes.NewReader(c.Input)
	}

	// Own these pipes ourselves. Wait must report a failed leader immediately,
	// even while a descendant still holds the write end.
	stdout, wout, err := os.Pipe()
	if err != nil {
		return u.CommandOutput{}, err
	}
	defer stdout.Close()
	stderr, werr, err := os.Pipe()
	if err != nil {
		wout.Close()
		return u.CommandOutput{}, err
	}
	defer stderr.Close()
	cmd.Stdout, cmd.Stderr = wout, werr
	err = cmd.Start()
	wout.Close()
	werr.Close()
	if err != nil {
		return u.CommandOutput{}, err
	}
	group := -cmd.Process.Pid
	var out, diagnostics bytes.Buffer
	streams := make(chan error, 2)
	drain := func(buf *bytes.Buffer, f *os.File) { _, e := io.Copy(buf, f); streams <- e }
	go drain(&out, stdout)
	go drain(&diagnostics, stderr)
	leader := make(chan error, 1)
	go func() { leader <- cmd.Wait() }()

	cancel := ctx.Done()
	var waitErr, streamErr, groupErr error
	var tick <-chan time.Time
	var deadline <-chan time.Time
	alive := true
	stop := func() {
		if deadline != nil {
			return
		}
		// A process outside this group might still have an inherited
		// descriptor. Bound its drain on cancellation without signalling
		// a group number that has already been observed to disappear.
		if alive {
			if e := syscall.Kill(group, syscall.SIGKILL); e != nil && e != syscall.ESRCH {
				groupErr = e
			}
		}
		// An orphan may remain a zombie under a non-reaping container init.
		// Never hang cleanup or report success if termination cannot be confirmed.
		deadline = time.After(2 * time.Second)
	}
	for pending := 2; leader != nil || pending > 0 || (alive && deadline != nil); {
		select {
		case <-cancel:
			cancel = nil
			stop()
		case waitErr = <-leader:
			leader = nil
			if waitErr != nil {
				stop()
			}
		case e := <-streams:
			pending--
			if e != nil {
				streamErr = errors.Join(streamErr, e)
				stop()
			}
		case <-tick:
			tick = nil
		case <-deadline:
			deadline = nil
			alive = false
			groupErr = errors.Join(groupErr, errors.New("timed out waiting for iOS child group and pipes"))
			stdout.Close()
			stderr.Close()
		}
		// A successful hook may intentionally leave a detached helper.
		// Supervise it only until EOF unless shutdown was requested.
		if ctx.Err() != nil && cancel != nil {
			cancel = nil
			stop()
		}
		if leader == nil && alive && tick == nil {
			if syscall.Kill(group, 0) == syscall.ESRCH {
				alive = false
			} else {
				tick = time.After(10 * time.Millisecond)
			}
		}
	}
	result := u.CommandOutput{Stdout: out.Bytes(), Stderr: diagnostics.Bytes(), ExitCode: cmd.ProcessState.ExitCode()}
	return result, errors.Join(ctx.Err(), waitErr, streamErr, groupErr)
}
func unlockBuild(f *os.File) error { return f.Close() }
