// Copyright duct contributors
// SPDX-License-Identifier: MIT
//
// Translated from duct 1.1.2, src/lib.rs.
// Only single commands and the duplicated Android stacktrace pair are used.
// Go's os/exec supplies the children, capture workers and background reaping.

package util

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// Executor extends Runner for callers that need a live child or text.
type Executor interface {
	Runner
	Start(Command) (*Handle, error)
	Read(Command) (string, error)
}

type Host struct{}

type StartError struct{ Err error }

func (e *StartError) Unwrap() error { return e.Err }
func (e *StartError) Error() string {
	var errno syscall.Errno
	if errors.As(e.Err, &errno) {
		s := errno.Error()
		if runtime.GOOS != "windows" {
			s = strings.ToUpper(s[:1]) + s[1:]
		}
		return fmt.Sprintf("%s (os error %d)", s, errno)
	}
	return e.Err.Error()
}

// Rust OsStr Debug quotes non-printable characters and invalid bytes.
func debugArg(arg string) string {
	var b strings.Builder
	b.WriteByte('"')
	for len(arg) > 0 {
		r, n := utf8.DecodeRuneInString(arg)
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, "\\x%02X", arg[0])
		case r == 0:
			b.WriteString(`\0`)
		case r == '\r' || r == '\n' || r == '\t' || r == '"' || r == '\\':
			b.WriteString(strconv.Quote(string(r))[1:3])
		case !strconv.IsPrint(r):
			fmt.Fprintf(&b, "\\u{%x}", r)
		default:
			b.WriteRune(r)
		}
		arg = arg[n:]
	}
	b.WriteByte('"')
	return b.String()
}

func (e *ExitError) Error() string {
	args := []string{debugArg(e.Command.Program)}
	for _, a := range e.Command.Args {
		args = append(args, debugArg(a))
	}
	code := strconv.Itoa(e.ExitCode)
	if e.Output.Signal != 0 {
		code = fmt.Sprintf("<signal %d>", e.Output.Signal)
	}
	return fmt.Sprintf("command [%s] exited with code %s", strings.Join(args, ", "), code)
}

// Handle is safe to wait on repeatedly or while another goroutine kills it.
// Losing the last reference neither waits nor kills. The waiter still reaps.
type Handle struct{ *completion }
type completion struct {
	observe func(string, time.Duration) // recorder only
	done    chan struct{}
	kill    func() error
	out     CommandOutput
	err     error
	begin   func() // starts the waiter
}

func supervise(kill func() error, wait func() (CommandOutput, error)) *Handle {
	h := NewHandle(kill, wait)
	h.begin()
	return h
}

// NewHandle lets another process owner stand behind a Handle. Wait runs once,
// and not before the first Wait, WaitTimeout or Done: until then an ended child
// is not reaped, so its number still belongs to it when Kill is called.
func NewHandle(kill func() error, wait func() (CommandOutput, error)) *Handle {
	h := &Handle{&completion{done: make(chan struct{}), kill: kill}}
	h.begin = sync.OnceFunc(func() {
		go func() { h.out, h.err = wait(); close(h.done) }()
	})
	return h
}
func (h *Handle) Done() <-chan struct{} { h.begin(); return h.done }
func (h *Handle) Wait() (CommandOutput, error) {
	h.begin()
	if h.observe != nil {
		h.observe("wait", 0)
	}
	<-h.done
	return h.result()
}

func (o CommandOutput) snapshot() CommandOutput {
	o.Stdout = slices.Clone(o.Stdout)
	o.Stderr = slices.Clone(o.Stderr)
	o.PipeExitCodes = slices.Clone(o.PipeExitCodes)
	return o
}
func (h *Handle) result() (CommandOutput, error) {
	err := h.err
	if e, ok := err.(*ExitError); ok {
		clone := *e
		clone.Command = e.Command.snapshot()
		clone.Output = e.Output.snapshot()
		err = &clone
	}
	return h.out.snapshot(), err
}

// WaitTimeout leaves the child running on timeout.
func (h *Handle) WaitTimeout(d time.Duration) (*CommandOutput, error) {
	h.begin()
	if h.observe != nil {
		h.observe("wait-timeout", d)
	}
	select {
	case <-h.done:
	case <-time.After(d):
		select {
		case <-h.done:
		default:
			return nil, nil
		}
	}
	o, err := h.result()
	return &o, err
}

