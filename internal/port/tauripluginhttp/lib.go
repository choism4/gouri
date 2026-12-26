// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-http 2.9.0, src/lib.rs, src/config.rs and src/error.rs.

// Package tauripluginhttp translates tauri-plugin-http 2.9.0. Its requests are those of reqwest 0.12.
package tauripluginhttp

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/reqwest"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

// Features are those of the crate that an application can choose.
type Features struct {
	DangerousSettings, UnsafeHeaders, NoCookies bool
}

type plugin struct {
	Features
	scopeRedirects bool
	dev            bool
	cookies        reqwest.CookieStore // nil with NoCookies
	scopeOf        func(*plugincommand.Call) (scope, error)
}

var (
	errRequestCanceled   = errors.New("Request canceled") //nolint:staticcheck // the text of Tauri
	errDataURL           = errors.New("failed to process data url")
	errDataURLDecode     = errors.New("failed to decode data url into bytes")
	errDangerousSettings = errors.New("dangerous settings used but are not enabled")
)

// readConfig is Option<Config>.
func readConfig(data json.RawMessage) (scopeRedirects bool, err error) {
	if len(data) == 0 || string(data) == "null" {
		return false, nil
	}
	v, err := serdejson.Parse(data)
	if err != nil {
		return false, err
	}
	object, ok := v.(*serdejson.Object)
	if !ok {
		return false, ipc.InvalidType(v, "struct Config")
	}
	for _, p := range object.Pairs {
		if p.Key != "scopeRedirects" { // a typo must not silently disable the scope check
			return false, fmt.Errorf("unknown field `%s`, expected `scopeRedirects`", p.Key)
		}
		if err := ipc.DecodeValue(p.Val, &scopeRedirects); err != nil {
			return false, err
		}
	}
	return scopeRedirects, nil
}

// Init is init.
func Init(features Features) *tauri.Plugin {
	p := &plugin{Features: features, scopeOf: scopeOf}
	var jar *cookieJar
	return &tauri.Plugin{
		Name:      "http",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(p.commands(), "fetch_cancel"),
		Initialize: func(app *tauri.AppHandle, data json.RawMessage) (err error) {
			if p.scopeRedirects, err = readConfig(data); err != nil || p.NoCookies {
				return err
			}
			p.dev = app.IsDev()
			folder, err := app.Path().AppCacheDir()
			if err != nil {
				return err
			}
			if jar, err = openCookieJar(folder); err == nil {
				p.cookies = jar
			}
			return err
		},
		OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
			if _, ok := e.Runtime.(rt.RunEventExit); ok && jar != nil {
				jar.save()
			}
		},
	}
}
