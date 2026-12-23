// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/env.rs.

package cargomobile2

import (
	"fmt"
	"os"
	"runtime"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// ExplicitEnv mirrors cargo_mobile2::env::ExplicitEnv.
type ExplicitEnv interface {
	ExplicitEnv() map[string]string
}

// EnvError mirrors cargo_mobile2::env::Error.
type EnvError struct {
	Var string
}

func (e *EnvError) Error() string {
	return fmt.Sprintf("The `%s` environment variable isn't set, which is quite weird", e.Var)
}

func (e *EnvError) Report() util.Report {
	return util.ReportError("Failed to initialize base environment", e)
}

// Env mirrors cargo_mobile2::env::Env.
type Env struct {
	vars map[string]string
}

// NewEnv mirrors Env::new using os.LookupEnv.
func NewEnv() (*Env, error) {
	return NewEnvForOS(os.LookupEnv, runtime.GOOS)
}

// NewEnvForOS mirrors Unix src/env.rs::Env::new and Windows src/os/windows/env.rs::Env::new
// using an injectable envLookup so tests run on any host OS.
func NewEnvForOS(envLookup func(string) (string, bool), goos string) (*Env, error) {
	vars := make(map[string]string)
	if goos == "windows" {
		required := [][2]string{
			{"Path", "PATH"},
			{"PATHEXT", "PATHEXT"},
			{"ProgramData", "ProgramData"},
			{"SystemRoot", "SystemRoot"},
			{"TEMP", "TEMP"},
			{"TMP", "TMP"},
			{"USERPROFILE", "USERPROFILE"},
		}
		for _, pair := range required {
			v, ok := envLookup(pair[0])
			if !ok {
				return nil, &EnvError{Var: pair[1]}
			}
			vars[pair[1]] = v
		}
	} else {
		home, ok := envLookup("HOME")
		if !ok {
			return nil, &EnvError{Var: "HOME"}
		}
		path, ok := envLookup("PATH")
		if !ok {
			return nil, &EnvError{Var: "PATH"}
		}
		vars["HOME"] = home
		vars["PATH"] = path
	}
	if term, ok := envLookup("TERM"); ok {
		vars["TERM"] = term
	}
	if sock, ok := envLookup("SSH_AUTH_SOCK"); ok {
		vars["SSH_AUTH_SOCK"] = sock
	}
	return &Env{vars: vars}, nil
}

// Path mirrors Env::path.
func (e *Env) Path() string {
	return e.vars["PATH"]
}

// PrependToPathForOS mirrors Env::prepend_to_path using ":" on Unix and ";" on Windows.
func (e *Env) PrependToPathForOS(dir, goos string) *Env {
	cp := e.clone()
	sep := ":"
	if goos == "windows" {
		sep = ";"
	}
	cp.vars["PATH"] = dir + sep + cp.vars["PATH"]
	return cp
}

// PrependToPath mirrors Env::prepend_to_path for the current OS.
func (e *Env) PrependToPath(dir string) *Env {
	return e.PrependToPathForOS(dir, runtime.GOOS)
}

// InsertEnvVar mirrors Env::insert_env_var.
func (e *Env) InsertEnvVar(key, value string) {
	e.vars[key] = value
}

// ExplicitEnvVars mirrors Env::explicit_env_vars.
func (e *Env) ExplicitEnvVars(vars map[string]string) *Env {
	cp := e.clone()
	for k, v := range vars {
		cp.vars[k] = v
	}
	return cp
}

// ExplicitEnv implements ExplicitEnv.
func (e *Env) ExplicitEnv() map[string]string {
	out := make(map[string]string, len(e.vars))
	for k, v := range e.vars {
		out[k] = v
	}
	return out
}

func (e *Env) clone() *Env {
	return &Env{vars: e.ExplicitEnv()}
}
