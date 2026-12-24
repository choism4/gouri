// Package proctree runs a command and can end it together with the processes it started.
//
// On Windows they are in a job object, which knows them also when their parent has ended, and
// which Windows ends when gouri ends without stopping them. A process that asks to leave the job
// may do so. On macOS and Linux they are the process group of the command: a process that leaves
// the group or ignores SIGTERM may live on, as with tauri-cli.
//
// Such a group is not in the foreground of the terminal, so the command cannot read from it: its
// input must be something else. A command that gets the input of gouri is started with
// StartForeground or RunForeground. It stays in the group of gouri, and Ctrl+C reaches it and
// what it started from the terminal, as with tauri-cli. If only the context ends, or Stop is
// called, there is no group to signal. Then the command and its descendants get the signals one by
// one, which misses a process whose parent has ended. On Windows there is no difference.
//
// The output goes where the fields of the exec.Cmd say. A writer that is no *os.File gets it
// through a pipe, and the command then only counts as ended when no process holds the pipe any
// more. Cmd.WaitDelay limits this, as it does without this package.
package proctree

import (
	"context"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

const (
	grace      = 3 * time.Second // from the request to end until the command is killed
	afterGrace = time.Second     // until Stop no longer waits for the output
)

// Process is a running command and the processes it started. Stop or Release has to follow, and
// the first of them decides.
type Process struct {
	// NoJob says on Windows why there is no job object. The tree is then ended with taskkill,
	// which misses a process whose parent has ended.
	NoJob error

	cmd        *exec.Cmd
	foreground bool
	tree       tree
	done       chan struct{} // the command has ended and its output is complete
	err        error         // of the command, once done is closed
	decided    sync.Once     // for the first Stop or Release
	stopped    chan struct{} // Stop was first and has returned
	released   atomic.Bool   // Release was first
}

// Start starts cmd, which must not have a context of its own. When ctx is done, it is stopped.
func Start(ctx context.Context, cmd *exec.Cmd) (*Process, error) {
	return startIn(ctx, cmd, false)
}

// StartForeground is Start for a command that may read from the terminal.
func StartForeground(ctx context.Context, cmd *exec.Cmd) (*Process, error) {
	return startIn(ctx, cmd, true)
}

func startIn(ctx context.Context, cmd *exec.Cmd, foreground bool) (*Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, foreground: foreground, done: make(chan struct{}), stopped: make(chan struct{})}
	if err := p.start(); err != nil {
		return nil, err
	}
	unwatch := context.AfterFunc(ctx, p.Stop)
	go func() {
		p.err = cmd.Wait()
		if !unwatch() && !p.released.Load() && p.err == nil {
			p.err = ctx.Err() // it ended well, but not by itself
		}
		close(p.done)
	}()
	return p, nil
}

// Run runs cmd to its end. What it leaves running goes on, unless ctx was done before.
func Run(ctx context.Context, cmd *exec.Cmd) error {
	return run(Start(ctx, cmd))
}

// RunForeground is Run for a command that may read from the terminal.
func RunForeground(ctx context.Context, cmd *exec.Cmd) error {
	return run(StartForeground(ctx, cmd))
}

func run(p *Process, err error) error {
	if err != nil {
		return err
	}
	defer p.Release()
	return p.Wait()
}

// Done is closed when the command has ended and its output is complete.
func (p *Process) Done() <-chan struct{} { return p.done }

// Wait waits for the end and returns the error of exec.Cmd.Wait, or that of the
// context if it stopped a command that then ended without an error. After a Stop that a process
// outside the tree kept from completing the output, it returns exec.ErrWaitDelay; the writers of
// the command may then still be in use.
func (p *Process) Wait() error {
	select {
	case <-p.done:
		return p.err
	case <-p.stopped:
	}
	select {
	case <-p.done:
		return p.err
	default:
		return exec.ErrWaitDelay
	}
}

// Stop ends the command and the processes it started, and returns after a few seconds at the
// latest. On Windows it also ends what a command that has ended by itself left running. After a
// Release it does nothing.
func (p *Process) Stop() {
	p.decided.Do(func() {
		defer close(p.stopped)
		defer p.tree.release()
		select {
		case <-p.done:
			if killAfterEnd {
				p.tree.kill(p.cmd, false)
			}
			return
		default:
		}
		for _, wait := range []time.Duration{grace, afterGrace} {
			p.tree.kill(p.cmd, wait != grace)
			select {
			case <-p.done:
				return
			case <-time.After(wait):
			}
		}
	})
}

// Release lets go of what is still running. It goes on, also when the context is done later and
// after the end of gouri.
func (p *Process) Release() {
	p.decided.Do(func() {
		p.released.Store(true)
		p.tree.release()
	})
}
