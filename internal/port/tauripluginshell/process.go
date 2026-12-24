// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/process/mod.rs.
// shared_child 1.1.2 is mapped directly onto Go's os/exec.Cmd guarded by a
// sync.Mutex so wait(), tryWait(), kill(), and id() can execute concurrently
// without racing on Process.Wait.

package tauripluginshell

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const newlineByte = '\n'

// TerminatedPayload mirrors process::TerminatedPayload.
type TerminatedPayload struct {
	Code   *int32 `json:"code"`
	Signal *int32 `json:"signal"`
}

// CommandEvent mirrors process::CommandEvent.
type CommandEvent struct {
	Kind       CommandEventKind
	Data       []byte
	Error      string
	Terminated TerminatedPayload
}

type CommandEventKind uint8

const (
	EventStderr CommandEventKind = iota
	EventStdout
	EventError
	EventTerminated
)

// sharedChild mirrors the subset of shared_child 1.1.2 used by tauri-plugin-shell.
type sharedChild struct {
	mu       sync.Mutex
	waitOnce sync.Once
	cmd      *exec.Cmd
	pid      uint32
	done     bool
	err      error
}

func newSharedChild(cmd *exec.Cmd) *sharedChild {
	pid := uint32(0)
	if cmd.Process != nil {
		pid = uint32(cmd.Process.Pid)
	}
	return &sharedChild{
		cmd: cmd,
		pid: pid,
	}
}

func (c *sharedChild) id() uint32 { return c.pid }

func (c *sharedChild) wait() (*os.ProcessState, error) {
	c.waitOnce.Do(func() {
		err := c.cmd.Wait()
		c.mu.Lock()
		c.done = true
		c.err = err
		c.mu.Unlock()
	})
	c.mu.Lock()
	state := c.cmd.ProcessState
	err := c.err
	c.mu.Unlock()
	return state, err
}

func (c *sharedChild) kill() error {
	c.mu.Lock()
	done := c.done
	proc := c.cmd.Process
	c.mu.Unlock()
	if done || proc == nil {
		return nil
	}
	return proc.Kill()
}

// CommandChild mirrors process::CommandChild.
type CommandChild struct {
	inner        *sharedChild
	stdinWriter  io.WriteCloser
	processGroup bool
	killOnDrop   bool
}

// Write mirrors CommandChild::write.
func (c *CommandChild) Write(buf []byte) error {
	_, err := c.stdinWriter.Write(buf)
	return err
}

// Kill mirrors CommandChild::kill: sends kill (or killpg when processGroup is set)
// and waits for the child to exit.
func (c *CommandChild) Kill() error {
	if err := c.sendKill(); err != nil {
		return err
	}
	c.killOnDrop = false
	_, err := c.inner.wait()
	if err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			return nil
		}
		return err
	}
	return nil
}

func (c *CommandChild) sendKill() error {
	if c.processGroup {
		return killProcessGroup(c.inner)
	}
	return c.inner.kill()
}

// PID mirrors CommandChild::pid.
func (c *CommandChild) PID() uint32 { return c.inner.id() }

// Command mirrors process::Command.
type Command struct {
	program      string
	args         []string
	cwd          string
	envClear     bool
	env          map[string]string
	rawOut       bool
	processGroup bool
	killOnDrop   bool
}

// NewCommand mirrors Command::new.
func NewCommand(program string) *Command {
	slog.Debug("Creating sidecar " + program)
	return &Command{
		program: program,
		env:     map[string]string{},
	}
}

// NewSidecarCommand mirrors Command::new_sidecar.
func NewSidecarCommand(program string) (*Command, error) {
	p, err := relativeCommandPath(program)
	if err != nil {
		return nil, err
	}
	return NewCommand(p), nil
}

func (c *Command) Arg(arg string) *Command {
	c.args = append(c.args, arg)
	return c
}

func (c *Command) Args(args ...string) *Command {
	c.args = append(c.args, args...)
	return c
}

func (c *Command) EnvClear() *Command {
	c.envClear = true
	c.env = map[string]string{}
	return c
}

func (c *Command) Envs(envs map[string]string) *Command {
	if c.env == nil {
		c.env = map[string]string{}
	}
	for k, v := range envs {
		c.env[k] = v
	}
	return c
}

func (c *Command) CurrentDir(cwd string) *Command {
	c.cwd = cwd
	return c
}

func (c *Command) SetRawOut(raw bool) *Command {
	c.rawOut = raw
	return c
}

