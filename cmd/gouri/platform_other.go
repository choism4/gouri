//go:build !windows

package main

import (
	"os/exec"
)

func hostExeSuffix() string {
	return ""
}

// shellCommand runs script through `sh -c`, like tauri-cli hooks on Unix.
func shellCommand(script string) *exec.Cmd {
	return exec.Command("sh", "-c", script)
}

func windowsSDKSignTool() string { return "" }
