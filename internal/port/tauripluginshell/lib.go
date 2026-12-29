// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/lib.rs.

// Package tauripluginshell translates tauri-plugin-shell 2.6.0.
package tauripluginshell

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sync"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauripluginshell/program"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

const initIIFE = `!function(){"use strict";async function e(e,t={},n){return window.__TAURI_INTERNALS__.invoke(e,t,n)}function t(){document.querySelector("body")?.addEventListener("click",function(t){let n=t.target;for(;n;){if(n.matches("a")){const r=n;""!==r.href&&["http://","https://","mailto:","tel:"].some(e=>r.href.startsWith(e))&&"_blank"===r.target&&(e("plugin:shell|open",{path:r.href}),t.preventDefault());break}n=n.parentElement}})}"function"==typeof SuppressedError&&SuppressedError,"complete"===document.readyState||"interactive"===document.readyState?t():window.addEventListener("DOMContentLoaded",t,!0)}();`

// From tauri-plugin-shell through 2.3.5, src/init-iife.js.
//
//go:embed init-before-2.3.6.js
var earlyInitIIFE string

func clickScript(version string) string {
	v, err := semver.ParseVersion(version)
	if err == nil && v.Major == 2 && (v.Minor < 3 || v.Minor == 3 && v.Patch < 6) {
		return earlyInitIIFE
	}
	return initIIFE
}

// Shell mirrors crate::Shell.
type Shell struct {
	lookup    EncodingLookup
	before25  bool // no processGroup option and kill is synchronous
	syncOpen  bool // before 2.0.2
	mu        sync.Mutex
	openScope *OpenScope
	children  map[uint32]*CommandChild
}

func openScopeFromConfig(openCfg ShellAllowlistOpen) *OpenScope {
	switch openCfg.Kind {
	case OpenFlag:
		if !openCfg.Flag {
			return &OpenScope{}
		}
		return &OpenScope{OpenRegex: program.DefaultURL}
	case OpenValidate:
		pat := "^" + openCfg.Validate + "$"
		re, err := regexp.Compile(pat)
		if err != nil {
			panic(fmt.Sprintf("invalid regex %s: %v", pat, err))
		}
		return &OpenScope{OpenRegex: re}
	default:
		return &OpenScope{OpenRegex: program.DefaultURL}
	}
}

func (s *Shell) setVersion(version string) {
	v, err := semver.ParseVersion(version)
	known := err == nil && v.Major == 2
	s.before25 = known && v.Minor < 5
	s.syncOpen = known && v.Minor == 0 && v.Patch < 2
}

// Init mirrors tauri_plugin_shell::init.
func Init() *tauri.Plugin { return InitWithDecoder(nil) }

// EncodingLookup looks up a requested text encoding. Nil means unknown.
type EncodingLookup func(string) func([]byte) (string, error)

// InitWithDecoder adds the optional character sets to the shell plugin.
func InitWithDecoder(lookup EncodingLookup) *tauri.Plugin {
	return (&Shell{
		lookup:    lookup,
		openScope: openScopeFromConfig(ShellAllowlistOpen{Kind: OpenUnset}),
		children:  map[uint32]*CommandChild{},
	}).plugin()
}

func (s *Shell) plugin() *tauri.Plugin {
	return &tauri.Plugin{
		Name:                           "shell",
		GlobalAPI:                      globalAPI,
		InitializationScript:           &rt.InitializationScript{Script: initIIFE, ForMainFrameOnly: true},
		InitializationScriptForVersion: clickScript,
		Initialize: func(app *tauri.AppHandle, raw json.RawMessage) error {
			var cfg Config
			if len(raw) > 0 && string(raw) != "null" {
				if err := json.Unmarshal(raw, &cfg); err != nil {
					return err
				}
			}
			if app != nil {
				s.setVersion(app.PluginVersion("shell"))
				tauri.Manage(app, s)
			}
			s.openScope = openScopeFromConfig(cfg.Open)
			return nil
		},
		ExtendAPI: s.extendAPI(),
		OnEvent: func(_ *tauri.AppHandle, event tauri.RunEvent) {
			if _, ok := event.Runtime.(rt.RunEventExit); ok {
				s.mu.Lock()
				children := s.children
				s.children = map[uint32]*CommandChild{}
				s.mu.Unlock()
				for _, child := range children {
					_ = child.Kill()
				}
			}
		},
	}
}

// Command describes a new process. Each argument is passed separately.
// For Spawn, drain the events channel and call Drop or Kill on the child.
// Status and Output wait for termination. Use them from a worker.
func (s *Shell) Command(program string) *Command { return NewCommand(program) }

// Sidecar resolves a bundled helper beside the application executable.
func (s *Shell) Sidecar(program string) (*Command, error) {
	c, err := NewSidecarCommand(program)
	return c, rustio.Error(err)
}

// Open opens a path or URL with the default or selected program.
//
// Deprecated: use OpenerFor in new code.
func (s *Shell) Open(path string, with *Program) error {
	if with != nil {
		prog, err := ParseProgram(string(*with))
		if err != nil {
			return err
		}
		with = &prog
	}
	return rustio.Error(Open(nil, path, with))
}
