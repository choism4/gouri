// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/open.rs.

package tauripluginshell

import (
	"os/exec"
	"runtime"
	"strings"
)

// Program mirrors open::Program.
type Program string

const (
	ProgramOpen      Program = "open"
	ProgramStart     Program = "start"
	ProgramXdgOpen   Program = "xdg-open"
	ProgramGio       Program = "gio"
	ProgramGnomeOpen Program = "gnome-open"
	ProgramKdeOpen   Program = "kde-open"
	ProgramWslView   Program = "wslview"
	ProgramFirefox   Program = "firefox"
	ProgramChrome    Program = "chrome"
	ProgramChromium  Program = "chromium"
	ProgramSafari    Program = "safari"
)

// ParseProgram mirrors Program::from_str.
func ParseProgram(s string) (Program, error) {
	switch strings.ToLower(s) {
	case "open":
		return ProgramOpen, nil
	case "start":
		return ProgramStart, nil
	case "xdg-open":
		return ProgramXdgOpen, nil
	case "gio":
		return ProgramGio, nil
	case "gnome-open":
		return ProgramGnomeOpen, nil
	case "kde-open":
		return ProgramKdeOpen, nil
	case "wslview":
		return ProgramWslView, nil
	case "firefox":
		return ProgramFirefox, nil
	case "chrome", "google chrome":
		return ProgramChrome, nil
	case "chromium":
		return ProgramChromium, nil
	case "safari":
		return ProgramSafari, nil
	default:
		return "", errUnknownProgramName(s)
	}
}

func (p Program) name() string {
	switch p {
	case ProgramOpen:
		return "open"
	case ProgramStart:
		return "start"
	case ProgramXdgOpen:
		return "xdg-open"
	case ProgramGio:
		return "gio"
	case ProgramGnomeOpen:
		return "gnome-open"
	case ProgramKdeOpen:
		return "kde-open"
	case ProgramWslView:
		return "wslview"
	case ProgramFirefox:
		if runtime.GOOS == "darwin" {
			return "Firefox"
		}
		return "firefox"
	case ProgramChrome:
		if runtime.GOOS == "macos" || runtime.GOOS == "darwin" {
			return "Google Chrome"
		}
		return "google-chrome"
	case ProgramChromium:
		if runtime.GOOS == "darwin" {
			return "Chromium"
		}
		return "chromium"
	case ProgramSafari:
		if runtime.GOOS == "darwin" {
			return "Safari"
		}
		return "safari"
	default:
		return string(p)
	}
}

// openDetached mirrors open::that_detached / open::with_detached without shell interpolation.
func openDetached(path string, program string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if program != "" {
			cmd = exec.Command("/usr/bin/open", "-a", program, "--", path)
		} else {
			cmd = exec.Command("/usr/bin/open", "--", path)
		}
	case "windows":
		if program != "" {
			cmd = exec.Command("cmd", "/c", "start", "", program, path)
		} else {
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
		}
	default:
		if program != "" {
			cmd = exec.Command(program, path)
		} else {
			cmd = exec.Command("xdg-open", path)
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Open mirrors open::open.
func Open(scope *OpenScope, path string, with *Program) error {
	if scope != nil {
		return scope.Open(path, with)
	}
	prog := ""
	if with != nil {
		prog = with.name()
	}
	return openDetached(path, prog)
}
