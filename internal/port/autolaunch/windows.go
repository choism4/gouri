// Copyright (c) 2022 zzzgydi
// SPDX-License-Identifier: MIT
//
// Translated from auto-launch 0.6.1, src/windows.rs and src/windows_command_line.rs, with WindowsEnableMode::Dynamic.

package autolaunch

import (
	"errors"
	"strings"
)

const (
	runKey             = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
	taskManagerKey     = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	taskManagerEnabled = "\x02\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
)

// A root is one of the two parts of the registry that have the keys.
type root int

const (
	localMachine root = iota
	currentUser
)

var (
	errNotFound     = errors.New("no such key or value")
	errAccessDenied = errors.New("access denied")
)

// registry is the part of windows-registry that is needed. Its errors are errNotFound, or have errAccessDenied in them, or
// are others.
type registry interface {
	// setString makes the key if it does not exist.
	setString(r root, key, name, value string) error
	// setBytes and remove need the key.
	setBytes(r root, key, name, value string) error
	remove(r root, key, name string) error
	// hasString is an error if the value is no string.
	hasString(r root, key, name string) error
	bytes(r root, key, name string) (string, error)
}

func (a *AutoLaunch) enableWindows(reg registry) error {
	command, err := buildCommandLine(a.Path, a.Args)
	if err != nil {
		return err
	}
	err = a.enableWithRoot(reg, localMachine, command)
	if errors.Is(err, errAccessDenied) {
		err = a.enableWithRoot(reg, currentUser, command)
	}
	return err
}

func (a *AutoLaunch) enableWithRoot(reg registry, r root, command string) error {
	if err := reg.setString(r, runKey, a.Name, command); err != nil {
		return err
	}
	// The person may have switched it off in the task manager.
	if err := reg.setBytes(r, taskManagerKey, a.Name, taskManagerEnabled); err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	return nil
}

func (a *AutoLaunch) disableWindows(reg registry) error {
	if err := reg.remove(localMachine, runKey, a.Name); err != nil && !errors.Is(err, errAccessDenied) && !errors.Is(err, errNotFound) {
		return err
	}
	if err := reg.remove(currentUser, runKey, a.Name); err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	return nil
}

func (a *AutoLaunch) isEnabledWindows(reg registry) (bool, error) {
	registered := false
	for _, r := range []root{localMachine, currentUser} {
		err := reg.hasString(r, runKey, a.Name)
		if registered = err == nil; registered {
			break
		}
		if !errors.Is(err, errNotFound) {
			return false, err
		}
	}
	if !registered {
		return false, nil
	}
	for _, r := range []root{localMachine, currentUser} {
		value, err := reg.bytes(r, taskManagerKey, a.Name)
		if errors.Is(err, errNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if n := len(value); n >= 8 && value[n-8:] != "\x00\x00\x00\x00\x00\x00\x00\x00" {
			return false, nil // the time at which the person switched it off
		}
	}
	return true, nil
}

func buildCommandLine(path string, args []string) (string, error) {
	if inner, ok := strings.CutPrefix(path, `"`); ok {
		if inner, ok = strings.CutSuffix(inner, `"`); ok {
			path = inner
		}
	}
	if path == "" || strings.ContainsAny(path, "\x00\"") {
		return "", errors.New("app_path must be nonempty and contain no embedded quotes or NUL characters")
	}
	var command strings.Builder
	command.WriteString(`"` + path + `"`)
	for _, arg := range args {
		if strings.Contains(arg, "\x00") {
			return "", errors.New("startup arguments cannot contain NUL characters")
		}
		command.WriteByte(' ')
		pushArgument(&command, arg)
	}
	return command.String(), nil
}

// pushArgument uses the rules of the C runtime of Windows, not those of a shell.
func pushArgument(command *strings.Builder, arg string) {
	if arg != "" && !strings.ContainsAny(arg, " \t\"") {
		command.WriteString(arg)
		return
	}
	command.WriteByte('"')
	backslashes := 0
	for _, c := range []byte(arg) {
		if c == '\\' {
			backslashes++
			continue
		}
		count := backslashes
		if c == '"' {
			count = backslashes*2 + 1
		}
		command.WriteString(strings.Repeat(`\`, count))
		command.WriteByte(c)
		backslashes = 0
	}
	command.WriteString(strings.Repeat(`\`, backslashes*2)) // or they would escape the quote
	command.WriteByte('"')
}