func (c *Command) SetProcessGroup(pg bool) *Command {
	c.processGroup = pg
	return c
}

func (c *Command) KillOnDrop(k bool) *Command {
	c.killOnDrop = k
	return c
}

func (c *Command) buildExecCmd() *exec.Cmd {
	cmd := exec.Command(c.program, c.args...)
	if c.cwd != "" {
		cmd.Dir = c.cwd
	}
	if c.envClear {
		cmd.Env = []string{}
	} else if len(c.env) > 0 {
		cmd.Env = os.Environ()
	}
	for k, v := range c.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	configureCmdPlatform(cmd, c.processGroup)
	return cmd
}

func relativeCommandPath(command string) (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	exeDir := filepath.Dir(exePath)
	if exeDir == exePath {
		return "", errCurrentExeHasNoParent()
	}
	baseDir := exeDir
	if filepath.Base(exeDir) == "deps" {
		baseDir = filepath.Dir(exeDir)
	}
	cmdPath := filepath.Join(baseDir, command)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Ext(cmdPath), ".exe") {
			cmdPath += ".exe"
		}
	} else {
		if filepath.Ext(cmdPath) == ".exe" {
			cmdPath = strings.TrimSuffix(cmdPath, ".exe")
		}
	}
	return cmdPath, nil
}

// Spawn mirrors Command::spawn.
func (c *Command) Spawn() (<-chan CommandEvent, *CommandChild, error) {
	cmd := c.buildExecCmd()
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, err
	}
	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	shared := newSharedChild(cmd)
	ch := make(chan CommandEvent, 16)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		pipeReader(stdoutPipe, ch, EventStdout, c.rawOut)
	}()
	go func() {
		defer wg.Done()
		pipeReader(stderrPipe, ch, EventStderr, c.rawOut)
	}()
	go func() {
		// Terminated must be the last event: drain stdout/stderr readers first.
		wg.Wait()
		state, err := shared.wait()
		if err != nil {
			if _, ok := err.(*exec.ExitError); !ok {
				ch <- CommandEvent{Kind: EventError, Error: err.Error()}
				close(ch)
				return
			}
		}
		code, sig := exitCodeAndSignal(state)
		ch <- CommandEvent{
			Kind:       EventTerminated,
			Terminated: TerminatedPayload{Code: code, Signal: sig},
		}
		close(ch)
	}()

	return ch, &CommandChild{
		inner:        shared,
		stdinWriter:  stdinPipe,
		processGroup: c.processGroup,
		killOnDrop:   c.killOnDrop,
	}, nil
}

// Output mirrors Command::output (using std::process::Command::output directly in execute).
func (c *Command) Output() (stdout []byte, stderr []byte, code *int32, signal *int32, err error) {
	cmd := c.buildExecCmd()
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr != nil {
		if _, ok := runErr.(*exec.ExitError); !ok {
			return nil, nil, nil, nil, runErr
		}
	}
	code, signal = exitCodeAndSignal(cmd.ProcessState)
	return outBuf.Bytes(), errBuf.Bytes(), code, signal, nil
}

func pipeReader(r io.Reader, ch chan<- CommandEvent, kind CommandEventKind, raw bool) {
	br := bufio.NewReader(r)
	if raw {
		buf := make([]byte, 4096)
		for {
			n, err := br.Read(buf)
			if n > 0 {
				cp := make([]byte, n)
				copy(cp, buf[:n])
				ch <- CommandEvent{Kind: kind, Data: cp}
			}
			if err != nil {
				if err != io.EOF {
					ch <- CommandEvent{Kind: EventError, Error: err.Error()}
				}
				return
			}
		}
	}
	// Line-buffered mode: strip trailing \r / \n matching tauri::utils::io::read_line.
	for {
		line, err := readLineStripCRLF(br)
		if len(line) > 0 {
			ch <- CommandEvent{Kind: kind, Data: line}
		}
		if err != nil {
			if err != io.EOF {
				ch <- CommandEvent{Kind: EventError, Error: err.Error()}
			}
			return
		}
	}
}

func readLineStripCRLF(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			if err == io.EOF {
				return buf, io.EOF
			}
			return buf, err
		}
		if b == '\n' {
			return buf, nil
		}
		if b == '\r' {
			if next, perr := r.Peek(1); perr == nil && len(next) == 1 && next[0] == '\n' {
				_, _ = r.ReadByte()
			}
			return buf, nil
		}
		buf = append(buf, b)
	}
}
