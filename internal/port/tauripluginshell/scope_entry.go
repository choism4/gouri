// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/scope_entry.rs.

package tauripluginshell

import (
	"encoding/json"
	"fmt"
)

// Entry mirrors scope_entry::Entry.
type Entry struct {
	Name    string
	Command string
	Args    ShellAllowedArgs
	Sidecar bool
}

type entryRaw struct {
	Name    string           `json:"name"`
	Command *string          `json:"cmd"`
	Args    ShellAllowedArgs `json:"args"`
	Sidecar bool             `json:"sidecar"`
}

func (e *Entry) UnmarshalJSON(data []byte) error {
	var raw entryRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if !raw.Sidecar && raw.Command == nil {
		return fmt.Errorf("The shell scope `command` value is required.")
	}
	e.Name = raw.Name
	if raw.Command != nil {
		e.Command = *raw.Command
	}
	e.Args = raw.Args
	e.Sidecar = raw.Sidecar
	return nil
}

// ShellAllowedArgsKind discriminates ShellAllowedArgs variants.
type ShellAllowedArgsKind uint8

const (
	AllowedArgsFlag ShellAllowedArgsKind = iota
	AllowedArgsList
)

// ShellAllowedArgs mirrors scope_entry::ShellAllowedArgs.
type ShellAllowedArgs struct {
	Kind ShellAllowedArgsKind
	Flag bool
	List []ShellAllowedArg
}

func (a *ShellAllowedArgs) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*a = ShellAllowedArgs{Kind: AllowedArgsFlag, Flag: false}
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*a = ShellAllowedArgs{Kind: AllowedArgsFlag, Flag: b}
		return nil
	}
	var list []ShellAllowedArg
	if err := json.Unmarshal(data, &list); err == nil {
		*a = ShellAllowedArgs{Kind: AllowedArgsList, List: list}
		return nil
	}
	return fmt.Errorf("invalid shell allowed args: %s", string(data))
}

// ShellAllowedArg mirrors scope_entry::ShellAllowedArg.
type ShellAllowedArg struct {
	IsFixed   bool
	Fixed     string
	Validator string
	Raw       bool
}

func (a *ShellAllowedArg) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*a = ShellAllowedArg{IsFixed: true, Fixed: s}
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("invalid shell allowed arg: %s", string(data))
	}
	// deny_unknown_fields: only "validator" and "raw" are allowed.
	for k := range obj {
		if k != "validator" && k != "raw" {
			return fmt.Errorf("unknown field `%s`, expected `validator` or `raw`", k)
		}
	}
	vRaw, ok := obj["validator"]
	if !ok {
		return fmt.Errorf("missing field `validator`")
	}
	var validator string
	if err := json.Unmarshal(vRaw, &validator); err != nil {
		return err
	}
	var raw bool
	if rRaw, hasRaw := obj["raw"]; hasRaw {
		if err := json.Unmarshal(rRaw, &raw); err != nil {
			return err
		}
	}
	*a = ShellAllowedArg{IsFixed: false, Validator: validator, Raw: raw}
	return nil
}