// Kill signals only the immediate child or children. It does not wait for
// descendants holding capture pipes open.
func (h *Handle) Kill() error {
	if h.observe != nil {
		h.observe("kill", 0)
	}
	err := h.kill()
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}

func (Host) Start(c Command) (*Handle, error) {
	if err := validate(c); err != nil {
		return nil, err
	}
	c = c.snapshot()
	if c.PipeTo == nil {
		return startChild(c, nil, nil)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, &StartError{err}
	}
	defer reader.Close()
	left, err := startChild(c, nil, writer)
	writer.Close()
	if err != nil {
		return nil, err
	}
	right, err := startChild(*c.PipeTo, reader, nil)
	if err != nil {
		return nil, err
	} // drop the left child, as in PipeHandle
	return supervise(func() error {
		l, r := left.Kill(), right.Kill()
		if l != nil {
			return l
		}
		return r
	}, func() (CommandOutput, error) {
		l, le := left.Wait()
		r, re := right.Wait()
		var exit *ExitError
		result, err := l, le
		if le == nil || errors.As(le, &exit) {
			if re != nil || le == nil && r.ExitCode != 0 {
				result, err = r, re
			}
		}
		result.PipeExitCodes = []int{l.ExitCode, r.ExitCode}
		result.Stdout = append(l.Stdout, r.Stdout...)
		result.Stderr = append(l.Stderr, r.Stderr...)
		if e, ok := err.(*ExitError); ok {
			e.Output = result
		}
		return result, err
	}), nil
}

func startChild(c Command, reader, writer *os.File) (*Handle, error) {
	env := c.Env
	if !c.ReplaceEnv {
		base := make(map[string]string)
		for _, pair := range os.Environ() {
			if i := strings.IndexByte(pair[1:], '='); i >= 0 {
				base[pair[:i+1]] = pair[i+2:]
			}
		}
		env = overlay(base, env)
	}
	path := c.Program
	if c.Dir != "" && !filepath.IsAbs(path) && strings.ContainsAny(path, string(filepath.Separator)+"/") {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, &StartError{err}
		}
		abs, err := filepath.Abs(resolved)
		if err != nil {
			return nil, &StartError{err}
		}
		path = abs
	}
	argv := c.Argv()
	cmd, err := platformCommand(path, c.Dir, argv[1:], env, c.Detach)
	if err != nil {
		return nil, &StartError{err}
	}
	cmd.Dir = c.Dir
	cmd.Env = make([]string, 0, len(env))
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	in, out, stderr := c.streams()
	var stdoutBuf, stderrBuf bytes.Buffer
	switch in {
	case Inherit, Duplicate:
		cmd.Stdin = os.Stdin
	case Capture:
		cmd.Stdin = bytes.NewReader(c.Input)
	}
	switch out {
	case Inherit, Duplicate:
		cmd.Stdout = os.Stdout
	case Capture:
		cmd.Stdout = &stdoutBuf
	}
	switch stderr {
	case Inherit, Duplicate:
		cmd.Stderr = os.Stderr
	case ParentStdout:
		cmd.Stderr = os.Stdout
	case Capture:
		cmd.Stderr = &stderrBuf
	}
	if reader != nil && in == Inherit {
		cmd.Stdin = reader
	}
	if writer != nil && out == Inherit {
		cmd.Stdout = writer
	}
	if err := cmd.Start(); err != nil {
		// Windows can defer extension lookup for a relative path until Start.
		if errors.Is(err, exec.ErrNotFound) {
			err = syscall.ENOENT
		}
		return nil, &StartError{err}
	}
	return supervise(cmd.Process.Kill, func() (CommandOutput, error) {
		err := cmd.Wait()
		result := CommandOutput{Stdout: stdoutBuf.Bytes(), Stderr: stderrBuf.Bytes(), ExitCode: cmd.ProcessState.ExitCode(), Signal: exitSignal(cmd.ProcessState)}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = nil
		}
		return CheckExitCode(c, result, err)
	}), nil
}

func (host Host) Run(c Command) (CommandOutput, error) {
	h, err := host.Start(c)
	if err != nil || c.Detach {
		return CommandOutput{}, err
	}
	return h.Wait()
}

func (host Host) Read(c Command) (string, error) {
	c.Stdout = Capture
	return readText(host.Run(c))
}
func readText(out CommandOutput, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if !utf8.Valid(out.Stdout) {
		return "", errors.New("stream did not contain valid UTF-8")
	}
	return strings.TrimRight(string(out.Stdout), "\r\n"), nil
}
