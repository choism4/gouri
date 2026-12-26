// Copyright 2015 Sebastian Thiel
// SPDX-License-Identifier: MIT
//
// Translated from open 5.4.5, src/wsl.rs. isWSL does what the crate is-wsl does.

package open

import (
	_ "embed"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

//go:embed powershell.ps1
var powershell string

func isWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	for _, name := range []string{"/proc/sys/kernel/osrelease", "/proc/version"} {
		if text, err := os.ReadFile(name); err == nil && strings.Contains(strings.ToLower(string(text)), "microsoft") {
			return !isDocker()
		}
	}
	return false
}

func isDocker() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	text, err := os.ReadFile("/proc/self/cgroup")
	return err == nil && strings.Contains(string(text), "docker")
}

func wslCommand(path string) launcher {
	return launcher{
		cmd: exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", powershell),
		env: []string{
			"OPEN_RS_TARGET=" + interopPath(path, os.Getenv("WSL_DISTRO_NAME")),
			"WSLENV=" + wslenvWithTarget(os.Getenv("WSLENV")),
		},
		retry: true,
	}
}

func wslenvWithTarget(existing string) string {
	if existing == "" {
		return "OPEN_RS_TARGET"
	}
	return "OPEN_RS_TARGET:" + existing
}

func interopPath(path, distro string) string {
	if !strings.HasPrefix(path, "/") {
		return path
	}
	if p, ok := drvfsPath(path); ok {
		return p
	}
	if distro == "" {
		return path
	}
	return `\\wsl$\` + distro + strings.ReplaceAll(path, "/", `\`)
}

func drvfsPath(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/mnt/")
	if !ok || rest == "" {
		return "", false
	}
	drive := rest[0] &^ 0x20
	if drive < 'A' || drive > 'Z' {
		return "", false
	}
	rest = rest[1:]
	if rest == "" {
		return string(rune(drive)) + `:\`, true
	}
	rest, ok = strings.CutPrefix(rest, "/")
	if !ok {
		return "", false
	}
	return string(rune(drive)) + `:\` + strings.ReplaceAll(rest, "/", `\`), true
}
