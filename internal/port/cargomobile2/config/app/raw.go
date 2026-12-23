// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/raw.rs.
// Not translated: default_identifier, Defaults, detect, prompt* (interactive
// git/prompt helpers not called by tauri-cli src/mobile/{mod,init}.rs).

package app

// Raw mirrors cargo_mobile2::config::app::Raw.
type Raw struct {
	Name         string  `json:"name"`
	LibName      *string `json:"lib-name"`
	StylizedName *string `json:"stylized-name"`
	Identifier   string  `json:"identifier"`
	AssetDir     *string `json:"asset-dir"`
	TemplatePack *string `json:"template-pack"`
}
