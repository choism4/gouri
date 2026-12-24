// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"context"
	"errors"
	"io"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// hookProcessFn is the single integration seam where PR 273's cmd/gouri process
// helper plugs in to provide process-group / tree cancellation on Ctrl+C and
// SIGTERM, WaitDelay draining, and unchanged output passthrough.
//
// When wait is true, it blocks until the hook exits (returning an error on
// non-zero status or context cancellation) and returns a nil stop function.
// When wait is false, it starts the hook in the background and returns a stop
// function that terminates it (idempotently).
type hookProcessFn func(ctx context.Context, runner util.Runner, cmd util.Command, wait bool, stdout, stderr io.Writer) (stop func(), err error)

// defaultHookProcess is the placeholder seam backed by util.Runner /
// util.Executor until PR 273's process helper lands. Do not add a second
// process-group helper here; replace this variable when PR 273 merges.
var defaultHookProcess hookProcessFn = func(ctx context.Context, runner util.Runner, cmd util.Command, wait bool, _, _ io.Writer) (func(), error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if runner == nil {
		return nil, errors.New("hook process requires a command runner")
	}
	if wait {
		_, err := util.RunCommand(runner, cmd)
		return nil, err
	}
	ex, ok := runner.(util.Executor)
	if !ok {
		return nil, errors.New("background beforeDevCommand requires a util.Executor runner (process tree helper pending PR 273)")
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
