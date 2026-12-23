// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/git/mod.rs.
// All external `git` invocations go through util.Runner with explicit argv slices.

package git

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Git mirrors cargo_mobile2::util::git::Git.
type Git struct {
	Root   string
	Runner util.Runner
}

// New mirrors Git::new.
func New(root string, runner util.Runner) Git {
	return Git{Root: root, Runner: runner}
}

// Command mirrors Git::command (returns a Command scoped with -C root).
func (g Git) Command(args ...string) util.Command {
	full := make([]string, 0, 2+len(args))
	full = append(full, "-C", g.Root)
	full = append(full, args...)
	return util.Command{Program: "git", Args: full}
}

// CommandParse mirrors Git::command_parse (splits argStr on ASCII spaces).
// Prefer Command(args...) for arguments that may contain spaces.
func (g Git) CommandParse(argStr string) util.Command {
	parts := strings.Split(argStr, " ")
	return g.Command(parts...)
}

// Init mirrors Git::init.
func (g Git) Init() error {
	if _, err := os.Stat(filepath.Join(g.Root, ".git")); err == nil {
		return nil
	}
	_, err := util.RunCommand(g.Runner, g.Command("init"))
	return err
}

// Config mirrors Git::config.
func (g Git) Config() (*string, error) {
	p := filepath.Join(g.Root, ".git", "config")
	if _, err := os.Stat(p); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	s := string(b)
	return &s, nil
}

// Modules mirrors Git::modules.
func (g Git) Modules() (*string, error) {
	p := filepath.Join(g.Root, ".gitmodules")
	if _, err := os.Stat(p); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	s := string(b)
	return &s, nil
}

// UserName mirrors Git::user_name (trims trailing newline matching duct::read).
func (g Git) UserName() (string, error) {
	out, err := util.RunCommand(g.Runner, g.Command("config", "user.name"))
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out.Stdout), "\r\n"), nil
}

// UserEmail mirrors Git::user_email (trims trailing newline matching duct::read).
func (g Git) UserEmail() (string, error) {
	out, err := util.RunCommand(g.Runner, g.Command("config", "user.email"))
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out.Stdout), "\r\n"), nil
}
