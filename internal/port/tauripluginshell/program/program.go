// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/open.rs.

// Package program has what the public shell plugin needs of open.rs. The rest of the translation brings the whole
// runtime along, which does not build for iOS without cgo.
package program

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
)

// DefaultURL is the regular expression of open_scope. The \w of Rust knows the letters of every script, that of Go
// only ASCII.
var DefaultURL = regexp.MustCompile(strings.ReplaceAll(`^((mailto:\w+)|(tel:\w+)|(https?://\w+)).+`, `\w`, `[\p{L}\p{M}\p{Nd}\p{Nl}\p{Pc}\x{200C}\x{200D}]`))

// Program mirrors open::Program.
type Program string

const (
	Open      Program = "open"
	Start     Program = "start"
	XdgOpen   Program = "xdg-open"
	Gio       Program = "gio"
	GnomeOpen Program = "gnome-open"
	KdeOpen   Program = "kde-open"
	WslView   Program = "wslview"
	Firefox   Program = "firefox"
	Chrome    Program = "chrome"
	Chromium  Program = "chromium"
	Safari    Program = "safari"
)

// Parse mirrors Program::from_str.
func Parse(s string) (Program, error) {
	switch strings.ToLower(s) {
	case "open":
		return Open, nil
	case "start":
		return Start, nil
	case "xdg-open":
		return XdgOpen, nil
	case "gio":
		return Gio, nil
	case "gnome-open":
		return GnomeOpen, nil
	case "kde-open":
		return KdeOpen, nil
	case "wslview":
		return WslView, nil
	case "firefox":
		return Firefox, nil
	case "chrome", "google chrome":
		return Chrome, nil
	case "chromium":
		return Chromium, nil
	case "safari":
		return Safari, nil
	default:
		return "", fmt.Errorf("unknown program %s", s)
	}
}

// Name is what the system calls the program.
func (p Program) Name() string {
	switch p {
	case Open:
		return "open"
	case Start:
		return "start"
	case XdgOpen:
		return "xdg-open"
	case Gio:
		return "gio"
	case GnomeOpen:
		return "gnome-open"
	case KdeOpen:
		return "kde-open"
	case WslView:
		return "wslview"
	case Firefox:
		if runtime.GOOS == "darwin" {
			return "Firefox"
		}
		return "firefox"
	case Chrome:
		if runtime.GOOS == "macos" || runtime.GOOS == "darwin" {
			return "Google Chrome"
		}
		return "google-chrome"
	case Chromium:
		if runtime.GOOS == "darwin" {
			return "Chromium"
		}
		return "chromium"
	case Safari:
		if runtime.GOOS == "darwin" {
			return "Safari"
		}
		return "safari"
	default:
		return string(p)
	}
}
