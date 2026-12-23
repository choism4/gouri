// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/raw.rs.
// Not translated: default_identifier, Defaults, detect, prompt* (interactive
// git/prompt helpers not called by tauri-cli src/mobile/{mod,init}.rs).

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Raw mirrors cargo_mobile2::config::app::Raw.
type Raw struct {
	Name         string  `json:"name"`
	LibName      *string `json:"lib-name"`
	StylizedName *string `json:"stylized-name"`
	Identifier   string  `json:"identifier"`
	AssetDir     *string `json:"asset-dir"`
	TemplatePack *string `json:"template-pack"`
}

// UnmarshalJSON enforces serde's required non-null kebab-case fields (`name`
// and `identifier`) and exact key casing.
func (r *Raw) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("expected app object, got null")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	nameRaw, ok := fields["name"]
	if !ok {
		return fmt.Errorf("missing field `name`")
	}
	if bytes.Equal(bytes.TrimSpace(nameRaw), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a string for field `name`")
	}
	if err := json.Unmarshal(nameRaw, &r.Name); err != nil {
		return err
	}
	identRaw, ok := fields["identifier"]
	if !ok {
		return fmt.Errorf("missing field `identifier`")
	}
	if bytes.Equal(bytes.TrimSpace(identRaw), []byte("null")) {
		return fmt.Errorf("invalid type: null, expected a string for field `identifier`")
	}
	if err := json.Unmarshal(identRaw, &r.Identifier); err != nil {
		return err
	}
	if v, ok := fields["lib-name"]; ok {
		if err := json.Unmarshal(v, &r.LibName); err != nil {
			return err
		}
	}
	if v, ok := fields["stylized-name"]; ok {
		if err := json.Unmarshal(v, &r.StylizedName); err != nil {
			return err
		}
	}
	if v, ok := fields["asset-dir"]; ok {
		if err := json.Unmarshal(v, &r.AssetDir); err != nil {
			return err
		}
	}
	if v, ok := fields["template-pack"]; ok {
		if err := json.Unmarshal(v, &r.TemplatePack); err != nil {
			return err
		}
	}
	return nil
}
