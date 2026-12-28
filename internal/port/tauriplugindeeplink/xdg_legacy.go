//go:build (darwin && !ios) || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriplugindeeplink

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/ini"
	"github.com/choism4/gouri/internal/port/rustio"
)

// The original plugin used rust-ini's default options through 2.6.1.
// In particular a quoted path can lose its quotes when the file is read.
func loadLegacyDesktop(path string) (*ini.Ini, error) {
	text, err := readText(path)
	if err != nil {
		return nil, err
	}
	return ini.ParseDefault(strings.TrimPrefix(text, "\uFEFF"))
}

func (x xdg) updateEntry(section *ini.Section, mime, command string) bool {
	if !x.before(6, 2) {
		change := addListEntry(section, mimeType, mime)
		if old, _ := section.Get("Exec"); old != command {
			section.Insert("Exec", command)
			change = true
		}
		return change
	}
	old, _ := section.Get(mimeType)
	add := x.before(4, 1) || !slices.Contains(strings.Split(old, ";"), mime)
	if add {
		old = mime + ";" + old
	}
	section.Insert(mimeType, old)
	if x.before(4, 4) {
		return add
	}
	// 2.4.4 started refreshing the executable even for an existing
	// scheme. Both keys move to the end when either value changes.
	previous, _ := section.Get("Exec")
	section.Insert("Exec", command)
	return add || previous != command
}

// Earlier versions compare a single exact default and write the INI
// file back, even when no entry matched.
func (x xdg) unregisterLegacy(apps, name, mime string) error {
	settings, err := loadLegacyDesktop(apps)
	switch {
	case err == nil:
		if section := settings.Section("Default Applications"); section != nil {
			if value, _ := section.Get(mime); value == name {
				section.Remove(mime)
			}
		}
		if err := write(apps, settings.Escaped()); err != nil {
			return err
		}
	case x.before(5, 0) || !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if x.before(5, 0) {
		return nil
	}

	// From 2.5 the plugin also removes the declaration used as the
	// desktop database's fallback when no default application is set.
	data, err := x.dataDir()
	if err != nil {
		return err
	}
	folder := filepath.Join(data, "applications")
	file := filepath.Join(folder, name)
	desktop, err := loadLegacyDesktop(file)
	if err != nil {
		return nil
	}
	if section := desktop.Section(entryGroup); section != nil {
		old, _ := section.Get(mimeType)
		rest := slices.DeleteFunc(strings.Split(old, ";"), func(s string) bool { return s == "" || s == mime })
		if len(rest) == 0 {
			section.Remove(mimeType)
		} else {
			section.Insert(mimeType, strings.Join(rest, ";"))
		}
	}
	if err := write(file, desktop.Escaped()); err != nil {
		return err
	}
	// Refreshing the optional cache was best effort for unregister.
	_ = x.legacyCommand("update-desktop-database", folder)
	return nil
}

func (x xdg) startError(program string, err error) error {
	err = rustio.Error(err)
	if x.version.Major == 2 && x.version.Minor == 4 && x.version.Patch == 2 {
		return fmt.Errorf("Failed to run OS command `%s`: %w", program, err) //nolint:staticcheck // upstream message
	}
	return err
}

// Command::status()? only propagated errors starting or waiting for
// the program. Exit codes became part of the result in 2.6.2.
func (x xdg) legacyCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		return x.startError(name, err)
	}
	return nil
}
