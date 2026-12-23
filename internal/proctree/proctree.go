// Package proctree runs a command and can end it together with the processes it started.
//
// On Windows they are in a job object, which knows them also when their parent has ended, and
// which Windows ends when gouri ends without stopping them. A process that asks to leave the job
// may do so. On macOS and Linux they are the process group of the command: a process that leaves
// the group or ignores SIGTERM may live on, as with tauri-cli.
//
// The output goes where the fields of the exec.Cmd say. A writer that is no *os.File gets it
// through a pipe, and the command then only counts as ended when no process holds the pipe any
// more. Cmd.WaitDelay limits this, as it does without this package. The command is not in the
// foreground group of the terminal on macOS and Linux, so its input must not be the terminal.
package proctree

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

const (
	grace      = 3 * time.Second // from the request to end until the command is killed
	afterGrace = time.Second     // until Stop no longer waits for the output
)

// Process is a running command and the processes it started. Stop or Release has to follow.
type Process struct {
	// NoJob says on Windows why there is no job object. The tree is then ended with taskkill,
	// which misses a process whose parent has ended.
	NoJob error

	cmd     *exec.Cmd
	tree    tree
	done    chan struct{} // the command has ended and its output is complete
	err     error         // of the command, once done is closed
	stop    sync.Once
	stopped chan struct{}
}

// Start starts cmd, which must not have a context of its own. When ctx is done, it is stopped.
func Start(ctx context.Context, cmd *exec.Cmd) (*Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, done: make(chan struct{}), stopped: make(chan struct{})}
	if err := p.start(); err != nil {
		return nil, err
	}
	unwatch := context.AfterFunc(ctx, p.Stop)
	go func() {
		p.err = cmd.Wait()
		if !unwatch() && p.err == nil {
			p.err = ctx.Err() // it ended well, but not by itself
		}
		close(p.done)
	}()
	return p, nil
}

// Run runs cmd to its end. What it leaves running goes on, unless ctx was done before.
func Run(ctx context.Context, cmd *exec.Cmd) error {
	p, err := Start(ctx, cmd)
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
// latest. On Windows it also ends what a command that has ended by itself left running.
func (p *Process) Stop() {
	p.stop.Do(func() {
		defer close(p.stopped)
		defer p.Release()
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
	<-p.stopped
}

// Release lets go of what is still running. It goes on, also after the end of gouri.
func (p *Process) Release() { p.tree.release() }
