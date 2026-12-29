// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-os 2.4.0, src/lib.rs, src/init.js and src/commands.rs.

// Package tauripluginos translates tauri-plugin-os 2.4.0 for the desktop, with what it uses of os_info 3.15.0, sys-locale
// 0.3.2 and gethostname 1.1.0.
package tauripluginos

import (
	_ "embed"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

const initJS = `Object.defineProperty(window, '__TAURI_OS_PLUGIN_INTERNALS__', {
  value: {
    eol: __TEMPLATE_eol__,
    os_type: __TEMPLATE_os_type__,
    platform: __TEMPLATE_platform__,
    family: __TEMPLATE_family__,
    version: __TEMPLATE_version__,
    arch: __TEMPLATE_arch__,
    exe_extension: __TEMPLATE_exe_extension__
  }
})
`

// Platform is std::env::consts::OS.
func Platform() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// Arch is std::env::consts::ARCH.
func Arch() string {
	if name, ok := map[string]string{"amd64": "x86_64", "arm64": "aarch64", "386": "x86", "ppc64le": "powerpc64", "loong64": "loongarch64"}[runtime.GOARCH]; ok {
		return name
	}
	return runtime.GOARCH
}

// Type is the displayed OsType for a supported desktop system.
func Type() string { return Platform() }

// Family is std::env::consts::FAMILY.
func Family() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	return "unix"
}

// ExeExtension is std::env::consts::EXE_EXTENSION without a leading dot.
func ExeExtension() string {
	if runtime.GOOS == "windows" {
		return "exe"
	}
	return ""
}

// Version returns the display form of os_info::Version.
func Version() string { return version() }

// Locale returns the first preferred language, when known.
func Locale() *string { return locale() }

// Hostname returns the name of the current computer.
func Hostname() string { return hostname() }

func initScript() string {
	eol := "\n"
	if runtime.GOOS == "windows" {
		eol = "\r\n"
	}
	var values []string
	for _, v := range [][2]string{{"eol", eol}, {"os_type", Type()}, {"platform", Platform()}, {"family", Family()},
		{"version", Version()}, {"arch", Arch()}, {"exe_extension", ExeExtension()}} {
		text, _ := serdejson.Marshal(v[1])
		values = append(values, "__TEMPLATE_"+v[0]+"__", text)
	}
	return strings.NewReplacer(values...).Replace(initJS)
}

// Init makes the plugin.
func Init() *tauri.Plugin {
	return &tauri.Plugin{
		Name:                 "os",
		GlobalAPI:            globalAPI,
		InitializationScript: &rt.InitializationScript{Script: initScript(), ForMainFrameOnly: true},
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"locale":   func(*plugincommand.Call) (any, error) { return Locale(), nil },
			"hostname": func(*plugincommand.Call) (any, error) { return Hostname(), nil },
		}),
	}
}
