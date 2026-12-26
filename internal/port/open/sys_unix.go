//go:build !windows && !js && !wasip1 && !plan9

package open

import (
	"os"
	"os/exec"
	"syscall"
)

func rawStatus(state *os.ProcessState) (uint32, bool) {
	status, ok := state.Sys().(syscall.WaitStatus)
	return uint32(status), ok
}

func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
