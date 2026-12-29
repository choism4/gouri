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
	"io"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/reqwest"
	"github.com/choism4/gouri/internal/port/semver"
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
	Gzip, Deflate                               bool
	Brotli, Zstd                                func(io.Reader) (io.ReadCloser, error)
}

// The version of the original plugin determines the request argument, the
// response transport, and the User-Agent observed by a server.
type bodyProtocol int

const (
	pullChunks          bodyProtocol = iota // 2.5.5 and later
	wholeBody                               // through 2.3
	channelDuringSend                       // 2.4.0
	channelWithEmptyEnd                     // 2.4.1
	channelWithEndFlag                      // 2.4.2 through 2.5.4
)

type httpAPI struct {
	userAgent                                                            string
	body                                                                 bodyProtocol
	jsonConfig, originalHeaders, utf8Headers, opaqueOrigin, beforeDanger bool
	reuseRID                                                             bool
}

func apiForVersion(version string) httpAPI {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return httpAPI{}
	}
	api := httpAPI{
		userAgent:       "tauri-plugin-http/" + v.String(),
		jsonConfig:      v.Minor < 9,
		originalHeaders: v.Minor == 0 && v.Patch < 2,
		utf8Headers:     v.Minor < 8 || v.Minor == 8 && v.Patch < 3,
		opaqueOrigin:    v.Minor < 5 || v.Minor == 5 && v.Patch < 6,
		beforeDanger:    v.Minor < 3,
		reuseRID:        v.Minor >= 10,
	}
	switch {
	case v.Minor < 4:
		api.body = wholeBody
	case v.Minor == 4 && v.Patch == 0:
		api.body = channelDuringSend
	case v.Minor == 4 && v.Patch == 1:
		api.body = channelWithEmptyEnd
	case v.Minor == 4 || v.Minor == 5 && v.Patch < 5:
		api.body = channelWithEndFlag
	}
	return api
}

type plugin struct {
	textHeaders    http.TextHeaderParser
	api            httpAPI
	legacyDecoders bool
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
	commands := p.commands()
	var jar *cookieJar
	return &tauri.Plugin{
		Name:      "http",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(commands, "fetch_cancel"),
		Initialize: func(app *tauri.AppHandle, data json.RawMessage) (err error) {
			p.api = apiForVersion(app.PluginVersion("http"))
			p.textHeaders = http.TextHeadersForVersion(app.PluginDependencyVersion("http", "http"))
			v, e := semver.ParseVersion(app.PluginDependencyVersion("http", "reqwest"))
			p.legacyDecoders = e == nil && v.Major == 0 && v.Minor == 12 && v.Patch < 25
			if p.api.body == channelDuringSend {
				delete(commands, "fetch_read_body")
			}
			if p.api.body != pullChunks {
				delete(commands, "fetch_cancel_body")
			}
			p.dev = app.IsDev()
			if p.scopeRedirects, err = readConfig(data); err != nil || p.NoCookies {
				return err
			}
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
