//go:build !windows

package proctree

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// killAfterEnd: the number of a group is free when its last process has ended, so it may be that
// of another group by the time of a late Stop.
const killAfterEnd = false

// tree is the process group that the command leads, or in the foreground its descendants.
type tree struct{ foreground, signalled bool }

func (p *Process) start() error {
	if p.foreground {
		p.tree.foreground = true
		return p.cmd.Start()
	}
	if p.cmd.SysProcAttr == nil {
		p.cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	if !p.cmd.SysProcAttr.Setsid { // a new session is a new group too
		p.cmd.SysProcAttr.Setpgid = true
	}
	return p.cmd.Start()
}

func (t *tree) kill(cmd *exec.Cmd, force bool) {
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	// Once the command has ended, its number may be that of another process or group. Only the
	// group that got SIGTERM a moment ago can still be meant.
	ended := cmd.Process.Signal(syscall.Signal(0)) != nil
	t.signalled = t.signalled || !ended
	if !t.signalled || ended && t.foreground {
		return
	}
	if t.foreground {
		// A parent comes before its children, or a shell would go on with its next command.
		pids := descendants(cmd.Process.Pid)
		_ = cmd.Process.Signal(signal)
		for _, pid := range pids {
			_ = syscall.Kill(pid, signal)
		}
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, signal); err != nil {
		_ = cmd.Process.Signal(signal)
	}
}

func (*tree) release() {}

// descendants lists the processes below pid, each after its parent.
func descendants(pid int) (pids []int) {
	children := map[int][]int{}
	// Small Linux images have no ps, and macOS has no /proc.
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, name := range stats {
		var child, parent int
		var state string
		stat, _ := os.ReadFile(name)
		// The name of the program is in parentheses and may contain anything.
		_, _ = fmt.Sscan(string(stat), &child)
		if _, err := fmt.Sscan(string(stat[bytes.LastIndexByte(stat, ')')+1:]), &state, &parent); err == nil {
			children[parent] = append(children[parent], child)
		}
	}
	if len(stats) == 0 {
		out, _ := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
		for line := range bytes.Lines(out) {
			var child, parent int
			if _, err := fmt.Sscan(string(line), &child, &parent); err == nil {
				children[parent] = append(children[parent], child)
			}
		}
	}
	for next := []int{pid}; len(next) > 0; next = next[1:] {
		found := children[next[0]]
		delete(children, next[0]) // the list is not of one moment, so it could have a circle
		pids, next = append(pids, found...), append(next, found...)
	}
	return pids
}
