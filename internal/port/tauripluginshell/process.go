// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/process/mod.rs.
// shared_child 1.1.2 is mapped onto os.Process, whose Wait and Kill can run at
// the same time, and os_pipe 1.2.4 onto pipe() in process_unix.go and
// process_windows.go. tauri::utils::io::read_line is tauriutils.ReadLine.

package tauripluginshell

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// readBuffer is the capacity of std::io::BufReader. How much one read returns
// decides where ReadLine ends a line, see there.
const readBuffer = 8 * 1024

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
	process  *os.Process
	waitOnce sync.Once
	state    *os.ProcessState
	err      error
}

func (c *sharedChild) id() uint32 { return uint32(c.process.Pid) }

// wait waits for the process only. Unlike exec.Cmd.Wait it closes no pipe:
// the readers go on until every writer is gone, as upstream.
func (c *sharedChild) wait() (*os.ProcessState, error) {
	c.waitOnce.Do(func() { c.state, c.err = c.process.Wait() })
	return c.state, c.err
}

func (c *sharedChild) kill() error { return killProcess(c.process) }

// CommandChild mirrors process::CommandChild. Go runs nothing when a value goes
// out of scope: whoever lets go of a child calls Drop, or Kill, which upstream
// takes the child by value.
type CommandChild struct {
	inner        *sharedChild
	stdinWriter  *os.File
	processGroup bool       // unix
	job          *jobObject // windows
	killOnDrop   bool
	dropOnce     sync.Once
}

// Write mirrors CommandChild::write.
func (c *CommandChild) Write(buf []byte) error {
	_, err := c.stdinWriter.Write(buf)
	return rustio.Error(err)
}

// Kill mirrors CommandChild::kill: it sends a kill signal to the child, or to
// its whole process group (POSIX) or job object (Windows) with SetProcessGroup,
// and waits for the child to exit, but not for its output to be read.
func (c *CommandChild) Kill() error {
	var err error = os.ErrClosed
	c.dropOnce.Do(func() {
		defer c.release()
		if err = c.sendKill(); err != nil {
			return
		}
		c.killOnDrop = false
		_, err = c.inner.wait()
	})
	return rustio.Error(err)
}

// Drop releases the child and closes stdin. It requests termination
// when KillOnDrop is set. Kill and Drop consume the same ownership.
func (c *CommandChild) Drop() { c.dropOnce.Do(c.release) }

