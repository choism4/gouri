//go:build (darwin && !ios) || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-deep-link 2.6.3, src/lib.rs, for Linux.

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
	"unicode"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/ini"
	"github.com/choism4/gouri/internal/port/rustio"
)

// xdg is what the functions for Linux need of the application. The tests also run them on macOS.
type xdg struct {
	linkAPI
	exe, appImage      string
	productName        *string
	dataDir, configDir func() (string, error)
}

const (
	entryGroup = "Desktop Entry"
	mimeType   = "MimeType"
	handler    = "x-scheme-handler/"
)

func lossy(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

func (x xdg) fileName() string { return lossy(filepath.Base(x.exe)) + "-handler.desktop" }

func (x xdg) register(scheme string) error {
	name := x.fileName()
	program := x.appImage
	if program == "" {
		program = x.exe
	}
	command := `"` + lossy(program) + `" %u`
	if x.before(4, 7) {
		command = lossy(program) + " %u"
	}
	data, err := x.dataDir()
	if err != nil {
		return err
	}
	folder := filepath.Join(data, "applications")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return rustio.Error(err)
	}
	file, mime := filepath.Join(folder, name), handler+scheme

	load := loadDesktop
	if x.before(6, 2) {
		load = loadLegacyDesktop
	}
	if desktop, err := load(file); err == nil {
		if section := desktop.Section(entryGroup); section != nil {
			if x.updateEntry(section, mime, command) {
				text := desktop.String()
				if x.before(6, 2) {
					text = desktop.Escaped()
				}
				if err := write(file, text); err != nil {
					return err
				}
			}
		}
	} else {
		title := name
		if x.productName != nil {
			title = *x.productName
		}
		text := "[Desktop Entry]\nType=Application\nName=" + title + "\nExec=" + command + "\nTerminal=false\nMimeType=" + mime + "\nNoDisplay=true"
		if !x.before(4, 4) {
			text += "\n"
		}
		if err := write(file, text); err != nil {
			return err
		}
	}
	if x.before(6, 2) {
		if err := x.legacyCommand("update-desktop-database", folder); err != nil {
			return err
		}
		if x.before(4, 1) {
			mime = scheme
		}
		return x.legacyCommand("xdg-mime", "default", name, mime)
	}
	if err := x.updateDatabase(folder); err != nil {
		return err
	}
	return runCommand("xdg-mime", "default", name, mime)
}

func write(file, text string) error { return rustio.Error(os.WriteFile(file, []byte(text), 0o666)) }

