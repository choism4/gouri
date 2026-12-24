// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/scope.rs.

package tauripluginshell

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// ExecuteArgsKind discriminates ExecuteArgs variants.
type ExecuteArgsKind uint8

const (
	ArgsNone ExecuteArgsKind = iota
	ArgsSingle
	ArgsList
)

// ExecuteArgs mirrors scope::ExecuteArgs.
type ExecuteArgs struct {
	Kind   ExecuteArgsKind
	Single string
	List   []string
}

func (a ExecuteArgs) IsEmpty() bool {
	switch a.Kind {
	case ArgsNone:
		return true
	case ArgsSingle:
		return a.Single == ""
	case ArgsList:
		return len(a.List) == 0
	default:
		return true
	}
}

func (a *ExecuteArgs) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*a = ExecuteArgs{Kind: ArgsNone}
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*a = ExecuteArgs{Kind: ArgsSingle, Single: s}
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err == nil {
		*a = ExecuteArgs{Kind: ArgsList, List: list}
		return nil
	}
	return fmt.Errorf("invalid execute args: %s", string(trimmed))
}

// ScopeAllowedArg mirrors scope::ScopeAllowedArg.
type ScopeAllowedArg struct {
	IsFixed   bool
	Fixed     string
	Validator *regexp.Regexp
}

// ScopeAllowedCommand mirrors scope::ScopeAllowedCommand.
type ScopeAllowedCommand struct {
	Name    string
	Command string
	Args    []ScopeAllowedArg // nil == Flag(true) (any args allowed); empty slice == Flag(false) (no args)
	Sidecar bool
}

// DecodeScopeAllowedCommand mirrors ScopeObject::deserialize for ScopeAllowedCommand.
func DecodeScopeAllowedCommand(app *tauri.AppHandle) func(acl.Value) (ScopeAllowedCommand, error) {
	return func(val acl.Value) (ScopeAllowedCommand, error) {
		raw, err := json.Marshal(val)
		if err != nil {
			return ScopeAllowedCommand{}, err
		}
		var entry Entry
		if err := json.Unmarshal(raw, &entry); err != nil {
			return ScopeAllowedCommand{}, err
		}
		var args []ScopeAllowedArg
		switch entry.Args.Kind {
		case AllowedArgsFlag:
			if entry.Args.Flag {
				args = nil // Flag(true) -> Option::None
			} else {
				args = []ScopeAllowedArg{} // Flag(false) -> Some(Vec::new())
			}
		case AllowedArgsList:
			args = make([]ScopeAllowedArg, 0, len(entry.Args.List))
			for _, a := range entry.Args.List {
				if a.IsFixed {
					args = append(args, ScopeAllowedArg{IsFixed: true, Fixed: a.Fixed})
				} else {
					pat := a.Validator
					if !a.Raw {
						pat = "^" + pat + "$"
					}
					re, err := regexp.Compile(pat)
					if err != nil {
						return ScopeAllowedCommand{}, fmt.Errorf("invalid regex %s: %w", pat, err)
					}
					args = append(args, ScopeAllowedArg{IsFixed: false, Validator: re})
				}
			}
		}
		command := entry.Command
		if app != nil {
			cfg := app.Config()
			name := ""
			if cfg.ProductName != nil {
				name = *cfg.ProductName
			}
			if parsed, err := path.NewPathResolver(cfg.Identifier, name).Parse(entry.Command); err == nil {
				command = parsed
			}
		}
		_ = scope.Scope{}
		return ScopeAllowedCommand{
			Name:    entry.Name,
			Command: command,
			Args:    args,
			Sidecar: entry.Sidecar,
		}, nil
	}
}

// OpenScope mirrors scope::OpenScope.
type OpenScope struct {
	OpenRegex *regexp.Regexp
}

