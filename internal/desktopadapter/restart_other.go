//go:build !unix

package desktopadapter

import "os/exec"

// Only macOS asks for a process group.
func ownGroup(*exec.Cmd) {}
