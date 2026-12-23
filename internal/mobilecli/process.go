// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
	"github.com/choism4/gouri/internal/proctree"
)

// hookProcessFn is the single integration seam backed by internal/proctree
// (from PR 273) for process-group / job-object cancellation on Ctrl+C and
// SIGTERM, WaitDelay draining, and direct stdout/stderr routing.
//
// When wait is true, it blocks until the hook exits (returning an error on
// non-zero status or context cancellation) and returns a nil stop function.
// When wait is false, it starts the hook in the background and returns a stop
// function that terminates its process tree (idempotently).
type hookProcessFn func(ctx context.Context, runner util.Runner, cmd util.Command, wait bool, stdout, stderr io.Writer) (stop func(), err error)

const hookWaitDelay = 3 * time.Second

// defaultHookProcess uses internal/proctree when runner is util.Host, and
// delegates to injected util.Runner / util.Executor fakes in tests.
//
// Stdin policy matches tauri-cli 2.12.6:
//   - wait=false (src/dev.rs:202): Stdio::piped() whose write end stays open
//     until stop() runs, so watchers such as tailwindcss/esbuild --watch do
//     not exit on immediate EOF.
//   - wait=true (src/helpers/mod.rs:96,107, src/dev.rs:187): upstream piped()
//     passes dup_stdin (os.Stdin). That requires a foreground-group mode in
//     internal/proctree (pending from 0896eebf); leave execCmd.Stdin nil here
//     until that mode exists so backgrounded Unix children never receive SIGTTIN.
var defaultHookProcess hookProcessFn = func(ctx context.Context, runner util.Runner, cmd util.Command, wait bool, stdout, stderr io.Writer) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if runner == nil {
		return nil, errors.New("hook process requires a command runner")
	}
	if _, isHost := runner.(util.Host); isHost {
		execCmd := exec.Command(cmd.Program, cmd.Args...)
		execCmd.Dir = cmd.Dir
		execCmd.Env = buildHookEnv(cmd)
		execCmd.Stdout = resolveHookWriter(stdout, cmd.Stdout, os.Stdout)
		execCmd.Stderr = resolveHookWriter(stderr, cmd.Stderr, os.Stderr)
		execCmd.WaitDelay = hookWaitDelay

		if wait {
			// Single place to attach os.Stdin once internal/proctree supports
			// foreground-group execution for waited hooks.
			if err := proctree.Run(ctx, execCmd); err != nil {
				return nil, wrapHookExitError(err)
			}
			return nil, nil
		}

		// Keep the write end of stdin open until stop() runs so stdin-watching
		// background tools do not exit on immediate EOF.
		stdinR, stdinW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		execCmd.Stdin = stdinR

		p, err := proctree.Start(ctx, execCmd)
		_ = stdinR.Close()
		if err != nil {
			_ = stdinW.Close()
			return nil, err
		}
		return func() {
			p.Stop()
			_ = stdinW.Close()
			_ = p.Wait()
		}, nil
	}
	if wait {
		_, err := util.RunCommand(runner, cmd)
		return nil, err
	}
	ex, ok := runner.(util.Executor)
	if !ok {
		return nil, errors.New("background beforeDevCommand requires a util.Executor runner")
	}
	h, err := ex.Start(cmd)
	if err != nil {
		return nil, err
	}
	return func() {
		_ = h.Kill()
		_, _ = h.Wait()
	}, nil
}

func buildHookEnv(cmd util.Command) []string {
	var env []string
	if !cmd.ReplaceEnv {
		env = append(env, os.Environ()...)
	}
	for k, v := range cmd.Env {
		env = append(env, k+"="+v)
	}
	return env
}

func resolveHookWriter(override io.Writer, stream util.Stream, fallback *os.File) io.Writer {
	if override != nil {
		return override
	}
	switch stream {
	case util.Inherit, util.Duplicate:
		return fallback
	default:
		return nil
	}
}

func wrapHookExitError(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return &util.ExitError{ExitCode: ee.ExitCode()}
	}
	return err
}

// handleDevChild adapts a *util.Handle into mobile.ChildHandle for DevChild.
// Non-zero exit codes are returned as status values rather than errors.
type handleDevChild struct{ h *util.Handle }

func (c handleDevChild) Kill() error {
	if c.h == nil {
		return nil
	}
	return c.h.Kill()
}

func (c handleDevChild) Wait() (int, error) {
	if c.h == nil {
		return 0, nil
	}
	out, err := c.h.Wait()
	var exit *util.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode, nil
	}
	return out.ExitCode, err
}

var _ mobile.ChildHandle = handleDevChild{}