// Open mirrors OpenScope::open.
func (s *OpenScope) Open(target string, with *Program) error {
	if s.OpenRegex != nil {
		if !s.OpenRegex.MatchString(target) {
			return &Error{Msg: fmt.Sprintf(
				"Scoped command argument at position 0 was found, but failed regex validation %s",
				s.OpenRegex.String(),
			)}
		}
	} else {
		slog.Warn("open() command called but the plugin configuration denies calls from JavaScript; set `tauri.conf.json > plugins > shell > open` to true or a validation regex string")
		return &Error{Msg: "Scoped command argument at position 0 was found, but failed regex validation tauri^"}
	}
	prog := ""
	if with != nil {
		prog = with.name()
	}
	return openDetached(target, prog)
}

// ShellScope mirrors scope::ShellScope.
type ShellScope struct {
	Scopes []ScopeAllowedCommand
}

// PrepareSidecar mirrors ShellScope::prepare_sidecar.
func (s ShellScope) PrepareSidecar(commandName, commandScript string, args ExecuteArgs) (*Command, error) {
	return s.prepare(commandName, args, &commandScript)
}

// Prepare mirrors ShellScope::prepare.
func (s ShellScope) Prepare(commandName string, args ExecuteArgs) (*Command, error) {
	return s.prepare(commandName, args, nil)
}

func (s ShellScope) prepare(commandName string, args ExecuteArgs, sidecar *string) (*Command, error) {
	var cmd *ScopeAllowedCommand
	for i := range s.Scopes {
		if s.Scopes[i].Name == commandName {
			cmd = &s.Scopes[i]
			break
		}
	}
	if cmd == nil {
		return nil, &Error{Msg: fmt.Sprintf("Scoped command %s not found", commandName)}
	}
	if cmd.Sidecar != (sidecar != nil) {
		return nil, &Error{Msg: "The scoped command was called with the improper sidecar flag set"}
	}

	var outArgs []string
	switch {
	case cmd.Args == nil && args.Kind == ArgsNone:
		outArgs = []string{}
	case cmd.Args == nil && args.Kind == ArgsList:
		outArgs = args.List
	case cmd.Args == nil && args.Kind == ArgsSingle:
		outArgs = []string{args.Single}
	case cmd.Args != nil && args.Kind == ArgsList:
		outArgs = make([]string, len(cmd.Args))
		for i, allowed := range cmd.Args {
			if allowed.IsFixed {
				outArgs[i] = allowed.Fixed
				continue
			}
			if i >= len(args.List) {
				return nil, &Error{Msg: fmt.Sprintf(
					"Scoped command argument at position %d must match regex validation %s but it was not found",
					i, allowed.Validator.String(),
				)}
			}
			val := args.List[i]
			if !allowed.Validator.MatchString(val) {
				return nil, &Error{Msg: fmt.Sprintf(
					"Scoped command argument at position %d was found, but failed regex validation %s",
					i, allowed.Validator.String(),
				)}
			}
			outArgs[i] = val
		}
	case cmd.Args != nil && args.IsEmpty() && allFixed(cmd.Args):
		outArgs = make([]string, len(cmd.Args))
		for i, allowed := range cmd.Args {
			outArgs[i] = allowed.Fixed
		}
	default:
		return nil, &Error{Msg: fmt.Sprintf("Scoped command %s received arguments in an unexpected format", commandName)}
	}

	var commandS string
	if sidecar != nil {
		commandS = filepath.Base(*sidecar)
	} else {
		commandS = cmd.Command
	}
	var c *Command
	if cmd.Sidecar {
		var err error
		c, err = NewSidecarCommand(commandS)
		if err != nil {
			return nil, &Error{Msg: fmt.Sprintf("The scoped sidecar command was validated, but failed to create the path to the command: %s", err.Error()), Cause: err}
		}
	} else {
		c = NewCommand(commandS)
	}
	return c.Args(outArgs...), nil
}

func allFixed(args []ScopeAllowedArg) bool {
	for _, a := range args {
		if !a.IsFixed {
			return false
		}
	}
	return true
}
