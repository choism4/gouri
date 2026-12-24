// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/config.rs.

package tauripluginshell

import (
	"encoding/json"
	"fmt"
)

// Config mirrors config::Config.
type Config struct {
	Open ShellAllowlistOpen `json:"open"`
}

// ShellAllowlistKind discriminates ShellAllowlistOpen variants.
type ShellAllowlistKind uint8

const (
	OpenUnset ShellAllowlistKind = iota
	OpenFlag
	OpenValidate
)

// ShellAllowlistOpen mirrors config::ShellAllowlistOpen.
type ShellAllowlistOpen struct {
	Kind     ShellAllowlistKind
	Flag     bool
	Validate string
}

// UnmarshalJSON parses ShellAllowlistOpen as untagged bool | string | absent/null.
func (o *ShellAllowlistOpen) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*o = ShellAllowlistOpen{Kind: OpenUnset}
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*o = ShellAllowlistOpen{Kind: OpenFlag, Flag: b}
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*o = ShellAllowlistOpen{Kind: OpenValidate, Validate: s}
		return nil
	}
	return fmt.Errorf("invalid shell open config: %s", string(data))
}
