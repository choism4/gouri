// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/lib.rs.

// Package tauripluginshell translates tauri-plugin-shell 2.6.0.
package tauripluginshell

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// DefaultOpenRegex is the one of open_scope. The \w of Rust knows the letters of every script, that of Go only ASCII.
var DefaultOpenRegex = regexp.MustCompile(strings.ReplaceAll(`^((mailto:\w+)|(tel:\w+)|(https?://\w+)).+`, `\w`, `[\p{L}\p{M}\p{Nd}\p{Nl}\p{Pc}\x{200C}\x{200D}]`))

const initIIFE = `!function(){"use strict";async function e(e,t={},n){return window.__TAURI_INTERNALS__.invoke(e,t,n)}function t(){document.querySelector("body")?.addEventListener("click",function(t){let n=t.target;for(;n;){if(n.matches("a")){const r=n;""!==r.href&&["http://","https://","mailto:","tel:"].some(e=>r.href.startsWith(e))&&"_blank"===r.target&&(e("plugin:shell|open",{path:r.href}),t.preventDefault());break}n=n.parentElement}})}"function"==typeof SuppressedError&&SuppressedError,"complete"===document.readyState||"interactive"===document.readyState?t():window.addEventListener("DOMContentLoaded",t,!0)}();`

// Shell mirrors crate::Shell.
type Shell struct {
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
		return &OpenScope{OpenRegex: DefaultOpenRegex}
	case OpenValidate:
		pat := "^" + openCfg.Validate + "$"
		re, err := regexp.Compile(pat)
		if err != nil {
			panic(fmt.Sprintf("invalid regex %s: %v", pat, err))
		}
		return &OpenScope{OpenRegex: re}
	default:
		return &OpenScope{OpenRegex: DefaultOpenRegex}
	}
}

// Init mirrors tauri_plugin_shell::init.
func Init() *tauri.Plugin {
	return (&Shell{
		openScope: openScopeFromConfig(ShellAllowlistOpen{Kind: OpenUnset}),
		children:  map[uint32]*CommandChild{},
	}).plugin()
}

func (s *Shell) plugin() *tauri.Plugin {
	return &tauri.Plugin{
		Name:                 "shell",
		InitializationScript: &rt.InitializationScript{Script: initIIFE, ForMainFrameOnly: true},
		Initialize: func(_ *tauri.AppHandle, raw json.RawMessage) error {
			var cfg Config
			if len(raw) > 0 && string(raw) != "null" {
				if err := json.Unmarshal(raw, &cfg); err != nil {
					return err
				}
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