func (x xdg) unregister(scheme string) error {
	name, mime := x.fileName(), handler+scheme
	// The defaults go first, so that an error below does not leave them.
	config, err := x.configDir()
	if err != nil {
		return err
	}
	apps := filepath.Join(config, "mimeapps.list")
	if x.before(6, 2) {
		return x.unregisterLegacy(apps, name, mime)
	}
	switch text, err := readText(apps); {
	case err == nil:
		if text, changed := removeMimeappsAssociation(text, mime, name); changed {
			if err := write(apps, text); err != nil {
				return err
			}
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}

	data, err := x.dataDir()
	if err != nil {
		return err
	}
	folder := filepath.Join(data, "applications")
	file, changed := filepath.Join(folder, name), false
	switch desktop, err := loadDesktop(file); {
	case err == nil:
		if section := desktop.Section(entryGroup); section != nil && removeListEntry(section, mimeType, mime) {
			if err := write(file, desktop.String()); err != nil {
				return err
			}
			changed = true
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if !changed {
		cache, err := readText(filepath.Join(folder, "mimeinfo.cache"))
		changed = err == nil && slices.ContainsFunc(strings.Split(cache, "\n"), func(line string) bool {
			key, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
			return ok && key == mime && slices.Contains(strings.Split(value, ";"), name)
		})
	}
	if changed {
		return x.updateDatabase(folder)
	}
	return nil
}

func (x xdg) isRegistered(scheme string) (bool, error) {
	cmd := exec.Command("xdg-mime", "query", "default", handler+scheme)
	out, err := cmd.Output()
	if cmd.ProcessState == nil {
		return false, x.startError("xdg-mime", err)
	}
	if x.before(6, 2) {
		return strings.Contains(lossy(string(out)), x.fileName()), nil
	}
	const actionFailed = 4 // there is no program for the scheme
	if cmd.ProcessState.ExitCode() == actionFailed {
		return false, nil
	}
	if err := checkStatus("xdg-mime", cmd.ProcessState); err != nil {
		return false, err
	}
	first, _, _ := strings.Cut(lossy(string(out)), "\n")
	return strings.TrimSpace(first) == x.fileName(), nil
}

func runCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		return rustio.Error(err)
	}
	return checkStatus(name, cmd.ProcessState)
}

func checkStatus(name string, s *os.ProcessState) error {
	if s.Success() {
		return nil
	}
	return fmt.Errorf("OS command `%s` failed: %s", name, rustio.ExitStatus(s)) //nolint:staticcheck // the text of the plugin
}

func (x xdg) updateDatabase(folder string) error {
	if x.before(6, 3) {
		return runCommand("update-desktop-database", folder)
	}
	return updateDesktopDatabase(folder)
}

// updateDesktopDatabase is no error if the program is missing: what it writes only makes a search faster.
func updateDesktopDatabase(folder string) error {
	err := runCommand("update-desktop-database", folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func readText(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", rustio.Error(err)
	}
	if !utf8.Valid(data) {
		return "", errors.New("stream did not contain valid UTF-8")
	}
	return string(data), nil
}

func loadDesktop(file string) (*ini.Ini, error) {
	text, err := readText(file)
	if err != nil {
		return nil, err
	}
	return ini.Parse(strings.TrimPrefix(text, "\uFEFF"))
}

// addListEntry puts item in front of the list that the key has. It reports whether that has changed anything.
func addListEntry(s *ini.Section, key, item string) bool {
	value, _ := s.Get(key)
	list := strings.Split(value, ";")
	if slices.Contains(list, item) {
		return false
	}
	list = slices.DeleteFunc(list, func(e string) bool { return e == "" })
	s.Insert(key, strings.Join(append([]string{item}, list...), ";")+";")
	return true
}

func removeListEntry(s *ini.Section, key, item string) bool {
	value, _ := s.Get(key)
	rest, ok := removeFromList(value, item)
	switch {
	case !ok:
		return false
	case rest == "":
		s.Remove(key)
	default:
		s.Insert(key, rest)
	}
	return true
}

// removeFromList returns false if the list does not have the item.
func removeFromList(list, item string) (string, bool) {
	items := strings.Split(list, ";")
	if !slices.Contains(items, item) {
		return "", false
	}
	items = slices.DeleteFunc(items, func(e string) bool { return e == "" || e == item })
	if len(items) == 0 {
		return "", true
	}
	return strings.Join(items, ";") + ";", true
}

// removeMimeappsAssociation keeps all other lines of mimeapps.list as they are.
func removeMimeappsAssociation(apps, mime, file string) (string, bool) {
	var out strings.Builder
	group, changed := "", false
	for line := range strings.SplitAfterSeq(apps, "\n") {
		text := strings.TrimSpace(line)
		if inner, ok := strings.CutPrefix(text, "["); ok {
			if inner, ok = strings.CutSuffix(inner, "]"); ok {
				group = inner
				out.WriteString(line)
				continue
			}
		}
		if group == "Default Applications" || group == "Added Associations" {
			key, value, ok := strings.Cut(text, "=")
			if ok && strings.TrimRightFunc(key, unicode.IsSpace) == mime {
				if rest, ok := removeFromList(strings.TrimLeftFunc(value, unicode.IsSpace), file); ok {
					changed = true
					if rest != "" {
						out.WriteString(key + "=" + rest)
						if strings.HasSuffix(line, "\n") {
							out.WriteByte('\n')
						}
					}
					continue
				}
			}
		}
		out.WriteString(line)
	}
	return out.String(), changed
}
