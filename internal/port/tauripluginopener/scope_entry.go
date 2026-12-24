// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/scope_entry.rs.

package tauripluginopener

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// ApplicationKind discriminates Application variants.
type ApplicationKind uint8

const (
	AppDefault ApplicationKind = iota
	AppEnable
	AppProgram
)

// Application mirrors scope_entry::Application.
type Application struct {
	Kind    ApplicationKind
	Enable  bool
	Program string
}

func (a *Application) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*a = Application{Kind: AppDefault}
		return nil
	}
	var b bool
	if err := json.Unmarshal(trimmed, &b); err == nil {
		*a = Application{Kind: AppEnable, Enable: b}
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*a = Application{Kind: AppProgram, Program: s}
		return nil
	}
	return fmt.Errorf("invalid opener application: %s", string(trimmed))
}

func (a Application) matches(with *string) bool {
	switch a.Kind {
	case AppDefault:
		return with == nil
	case AppEnable:
		return a.Enable
	case AppProgram:
		return with != nil && *with == a.Program
	default:
		return false
	}
}
