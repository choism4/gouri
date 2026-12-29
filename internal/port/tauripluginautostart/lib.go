//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-autostart 2.7.0, src/lib.rs.

// Package tauripluginautostart translates tauri-plugin-autostart 2.7.0.
package tauripluginautostart

import (
	_ "embed"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/executable"
	"github.com/choism4/gouri/internal/port/autolaunch"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
)

//go:embed api-iife.js
var globalAPI string

// Builder is Builder.
type Builder struct {
	Args        []string
	AppName     string // the name in the configuration if it is empty
	AppleScript bool   // MacosLauncher::AppleScript instead of LaunchAgent
}

// The 2.7 plugin permits both auto-launch 0.6.0 and 0.6.1. Only
// 0.6.1 escapes arguments written to the desktop entry.
func launchVersion(plugin, crate string) autolaunch.Version {
	v, err := semver.ParseVersion(plugin)
	if err == nil && v.Major == 2 && v.Minor < 7 {
		if v.Minor < 6 {
			return autolaunch.V05
		}
		return autolaunch.V05IgnoreMissing
	}
	if crate == "0.6.0" {
		return autolaunch.V060
	}
	return autolaunch.V061
}

func (b Builder) Build() *tauri.Plugin {
	var a *autolaunch.AutoLaunch
	return &tauri.Plugin{
		Name:      "autostart",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			name := b.AppName
			if name == "" {
				name = app.PackageInfo().Name
			}
			exe, err := executable.Path()
			if err != nil {
				return rustio.Error(err)
			}
			path, err := appPath(runtime.GOOS, exe, app.Env().AppImage, b.AppleScript)
			if err != nil {
				return err
			}
			a = &autolaunch.AutoLaunch{
				Name: name, Path: path, Args: b.Args, AppleScript: b.AppleScript, Home: app.Path().HomeDir,
				Version: launchVersion(app.PluginVersion("autostart"), app.PluginDependencyVersion("autostart", "auto-launch")),
			}
			tauri.Manage(app, a)
			return nil
		},
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"enable":     func(*plugincommand.Call) (any, error) { return nil, a.Enable() },
			"disable":    func(*plugincommand.Call) (any, error) { return nil, a.Disable() },
			"is_enabled": func(*plugincommand.Call) (any, error) { return a.IsEnabled() },
		}),
	}
}

// appPath is the program that starts at login.
func appPath(goos, exe, appImage string, appleScript bool) (string, error) {
	switch {
	case goos == "linux" && appImage != "":
		return appImage, nil
	case goos == "darwin":
		exe, err := filepath.EvalSymlinks(exe)
		if err != nil {
			return "", rustio.Error(err)
		}
		// The login items would show the file in the bundle as a Unix program.
		if parts := strings.Split(exe, ".app/"); appleScript && len(parts) == 2 {
			return parts[0] + ".app", nil
		}
		return exe, nil
	}
	return exe, nil
}
