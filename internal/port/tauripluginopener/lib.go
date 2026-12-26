// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/lib.rs.

// Package tauripluginopener translates tauri-plugin-opener 2.7.3.
package tauripluginopener

import (
	_ "embed"
	"encoding/json"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

const initIIFE = `!function(){"use strict";"function"==typeof SuppressedError&&SuppressedError,window.addEventListener("click",function(e){if(e.defaultPrevented||0!==e.button||e.metaKey||e.altKey)return;const t=e.composedPath().find(e=>e instanceof Node&&"A"===e.nodeName.toUpperCase()),r=t?.getAttribute("target")??t?.ownerDocument.querySelector("base[target]")?.getAttribute("target");if(!t||!t.href||"_blank"!==r&&!e.ctrlKey&&!e.shiftKey)return;const n=new URL(t.href);["http:","https:","mailto:","tel:"].every(e=>n.protocol!==e)||(e.preventDefault(),async function(e,t={},r){window.__TAURI_INTERNALS__.invoke(e,t,r)}("plugin:opener|open_url",{url:n}))})}();`

// Opener mirrors crate::Opener.
type Opener struct {
	requireLiteralLeadingDot *bool
}

func (o *Opener) OpenURL(url string, with *string) error {
	if with != nil && *with == "inAppBrowser" {
		with = nil
	}
	return OpenURL(url, with)
}

func (o *Opener) OpenPath(p string, with *string) error {
	if with != nil && *with == "inAppBrowser" {
		with = nil
	}
	return OpenPath(p, with)
}

// Builder mirrors crate::Builder.
type Builder struct {
	openJSLinksOnClick bool
}

// NewBuilder mirrors Builder::new.
func NewBuilder() *Builder {
	return &Builder{openJSLinksOnClick: true}
}

func (b *Builder) OpenJSLinksOnClick(open bool) *Builder {
	b.openJSLinksOnClick = open
	return b
}

// Build mirrors Builder::build.
func (b *Builder) Build() *tauri.Plugin {
	o := &Opener{}
	p := &tauri.Plugin{
		Name:      "opener",
		GlobalAPI: globalAPI,
		Initialize: func(_ *tauri.AppHandle, raw json.RawMessage) error {
			if len(raw) > 0 && string(raw) != "null" {
				var cfg Config
				if err := json.Unmarshal(raw, &cfg); err != nil {
					return err
				}
				o.requireLiteralLeadingDot = cfg.RequireLiteralLeadingDot
			}
			return nil
		},
		ExtendAPI: o.extendAPI(),
	}
	if b.openJSLinksOnClick {
		p.InitializationScript = &rt.InitializationScript{Script: initIIFE, ForMainFrameOnly: true}
	}
	return p
}

// Init mirrors tauri_plugin_opener::init.
func Init() *tauri.Plugin {
	return NewBuilder().Build()
}
