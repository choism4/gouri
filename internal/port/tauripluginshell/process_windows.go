//go:build windows

package tauripluginshell

import (
	"os"
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func configureCmdPlatform(cmd *exec.Cmd, _ bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

func killProcessGroup(c *sharedChild) error {
	// Windows JobObject assignment via CreateProcess(CREATE_SUSPENDED) is not
	// exposed by Go's os/exec; fall back to terminating the direct child.
	return c.kill()
}

func exitCodeAndSignal(state *os.ProcessState) (*int32, *int32) {
	if state == nil {
		return nil, nil
	}
	code := int32(state.ExitCode())
	return &code, nil
}
