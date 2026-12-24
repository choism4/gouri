//go:build unix

package tauripluginshell

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureCmdPlatform(cmd *exec.Cmd, processGroup bool) {
	if processGroup {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
}

func killProcessGroup(c *sharedChild) error {
	pgid := int(c.id())
	if pgid == 0 {
		return nil
	}
	if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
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
