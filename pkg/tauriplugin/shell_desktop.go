//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	shell "github.com/choism4/gouri/internal/port/tauripluginshell"
)

// ShellFor corresponds to ShellExt::shell. These are trusted backend
// operations. Choose the program and validate arguments in Go. The
// plugin's separate frontend commands still require capability grants.
func ShellFor(app Manager) (*ShellService, error) {
	s, _, err := find[*shell.Shell](app, "shell")
	if err != nil {
		return nil, err
	}
	return s, nil
}

// ShellService is the shell plugin registered on the application.
type ShellService = shell.Shell
type (
	ShellCommand     = shell.Command
	ShellChild       = shell.CommandChild
	ShellEvent       = shell.CommandEvent
	ShellEventKind   = shell.CommandEventKind
	ShellTermination = shell.TerminatedPayload
	ShellExitStatus  = shell.ExitStatus
	ShellOutput      = shell.Output
	ShellProgram     = shell.Program
)

const (
	ShellStdout     = shell.EventStdout
	ShellStderr     = shell.EventStderr
	ShellTerminated = shell.EventTerminated
	ShellError      = shell.EventError
)

// ParseShellProgram recognizes the programs supported by ShellService.Open.
func ParseShellProgram(name string) (ShellProgram, error) { return shell.ParseProgram(name) }
