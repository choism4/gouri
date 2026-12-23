// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Go-only test double for the mobile Executor.

package util

import (
	"errors"
	"slices"
	"sync"
	"time"
)

// HandleEvent indexes Calls, so overlapping handles can be distinguished.
type HandleEvent struct {
	Call      int
	Operation string
	Timeout   time.Duration
}

type Invocation struct {
	Operation string // "start", "read" or "run"
	Command   Command
}

// Response separates launch failures from completion. Leave Until nil for
// an immediate exit or close it to finish a simulated live command.
type Response struct {
	StartErr, WaitErr error
	Output            CommandOutput
	Until             <-chan struct{}
}

// Recorder snapshots the entire expression before the caller can reuse it.
// Respond runs without the lock, so a test can inspect Calls from a callback.
type Recorder struct {
	Respond func(Invocation) Response
	mu      sync.Mutex
	calls   []Invocation
	events  []HandleEvent
}

func (r *Recorder) Calls() []Invocation {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := make([]Invocation, len(r.calls))
	for i, v := range r.calls {
		calls[i] = Invocation{v.Operation, v.Command.snapshot()}
	}
	return calls
}

func (r *Recorder) Events() []HandleEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

func (r *Recorder) launch(op string, c Command) (*Handle, error) {
	if err := validate(c); err != nil {
		return nil, err
	}
	c = c.snapshot()
	r.mu.Lock()
	index := len(r.calls)
	r.calls = append(r.calls, Invocation{op, c})
	r.mu.Unlock()
	var res Response
	if r.Respond != nil {
		res = r.Respond(Invocation{op, c.snapshot()})
	}
	if res.StartErr != nil {
		return nil, &StartError{res.StartErr}
	}
	res.Output = res.Output.snapshot()
	codes := res.Output.PipeExitCodes
	if c.PipeTo == nil && len(codes) != 0 || c.PipeTo != nil && (len(codes) != 2 || res.Output.Signal != 0 || res.Output.ExitCode != 0) {
		return nil, &StartError{errors.New("pipeline response requires exactly two PipeExitCodes and no aggregate status")}
	}
	killed := make(chan struct{})
	kill := sync.OnceFunc(func() {
		close(killed)
	})
	h := supervise(func() error { kill(); return nil }, func() (CommandOutput, error) {
		if res.Until != nil {
			select {
			case <-res.Until:
			case <-killed:
				if c.PipeTo == nil {
					return CheckExitCode(c, CommandOutput{ExitCode: -1}, nil)
				}
				codes[0], codes[1] = -1, -1
			}
		}
		_, out, stderr := c.streams()
		if right := c.PipeTo; right != nil {
			_, ro, re := right.streams()
			if ro == Capture {
				out = Capture
			}
			if re == Capture {
				stderr = Capture
			}
			// Duct prefers a checked failure, then a nonzero status, right first.
			if codes[1] != 0 && (!right.Unchecked || codes[0] == 0 || c.Unchecked) {
				c = *right
				res.Output.ExitCode = codes[1]
			} else {
				res.Output.ExitCode = codes[0]
			}
		}
		if out != Capture {
			res.Output.Stdout = nil
		}
		if stderr != Capture {
			res.Output.Stderr = nil
		}
		return CheckExitCode(c, res.Output, res.WaitErr)
	})
	if op == "start" {
		h.observe = func(operation string, d time.Duration) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.events = append(r.events, HandleEvent{index, operation, d})
		}
	}
	return h, nil
}

func (r *Recorder) Start(c Command) (*Handle, error) { return r.launch("start", c) }
func (r *Recorder) Run(c Command) (CommandOutput, error) {
	h, err := r.launch("run", c)
	if err != nil || c.Detach {
		return CommandOutput{}, err
	}
	return h.Wait()
}
func (r *Recorder) Read(c Command) (string, error) {
	c.Stdout = Capture
	h, err := r.launch("read", c)
	if err != nil || c.Detach {
		return "", err
	}
	return readText(h.Wait())
}

// Formatters deliberately omit values even for %#v in failed assertions.
func (Invocation) String() string      { return "Invocation" }
func (Invocation) GoString() string    { return "Invocation" }
func (Command) String() string         { return "Command" }
func (Command) GoString() string       { return "Command" }
func (CommandOutput) String() string   { return "CommandOutput" }
func (CommandOutput) GoString() string { return "CommandOutput" }
func (Response) String() string        { return "Response" }
func (Response) GoString() string      { return "Response" }
func (*ExitError) GoString() string    { return "ExitError" }
func (*Recorder) String() string       { return "Recorder" }
func (*Recorder) GoString() string     { return "Recorder" }
