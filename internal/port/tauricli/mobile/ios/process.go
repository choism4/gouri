// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// toolRunner runs the tools of one dev or run command. Each real child gets a
// process group through mobile.StartOSProcess, and the end of the context ends
// the group. Children see the variables of the command, never signing values.
type toolRunner struct {
	ctx    context.Context
	inner  u.Runner
	policy *signingPolicy
	scoped map[string]string
}

func (r *toolRunner) prepare(c u.Command) (u.Command, error) {
	if err := r.ctx.Err(); err != nil {
		return c, err
	}
	if c.PipeTo != nil {
		return c, errors.New("unexpected pipeline in an iOS command")
	}
	if err := r.policy.check("command line for "+c.Program, append(c.Argv(), c.Dir)...); err != nil {
		return c, err
	}
	env := map[string]string{}
	if !c.ReplaceEnv {
		for k, v := range r.scoped {
			env[k] = v
		}
	}
	for k, v := range c.Env {
		env[k] = v
	}
	c.Env, c.ReplaceEnv = r.policy.environment(env, c.ReplaceEnv), true
	return c, nil
}

func (r *toolRunner) Run(c u.Command) (u.CommandOutput, error) {
	out, err := r.run(c)
	if e := r.ctx.Err(); e != nil {
		return u.CommandOutput{}, e
	}
	return u.CheckExitCode(c, out, err)
}

func (r *toolRunner) run(c u.Command) (u.CommandOutput, error) {
	c, err := r.prepare(c)
	if err != nil {
		return u.CommandOutput{}, err
	}
	_, stdout, stderr := c.Streams()
	switch v := r.inner.(type) {
	case u.Host, *u.Host:
		switch {
		case c.Detach:
			return v.Run(c)
		case stdout == u.Capture && stderr == u.Capture:
			out, err := runHost(r.ctx, c)
			if out.ExitCode != 0 {
				err = nil // reported as an exit status by the caller
			}
			return out, err
		}
		h, err := startOwned(r.ctx, c)
		if err != nil {
			return u.CommandOutput{}, err
		}
		return h.Wait()
	case interface {
		RunContext(context.Context, u.Command) (u.CommandOutput, error)
	}:
		return v.RunContext(r.ctx, c)
	}
	return r.inner.Run(c)
}

// Start returns a child that ends with the context. It never returns nil
// without an error, also when an injected runner knows only Run.
func (r *toolRunner) Start(c u.Command) (*u.Handle, error) {
	ready, err := r.prepare(c)
	if err != nil {
		return nil, err
	}
	switch v := r.inner.(type) {
	case u.Host, *u.Host:
		return startOwned(r.ctx, ready)
	case u.Executor:
		h, err := v.Start(ready)
		if err != nil {
			return nil, err
		}
		stop := context.AfterFunc(r.ctx, func() { _ = h.Kill() })
		return u.NewHandle(h.Kill, func() (u.CommandOutput, error) {
			defer stop()
			return h.Wait()
		}), nil
	}
	out, err := r.Run(c)
	return u.NewHandle(func() error { return nil }, func() (u.CommandOutput, error) { return out, err }), nil
}

func (r *toolRunner) Read(c u.Command) (string, error) {
	c.Stdout = u.Capture
	out, err := r.Run(c)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(out.Stdout) {
		return "", errors.New("stream did not contain valid UTF-8")
	}
	return strings.TrimRight(string(out.Stdout), "\r\n"), nil
}

// ownedChild adds one rule to the child of package mobile: what is left of the
// group goes when its leader is gone, and after that the number is not used.
type ownedChild struct {
	mu   sync.Mutex
	os   *mobile.OSChildHandle
	gone bool
}

func (p *ownedChild) kill() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone {
		return nil
	}
	return p.os.Kill()
}

func (p *ownedChild) wait() (int, error) {
	code, err := p.os.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.gone {
		p.gone = true
		_ = p.os.Kill() // the leader itself has ended, so only descendants are left
	}
	return code, err
}

func startOwned(ctx context.Context, c u.Command) (*u.Handle, error) {
	env := make([]string, 0, len(c.Env))
	for k, v := range c.Env {
		env = append(env, k+"="+v)
	}
	var stdout, stderr bytes.Buffer
	sink := func(mode u.Stream, own *os.File, capture *bytes.Buffer) io.Writer {
		switch mode {
		case u.Capture:
			return capture
		case u.ParentStdout:
			return os.Stdout
		case u.Discard:
			return nil
		}
		return own
	}
	_, outMode, errMode := c.Streams()
	started, err := mobile.StartOSProcess(c.Program, c.Argv()[1:], c.Dir, env,
		sink(outMode, os.Stdout, &stdout), sink(errMode, os.Stderr, &stderr))
	if err != nil {
		return nil, &u.StartError{Err: err}
	}
	child := &ownedChild{os: started}
	stop := context.AfterFunc(ctx, func() { _ = child.kill() })
	return u.NewHandle(child.kill, func() (u.CommandOutput, error) {
		defer stop()
		code, err := child.wait()
		return u.CheckExitCode(c, u.CommandOutput{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: code}, err)
	}), nil
}

// appChild is the ChildHandle behind mobile.DevChild. A status other than zero
// is a result here, not an error.
type appChild struct{ h *u.Handle }

func (c appChild) Kill() error { return c.h.Kill() }
func (c appChild) Wait() (int, error) {
	out, err := c.h.Wait()
	var exit *u.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode, nil
	}
	return out.ExitCode, err
}

// await returns when fn does or when ctx ends. A read from a terminal cannot be
// interrupted: its goroutine then ends together with the read.
func await[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		v, err := fn()
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

type contextReader struct {
	ctx context.Context
	in  io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	data, err := await(r.ctx, func() ([]byte, error) {
		buf := make([]byte, len(p)) // p is not ours any more once we have returned
		n, err := r.in.Read(buf)
		return buf[:n], err
	})
	return copy(p, data), err
}

func contextPrompter(ctx context.Context, p *u.Prompter) *u.Prompter {
	if p == nil {
		return nil
	}
	return u.NewPrompter(contextReader{ctx, p.In}, p.Out)
}

func contextConfirm(ctx context.Context, confirm mobile.ConfirmFunc) mobile.ConfirmFunc {
	if confirm == nil {
		return nil
	}
	return func(prompt string, defaultYes bool) bool {
		yes, err := await(ctx, func() (bool, error) { return confirm(prompt, defaultYes), nil })
		return err == nil && yes
	}
}

type commandPart struct {
	name      string
	connected bool
}

// checkParts names every part that a caller has to connect and has not.
func checkParts(command string, parts ...commandPart) error {
	var missing []string
	for _, p := range parts {
		if !p.connected {
			missing = append(missing, p.name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return errors.New(command + " cannot start, not connected: " + strings.Join(missing, ", "))
}
