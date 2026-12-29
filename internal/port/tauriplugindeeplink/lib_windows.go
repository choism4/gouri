// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-deep-link 2.6.3, src/lib.rs, for Windows.

package tauriplugindeeplink

import (
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauriutils"
	registry "github.com/choism4/gouri/internal/port/windowsregistry"
)

func currentExe() (string, error) {
	exe, err := tauriutils.CurrentExe()
	return rustpath.Windows.Simplified(exe), rustio.Error(err)
}

func openCommand(exe string) string { return `"` + exe + `" "%1"` }

// Register is register: the application opens URLs of the scheme, for this person.
func (d *DeepLink) Register(scheme string) error {
	exe, err := currentExe()
	if err != nil {
		return err
	}
	base := `Software\Classes\` + scheme
	for _, key := range []struct {
		path   string
		values [][2]string
	}{
		{base, [][2]string{{"", "URL:" + d.app.Config().Identifier + " protocol"}, {"URL Protocol", ""}}},
		{base + `\DefaultIcon`, [][2]string{{"", exe + ",0"}}},
		{base + `\shell\open\command`, [][2]string{{"", openCommand(exe)}}},
	} {
		if err := write(key.path, key.values); err != nil {
			return err
		}
	}
	return nil
}

func write(path string, values [][2]string) error {
	key, err := registry.CurrentUser.Create(path)
	if err != nil {
		return err
	}
	defer key.Close()
	for _, v := range values {
		if err := key.SetString(v[0], v[1]); err != nil {
			return err
		}
	}
	return nil
}

// Unregister is unregister.
func (d *DeepLink) Unregister(scheme string) error {
	path := `Software\Classes\` + scheme
	if d.before(2, 1) {
		return registry.CurrentUser.RemoveTree(path)
	}
	for _, root := range []registry.Key{registry.LocalMachine, registry.CurrentUser} {
		key, err := root.Open(path, registry.Read)
		if err != nil {
			continue
		}
		err = root.RemoveTree(path)
		key.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// IsRegistered is is_registered.
func (d *DeepLink) IsRegistered(scheme string) (bool, error) {
	root, path := registry.ClassesRoot, scheme+`\shell\open\command`
	if d.before(2, 1) {
		root, path = registry.CurrentUser, `Software\Classes\`+path
	}
	key, err := root.Open(path, registry.Read)
	if err != nil && d.before(2, 1) {
		return false, err
	}
	if err != nil {
		return false, nil //nolint:nilerr // as upstream
	}
	defer key.Close()
	registered, err := key.String("")
	if err != nil {
		return false, err
	}
	exe, err := currentExe()
	return err == nil && registered == openCommand(exe), err
}
