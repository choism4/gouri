//go:build windows

package tauripluginshell

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

const (
	createNoWindow  = 0x08000000
	createSuspended = 0x00000004
)

func configureCmdPlatform(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

// startCmd starts the child of Command::spawn. Only spawn makes a job object;
// execute runs the plain std::process::Command.
func startCmd(cmd *exec.Cmd, processGroup bool) (*jobObject, error) {
	if !processGroup {
		return nil, cmd.Start()
	}
	// Start suspended so nothing can be spawned before the child is in the job.
	cmd.SysProcAttr.CreationFlags = createNoWindow | createSuspended
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	job, err := assignJobObject(cmd.Process)
	if err != nil {
		// Don't leave the suspended child behind.
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return nil, err
	}
	return job, nil
}

// pipe is os_pipe 1.2.4, src/windows.rs: CreatePipe, whose handles block, as os.Pipe does.
func pipe() (r, w *os.File, err error) { return os.Pipe() }

// killProcess mirrors std::process::Child::kill: TerminateProcess returns
// ERROR_ACCESS_DENIED if the process has already ended, which is no error.
func killProcess(p *os.Process) error {
	err := p.Kill()
	if err == nil || errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return nil
	}
	return err
}

// sendKill mirrors CommandChild::send_kill.
func (c *CommandChild) sendKill() error {
	// No early return when the child already exited: the rest of its job object
	// may still be running.
	if c.job != nil {
		return c.job.terminate()
	}
	return c.inner.kill()
}

func exitCodeAndSignal(state *os.ProcessState) (*int32, *int32) {
	if state == nil {
		return nil, nil
	}
	code := int32(state.ExitCode())
	return &code, nil
}
