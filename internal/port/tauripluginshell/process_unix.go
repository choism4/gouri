//go:build unix

package tauripluginshell

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureCmdPlatform(*exec.Cmd) {}

// jobObject is what Windows has for a process group.
type jobObject struct{}

func (*jobObject) close() {}

// startCmd starts the child of Command::spawn. Only spawn makes a process group;
// execute runs the plain std::process::Command.
func startCmd(cmd *exec.Cmd, processGroup bool) (*jobObject, error) {
	if processGroup {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	return nil, cmd.Start()
}

// pipe translates os_pipe 1.2.4, src/unix.rs. Both ends stay in blocking mode, as
// upstream. The ends of os.Pipe are not: one poller thread would then wait for both
// streams of a child, and it wakes the readers of one round in reverse, so that what
// the child wrote to stderr overtook what it had written to stdout before.
func pipe() (r, w *os.File, err error) {
	var fds [2]int
	// See syscall.ForkLock: no child may start between the two calls.
	syscall.ForkLock.RLock()
	err = syscall.Pipe(fds[:])
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, os.NewSyscallError("pipe", err)
	}
	return os.NewFile(uintptr(fds[0]), "|0"), os.NewFile(uintptr(fds[1]), "|1"), nil
}

// killProcess mirrors std::process::Child::kill: a child that has been waited
// for is no error.
func killProcess(p *os.Process) error {
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// sendKill mirrors CommandChild::send_kill.
func (c *CommandChild) sendKill() error {
	// No early return when the child already exited: the rest of its process
	// group may still be running.
	if !c.processGroup {
		return c.inner.kill()
	}
	// The pgid can't be reused while the group has members, so this is safe even
	// after the group leader was reaped. ESRCH: every process in the group
	// already exited.
	if err := syscall.Kill(-int(c.inner.id()), syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func exitCodeAndSignal(state *os.ProcessState) (*int32, *int32) {
	if state == nil {
		return nil, nil
	}
	ws, ok := state.Sys().(syscall.WaitStatus)
	if !ok {
		code := int32(state.ExitCode())
		return &code, nil
	}
	if ws.Signaled() {
		sig := int32(ws.Signal())
		return nil, &sig
	}
	code := int32(ws.ExitStatus())
	return &code, nil
}
