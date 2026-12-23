//go:build !windows

package proctree

import (
	"os/exec"
	"syscall"
)

// killAfterEnd: the number of a group is free when its last process has ended, so it may be that
// of another group by the time of a late Stop.
const killAfterEnd = false

// tree is the process group that the command leads.
type tree struct{}

func (p *Process) start() error {
	if p.cmd.SysProcAttr == nil {
		p.cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	if !p.cmd.SysProcAttr.Setsid { // a new session is a new group too
		p.cmd.SysProcAttr.Setpgid = true
	}
	return p.cmd.Start()
}

func (tree) kill(cmd *exec.Cmd, force bool) {
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	if err := syscall.Kill(-cmd.Process.Pid, signal); err != nil {
		_ = cmd.Process.Signal(signal)
	}
}

func (tree) release() {}
