// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/open.rs.

package tauripluginshell

import (
	"github.com/choism4/gouri/internal/port/open"
	"github.com/choism4/gouri/internal/port/tauripluginshell/program"
)

// Program mirrors open::Program.
type Program = program.Program

const (
	ProgramOpen      = program.Open
	ProgramStart     = program.Start
	ProgramXdgOpen   = program.XdgOpen
	ProgramGio       = program.Gio
	ProgramGnomeOpen = program.GnomeOpen
	ProgramKdeOpen   = program.KdeOpen
	ProgramWslView   = program.WslView
	ProgramFirefox   = program.Firefox
	ProgramChrome    = program.Chrome
	ProgramChromium  = program.Chromium
	ProgramSafari    = program.Safari
)

// ParseProgram mirrors Program::from_str.
func ParseProgram(s string) (Program, error) {
	p, err := program.Parse(s)
	if err != nil {
		return "", errUnknownProgramName(s)
	}
	return p, nil
}

// openDetached is open::that_detached or open::with_detached.
func openDetached(path string, program string) error {
	if program != "" {
		return open.WithDetached(path, program)
	}
	return open.ThatDetached(path)
}

// Open mirrors open::open.
func Open(scope *OpenScope, path string, with *Program) error {
	if scope != nil {
		return scope.Open(path, with)
	}
	prog := ""
	if with != nil {
		prog = with.Name()
	}
	return openDetached(path, prog)
}