func (c *CommandChild) release() {
	if c.killOnDrop {
		if err := c.sendKill(); err != nil {
			slog.Error(fmt.Sprintf("Failed to kill child process %d: %v", c.inner.id(), err))
		}
	}
	_ = c.stdinWriter.Close()
	c.job.close()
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

// Env sets one environment variable on the child.
func (c *Command) Env(key, value string) *Command {
	if c.env == nil {
		c.env = map[string]string{}
	}
	c.env[key] = value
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
	configureCmdPlatform(cmd)
	return cmd
}

// relativeCommandPath mirrors process::relative_command_path.
func relativeCommandPath(command string) (string, error) {
	exePath, err := tauriutils.CurrentExe()
	if err != nil {
		return "", err
	}
	exeDir := filepath.Dir(exePath)
	if exeDir == exePath {
		return "", errCurrentExeHasNoParent()
	}
	// If a test is being run, the executable is in the "deps" directory, so we need to go up one level.
	baseDir := exeDir
	if filepath.Base(exeDir) == "deps" {
		baseDir = filepath.Dir(exeDir)
	}
	cmdPath := command // Path::join takes an absolute path as it is
	if !filepath.IsAbs(command) {
		cmdPath = filepath.Join(baseDir, command)
	}
	if runtime.GOOS == "windows" {
		if filepath.Ext(cmdPath) != ".exe" {
			cmdPath += ".exe"
		}
	} else {
		cmdPath = strings.TrimSuffix(cmdPath, ".exe")
	}
	return cmdPath, nil
}

// Spawn mirrors Command::spawn. The caller reads the channel until it is
// closed. It holds one event, as upstream, so the child waits in its write
// when nobody reads.
func (c *Command) Spawn() (<-chan CommandEvent, *CommandChild, error) {
	rx, child, err := c.spawn()
	return rx, child, rustio.Error(err)
}

func (c *Command) spawn() (<-chan CommandEvent, *CommandChild, error) {
	cmd := c.buildExecCmd()
	var ours, childs []*os.File
	closeAll := func(files []*os.File) {
		for _, f := range files {
			_ = f.Close()
		}
	}
	for range 3 {
		r, w, err := pipe()
		if err != nil {
			closeAll(append(ours, childs...))
			return nil, nil, err
		}
		if len(ours) < 2 {
			ours, childs = append(ours, r), append(childs, w)
		} else {
			ours, childs = append(ours, w), append(childs, r)
		}
	}
	stdoutReader, stderrReader, stdinWriter := ours[0], ours[1], ours[2]
	cmd.Stdout, cmd.Stderr, cmd.Stdin = childs[0], childs[1], childs[2]

	job, err := startCmd(cmd, c.processGroup)
	// The readers end when the last write end is closed, so ours have to go.
	closeAll(childs)
	if err != nil {
		closeAll(ours)
		return nil, nil, err
	}
	shared := &sharedChild{process: cmd.Process}
	tx := make(chan CommandEvent, 1)

	var readers sync.WaitGroup
	spawnPipeReader(&readers, tx, stdoutReader, EventStdout, c.rawOut)
	spawnPipeReader(&readers, tx, stderrReader, EventStderr, c.rawOut)

	go func() {
		defer close(tx)
		status, err := shared.wait()
		// Terminated must be the last event: wait for the readers to drain the pipes,
		// since a short-lived child can exit before they have read anything.
		readers.Wait()
		if err != nil {
			tx <- CommandEvent{Kind: EventError, Error: err.Error()}
			return
		}
		code, signal := exitCodeAndSignal(status)
		tx <- CommandEvent{Kind: EventTerminated, Terminated: TerminatedPayload{Code: code, Signal: signal}}
	}()

	return tx, &CommandChild{
		inner:        shared,
		stdinWriter:  stdinWriter,
		processGroup: c.processGroup,
		job:          job,
		killOnDrop:   c.killOnDrop,
	}, nil
}

// ExitStatus is process::ExitStatus. Signal termination has no exit code.
type ExitStatus struct{ code *int32 }

func (s ExitStatus) Code() *int32 {
	if s.code == nil {
		return nil
	}
	code := *s.code
	return &code
}

func (s ExitStatus) Success() bool { return s.code != nil && *s.code == 0 }

// Output is the result of the backend Command.Output method.
type Output struct {
	Status         ExitStatus
	Stdout, Stderr []byte
}

// Status waits for the process and drains both output streams.
func (c *Command) Status() (ExitStatus, error) {
	out, err := c.collect(false)
	return out.Status, err
}

// Output follows process::Command::output. It adds a newline after each
// event, even for raw output or a line that already includes a delimiter.
func (c *Command) Output() (Output, error) { return c.collect(true) }

func (c *Command) collect(capture bool) (Output, error) {
	rx, child, err := c.Spawn()
	if err != nil {
		return Output{}, err
	}
	defer child.Drop()
	var out Output
	if capture {
		out.Stdout = []byte{}
		out.Stderr = []byte{}
	}
	for event := range rx {
		switch event.Kind {
		case EventTerminated:
			out.Status.code = event.Terminated.Code
		case EventStdout:
			if capture {
				out.Stdout = append(append(out.Stdout, event.Data...), '\n')
			}
		case EventStderr:
			if capture {
				out.Stderr = append(append(out.Stderr, event.Data...), '\n')
			}
		case EventError:
			// Rust ignores a pipe read error in both aggregating methods.
		}
	}
	return out, nil
}

// execute is the JS command's conversion to std::process::Command. That
// API returns the captured bytes unchanged.
func (c *Command) execute() (stdout []byte, stderr []byte, code *int32, signal *int32, err error) {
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

// readRawBytes mirrors process::read_raw_bytes, which goes on after an error.
func readRawBytes(r *bufio.Reader, tx chan<- CommandEvent, kind CommandEventKind) {
	for {
		_, err := r.Peek(1)
		if n := r.Buffered(); n > 0 {
			buf, _ := r.Peek(n)
			tx <- CommandEvent{Kind: kind, Data: bytes.Clone(buf)}
			_, _ = r.Discard(n)
			continue
		}
		if err == io.EOF {
			return
		}
		tx <- CommandEvent{Kind: EventError, Error: err.Error()}
	}
}

// readLine mirrors process::read_line.
func readLine(r *bufio.Reader, tx chan<- CommandEvent, kind CommandEventKind) {
	for {
		var buf []byte
		n, err := tauriutils.ReadLine(r, &buf)
		if err != nil {
			tx <- CommandEvent{Kind: EventError, Error: err.Error()}
			return
		}
		if n == 0 {
			return
		}
		tx <- CommandEvent{Kind: kind, Data: buf}
	}
}

// spawnPipeReader mirrors process::spawn_pipe_reader. pipe gives a file that
// blocks its thread while it reads, so that each reader is a thread as upstream.
// It returns once the reader runs. A thread of std::thread::spawn runs at once, a
// goroutine may still be queued when the child has written to both streams, and
// then which reader the scheduler picks first decides which stream comes first.
func spawnPipeReader(wg *sync.WaitGroup, tx chan<- CommandEvent, pipe *os.File, kind CommandEventKind, raw bool) {
	wg.Add(1)
	started := make(chan struct{})
	go func() {
		defer wg.Done()
		defer func() { _ = pipe.Close() }()
		close(started)
		r := bufio.NewReaderSize(pipe, readBuffer)
		if raw {
			readRawBytes(r, tx, kind)
		} else {
			readLine(r, tx, kind)
		}
	}()
	<-started
}
