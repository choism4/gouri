// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/updater.rs, for Windows.

package tauripluginupdater

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var shellExecuteW = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")

// installInner is install_inner: it starts the installer and ends the program.
func (u *Update) installInner(data []byte) error {
	path, msi, remove, err := u.extract(data)
	if err != nil {
		return ioError(err)
	}
	if before := u.context.onBeforeExit; before != nil {
		before()
	}
	file, parameters := path, u.context.windowsParameters("")
	if msi {
		file, parameters = "msiexec.exe", u.context.windowsParameters(path)
		if root, ok := os.LookupEnv("SYSTEMROOT"); ok {
			file = root + `\System32\msiexec.exe`
		}
	}
	if err := shellExecute(file, parameters); err != nil {
		remove()
		return err
	}
	os.Exit(0)
	return nil
}

func shellExecute(file, parameters string) error {
	var args [3]*uint16
	for i, s := range []string{"open", file, parameters} {
		p, err := syscall.UTF16PtrFromString(s)
		if err != nil {
			return err
		}
		args[i] = p
	}
	const swShow = 5
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	result, _, _ := shellExecuteW.Call(0, uintptr(unsafe.Pointer(args[0])), uintptr(unsafe.Pointer(args[1])), uintptr(unsafe.Pointer(args[2])), 0, swShow)
	if int(result) <= 32 {
		return shellExecuteError(int(result))
	}
	return nil
}

// shellExecuteError is shell_execute_error.
func shellExecuteError(code int) error {
	const (
		seErrFNF             = 2
		seErrPNF             = 3
		seErrAccessDenied    = 5 // also returned when the user declines the UAC prompt
		seErrOOM             = 8
		errorBadFormat       = 11
		seErrShare           = 26
		seErrAssocIncomplete = 27
		seErrDDETimeout      = 28
		seErrDDEFail         = 29
		seErrDDEBusy         = 30
		seErrNoAssoc         = 31
		seErrDLLNotFound     = 32
	)
	switch code {
	case 0:
		return errors.New("the system is out of memory or resources")
	case seErrFNF, seErrPNF, seErrAccessDenied, seErrOOM, errorBadFormat: // the values of the Win32 error codes
		return osError{syscall.Errno(code)}
	case seErrShare:
		return errors.New("a sharing violation occurred")
	case seErrAssocIncomplete, seErrNoAssoc:
		return errors.New("no application is associated with the installer")
	case seErrDDETimeout, seErrDDEFail, seErrDDEBusy:
		return errors.New("the DDE transaction failed")
	case seErrDLLNotFound:
		return errors.New("the specified DLL was not found")
	}
	return fmt.Errorf("ShellExecuteW failed with code %d", code)
}

// extract is Update::extract. msi says that path is for msiexec. remove takes the installer away again if it did
// not start; the files of a .zip stay, as they do upstream.
func (u *Update) extract(data []byte) (path string, msi bool, remove func(), err error) {
	if !u.context.noZip && isZip(data) {
		path, msi, err = u.extractZip(data)
		return path, msi, func() {}, err
	}
	extension := ".exe"
	switch {
	case isExe(data):
	case isMsi(data):
		extension, msi = ".msi", true
	default:
		return "", false, nil, ErrInvalidUpdaterFormat
	}
	dir, err := u.makeTempDir()
	if err != nil {
		return "", false, nil, err
	}
	path = filepath.Join(dir, fmt.Sprintf("%s-%s-installer%s", u.context.appName, u.Version, extension))
	remove = func() { _ = os.Remove(path) }
	if err := writeNew(path, bytes.NewReader(data)); err != nil {
		remove()
		return "", false, nil, err
	}
	return path, msi, remove, nil
}

func (u *Update) makeTempDir() (string, error) {
	return os.MkdirTemp("", fmt.Sprintf("%s-%s-updater-", u.context.appName, u.Version))
}

func writeNew(path string, content io.Reader) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	return errors.Join(err, file.Close())
}

// extractZip is extract_zip, for the bundles of Tauri v1.
func (u *Update) extractZip(data []byte) (path string, msi bool, err error) {
	dir, err := u.makeTempDir()
	if err != nil {
		return "", false, err
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", false, err
	}
	for _, entry := range archive.File {
		name := filepath.FromSlash(entry.Name)
		if !filepath.IsLocal(name) {
			return "", false, errors.New("invalid Zip archive: Invalid file path")
		}
		path := filepath.Join(dir, name)
		if entry.FileInfo().IsDir() {
			err = os.MkdirAll(path, 0o777)
		} else if err = os.MkdirAll(filepath.Dir(path), 0o777); err == nil {
			err = extractZipFile(entry, path)
		}
		if err != nil {
			return "", false, err
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", false, err
	}
	for _, file := range files {
		switch filepath.Ext(file.Name()) {
		case ".exe":
			return filepath.Join(dir, file.Name()), false, nil
		case ".msi":
			return filepath.Join(dir, file.Name()), true, nil
		}
	}
	return "", false, ErrBinaryNotFoundInArchive
}

func extractZipFile(entry *zip.File, path string) error {
	content, err := entry.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	return writeNew(path, content)
}
