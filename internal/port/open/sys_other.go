//go:build js || wasip1 || plan9

package open

import (
	"os"
	"os/exec"
)

func rawStatus(*os.ProcessState) (uint32, bool) { return 0, false }

func detach(*exec.Cmd) {}
