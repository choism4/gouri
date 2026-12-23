// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/lib.rs (DuctExpressionExt).
// Go representation of the duct 1.1.2 src/lib.rs subset used by mobile.
// Other expression combinators and pipes longer than two are omitted.

package util

import (
	"errors"
	"maps"
	"runtime"
	"slices"
	"strings"
)

type Stream uint8

const (
	// Default keeps legacy Command literals working (null input, captured output).
	Default Stream = iota
	Inherit
	Duplicate // explicit parent descriptor, even under detach or pipe
	Capture   // for stdin, supply Input through a pipe
	Discard
	ParentStdout // Tauri adb reverse sends stderr here
)

// Command holds the original argv separately from the argument-only
// before_spawn hooks. Duct displays only the former on checked failure.
type Command struct {
	Program               string
	Args                  []string
	Dir                   string
	Env                   map[string]string
	ReplaceEnv            bool
	Stdin, Stdout, Stderr Stream
	Input                 []byte
	Hooks                 [][]string
	Unchecked             bool
	Detach                bool
	InheritStdio          bool // compatibility with the original Runner
	PipeTo                *Command
}

// Environment forces new callers to choose whether to inherit the parent.
type Environment struct {
	vars    map[string]string
	replace bool
}

func AddEnv(vars map[string]string) Environment  { return Environment{vars, false} }
func FullEnv(vars map[string]string) Environment { return Environment{vars, true} }

// Cmd uses duct's inherited streams. Use this instead of legacy literals.
func Cmd(env Environment, program string, args ...string) Command {
	return Command{Program: program, Args: slices.Clone(args), Env: overlay(nil, env.vars), ReplaceEnv: env.replace, Stdin: Inherit, Stdout: Inherit, Stderr: Inherit}
}

// Pipe connects inherited endpoints. Explicit dup_stdio on either side
// overrides that endpoint, even in the Android stacktrace expression.
func (c Command) Pipe(right Command) Command {
	c.PipeTo = &right
	return c
}

func (c Command) DupStdio() Command {
	c.Stdin, c.Stdout, c.Stderr = Duplicate, Duplicate, Duplicate
	return c
}

func (c Command) BeforeSpawn(args ...string) Command {
	c.Hooks = append([][]string{slices.Clone(args)}, c.Hooks...)
	return c
}

func (c Command) Argv() []string {
	a := append([]string{c.Program}, c.Args...)
	for _, hook := range c.Hooks {
		a = append(a, hook...)
	}
	return a
}

// WithEnv and FullEnv wrap the existing expression. Its inner setters
// run last, including an inner full_env that clears every outer setter.
func (c Command) WithEnv(name, value string) Command {
	return c.Vars(map[string]string{name: value})
}
func (c Command) Vars(vars map[string]string) Command {
	if !c.ReplaceEnv {
		c.Env = overlay(overlay(nil, vars), c.Env)
	}
	return c
}
func (c Command) FullEnv(vars map[string]string) Command {
	c = c.Vars(vars)
	c.ReplaceEnv = true
	return c
}
func overlay(base, updates map[string]string) map[string]string {
	if base == nil && updates == nil {
		return nil
	}
	if base == nil {
		base = make(map[string]string)
	}
	// Maps have no insertion order. Choose the last spelling in byte order
	// for collisions within a map. Like duct, keep the first key spelling.
	for _, k := range slices.Sorted(maps.Keys(updates)) {
		v := updates[k]
		if runtime.GOOS == "windows" {
			for existing := range base {
				if strings.EqualFold(existing, k) {
					k = existing
					break
				}
			}
		}
		base[k] = v
	}
	return base
}

func (c Command) snapshot() Command {
	c.Args = slices.Clone(c.Args)
	c.Env = overlay(nil, c.Env)
	c.Input = slices.Clone(c.Input)
	c.Hooks = slices.Clone(c.Hooks)
	for i, h := range c.Hooks {
		c.Hooks[i] = slices.Clone(h)
	}
	if c.PipeTo != nil {
		stack := c.PipeTo.snapshot()
		c.PipeTo = &stack
	}
	return c
}

func (c Command) streams() (Stream, Stream, Stream) {
	resolve := func(mode, legacy Stream) Stream {
		if c.Detach && (mode == Default || mode == Inherit) {
			return Discard
		}
		if mode != Default {
			return mode
		}
		if c.InheritStdio {
			return Duplicate
		}
		return legacy
	}
	return resolve(c.Stdin, Discard), resolve(c.Stdout, Capture), resolve(c.Stderr, Capture)
}

// Streams reports the stream modes in effect, for runners outside this package.
func (c Command) Streams() (stdin, stdout, stderr Stream) { return c.streams() }

func validate(c Command) error {
	if c.PipeTo != nil && (c.PipeTo.PipeTo != nil || c.Detach || c.PipeTo.Detach) {
		return &StartError{errors.New("unsupported mobile pipeline")}
	}
	if c.Stdin > Discard || c.Stdout > Discard || c.Stderr > ParentStdout {
		return &StartError{errors.New("invalid stream mode")}
	}
	if c.PipeTo != nil {
		return validate(*c.PipeTo)
	}
	return nil
}
