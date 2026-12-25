// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/updater.rs, for Linux.

//go:build linux && !android

package tauripluginupdater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// installInner is install_inner. Tauri asks the type of the bundle that the program came in, which gouri does
// not write into it, so the update says what it is.
func (u *Update) installInner(data []byte) error {
	switch {
	case isDeb(data):
		return u.tryTmpLocations(data, "dpkg", "-i", "deb")
	case isRpm(data):
		return u.tryTmpLocations(data, "rpm", "-U", "rpm")
	}
	return ioError(u.installAppimage(data))
}

func device(info os.FileInfo) uint64 { return uint64(info.Sys().(*syscall.Stat_t).Dev) }

// installAppimage is install_appimage.
func (u *Update) installAppimage(data []byte) error {
	current, err := os.Stat(u.extractPath)
	if err != nil {
		return err
	}
	// check the payload before touching the current AppImage, which is an ELF executable
	if !isGz(data) && !isElf(data) {
		return ErrInvalidUpdaterFormat
	}
	for _, location := range u.tmpDirLocations() {
		// a location that cannot be used moves on to the next one
		dir, err := os.MkdirTemp(location, "tauri_current_app")
		if err != nil {
			continue
		}
		done, err := u.replaceAppimage(data, current, dir)
		_ = os.RemoveAll(dir)
		if done {
			return err
		}
	}
	return ErrTempDirNotOnSameMountPoint
}

// replaceAppimage does the update with a backup in dir. It is not done if dir is on another file system.
func (u *Update) replaceAppimage(data []byte, current os.FileInfo, dir string) (done bool, err error) {
	if info, err := os.Stat(dir); err != nil || device(info) != device(current) {
		return false, nil
	}
	// create a backup of our current app image
	backup := filepath.Join(dir, "current_app.AppImage")
	if err := os.Rename(u.extractPath, backup); err != nil {
		return !errors.Is(err, syscall.EXDEV), err
	}
	content, mode := io.Reader(bytes.NewReader(data)), current.Mode()
	if isGz(data) {
		content, mode, err = appimageInArchive(data)
	}
	if err == nil {
		err = writeAppimage(u.extractPath, content, mode)
	}
	if err != nil {
		// if something went wrong during the extraction, we should restore previous app
		if err := os.Rename(backup, u.extractPath); err != nil {
			return true, err
		}
	}
	return true, err
}

func appimageInArchive(data []byte) (io.Reader, os.FileMode, error) {
	decoder, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	archive := tar.NewReader(decoder)
	for {
		header, err := archive.Next()
		if err != nil { // upstream passes over an entry that it cannot read
			return nil, 0, ErrBinaryNotFoundInArchive
		}
		if filepath.Ext(header.Name) == ".AppImage" {
			return archive, os.FileMode(header.Mode), nil
		}
	}
}

func writeAppimage(path string, content io.Reader, mode os.FileMode) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Chmod(path, mode.Perm())
}

// tmpDirLocations is tmp_dir_locations.
func (u *Update) tmpDirLocations() []string {
	locations := []string{os.TempDir()}
	if cache, err := os.UserCacheDir(); err == nil {
		locations = append(locations, cache)
	}
	return append(locations, filepath.Dir(u.extractPath))
}

// tryTmpLocations is try_tmp_locations.
func (u *Update) tryTmpLocations(data []byte, installCmd, installArg, extension string) error {
	for _, location := range u.tmpDirLocations() {
		dir, err := os.MkdirTemp(location, fmt.Sprintf("tauri_%s_update", extension))
		if err != nil {
			continue
		}
		path := filepath.Join(dir, "package."+extension)
		if err = os.WriteFile(path, data, 0o666); err == nil {
			err = tryInstallWithPrivileges(path, installCmd, installArg)
			_ = os.RemoveAll(dir)
			return err
		}
		// If write fails, continue to next temp location
		_ = os.RemoveAll(dir)
	}
	return ErrTempDirNotFound
}

// tryInstallWithPrivileges is try_install_with_privileges.
func tryInstallWithPrivileges(path, installCmd, installArg string) error {
	run := func(name string) error {
		cmd := exec.Command(name, installCmd, installArg, path)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	// 1. First try using pkexec (graphical sudo prompt)
	if run("pkexec") == nil {
		return nil
	}
	// 2. Try zenity or kdialog for a graphical sudo experience
	if password, err := getPasswordGraphically(); err == nil {
		cmd := exec.Command("sudo", "-S", installCmd, installArg, path) // read password from stdin
		cmd.Stdin = strings.NewReader(password + "\n")
		if err := cmd.Run(); err == nil {
			return nil
		} else if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) {
			return ioError(err)
		}
	}
	// 3. Final fallback: terminal sudo
	err := run("sudo")
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return ErrPackageInstallFailed
	}
	return ioError(err)
}

// getPasswordGraphically is get_password_graphically.
func getPasswordGraphically() (string, error) {
	for _, command := range [][]string{
		{"zenity", "--password", "--title=Authentication Required", "--text=Enter your password to install the update:"},
		{"kdialog", "--password", "Enter your password to install the update:"},
	} {
		if out, err := exec.Command(command[0], command[1:]...).Output(); err == nil {
			return strings.TrimSpace(string(out)), nil
		}
	}
	return "", ErrAuthenticationFailed
}
