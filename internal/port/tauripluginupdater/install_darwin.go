// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/updater.rs, for macOS. What it does with an archive is
// Entry::unpack of tar 0.4.47.

//go:build darwin && !ios

package tauripluginupdater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// installInner is install_inner for a bundle in a .tar.gz.
func (u *Update) installInner(data []byte) error {
	// The app is moved with renames, which only work within one file system, so the temp dirs for backup and
	// extraction go on the app's volume: in the system temp dir when it is there, and next to the app otherwise.
	// If neither is, refuse now rather than fail after the current app has been moved away. The renames act on
	// the install path itself, so a symlink there is not followed.
	info, err := os.Lstat(u.extractPath)
	if err != nil {
		return ioError(err)
	}
	root := ""
	for _, dir := range []string{os.TempDir(), filepath.Dir(u.extractPath)} {
		if there, err := os.Stat(dir); err == nil && device(there) == device(info) {
			root = dir
			break
		}
	}
	if root == "" {
		return ErrTempDirNotOnSameMountPoint
	}
	backupDir, err := os.MkdirTemp(root, "tauri_current_app")
	if err != nil {
		return ioError(err)
	}
	keepBackupDir := false
	defer func() {
		if !keepBackupDir {
			_ = os.RemoveAll(backupDir)
		}
	}()
	extractDir, err := os.MkdirTemp(root, "tauri_updated_app")
	if err != nil {
		return ioError(err)
	}
	// It has the new app, or the previous one after a swap.
	defer func() { _ = os.RemoveAll(extractDir) }()
	if err := extractBundle(data, extractDir); err != nil {
		return ioError(err)
	}
	// The temp dir becomes the installed bundle's root, and it was created with mode 0700, which stops every
	// other user of the machine from launching the updated app.
	if err := os.Chmod(extractDir, 0o755); err != nil {
		return ioError(err)
	}

	// Exchange the current app and the new one in a single step where the file system supports it, so the install
	// path is never empty. Where the swap is not supported, fall back to two renames with a restore on failure.
	// File systems report that with different errors, so anything but a permission error, which needs the
	// privileged install instead, gets the fallback.
	backup := filepath.Join(backupDir, "current_app")
	err = swapBundle(u.extractPath, extractDir)
	if err != nil && !isPermissionDenied(err) {
		err = replaceBundle(u.extractPath, extractDir, backup)
	}
	if err != nil {
		if isPermissionDenied(err) {
			// Use AppleScript to swap the bundles, or move them where the file system cannot swap, with admin
			// privileges.
			script := "do shell script " + applescriptString(privilegedInstallCommand(u.extractPath, extractDir, backup)) + " with administrator privileges"
			if err = u.runScript(script); err != nil {
				slog.Error("failed to move the new app into place: " + err.Error())
				err = errors.New("Failed to move the new app into place")
			}
		}
		if err != nil {
			home, _ := os.UserHomeDir()
			if kept, ok := keepBackupIfNotRestored(u.extractPath, backup, home); ok {
				slog.Error("failed to install the update: " + err.Error())
				keepBackupDir = kept == backup
				return PreviousAppNotRestoredError(kept)
			}
			return ioError(err)
		}
	}
	_ = exec.Command("touch", u.extractPath).Run()
	return nil
}

func device(info os.FileInfo) int32 { return info.Sys().(*syscall.Stat_t).Dev }

// extractBundle extracts the files into dir, without the first part of their paths. Upstream would write above
// dir for a path with "..", which no bundle has.
func extractBundle(data []byte, dir string) error {
	decoder, err := gzip.NewReader(bytes.NewReader(data))
	if errors.Is(err, gzip.ErrHeader) {
		return errors.New("invalid gzip header")
	}
	if err != nil {
		return err
	}
	archive := tar.NewReader(decoder)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		var parts []string
		components := rustpath.Unix.Components(header.Name)
		for c, ok := components.Next(); ok; c, ok = components.Next() {
			parts = append(parts, c.Text)
		}
		path := dir
		if len(parts) > 1 {
			local := filepath.Join(parts[1:]...)
			if !filepath.IsLocal(local) {
				return errors.New("the archive has a file outside of the bundle: " + header.Name)
			}
			path = filepath.Join(dir, local)
		}
		// Ensure parent directories exist
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return err
		}
		if err := unpack(archive, header, path); err != nil {
			return err
		}
	}
}

// unpack is Entry::unpack.
func unpack(content io.Reader, header *tar.Header, path string) error {
	mode := os.FileMode(header.Mode & 0o777)
	directory := header.Typeflag == tar.TypeDir || strings.HasSuffix(header.Name, "/")
	switch {
	case directory:
		if err := os.Mkdir(path, 0o777); err != nil {
			if info, statErr := os.Lstat(path); !errors.Is(err, os.ErrExist) || statErr != nil || !info.IsDir() {
				return err
			}
		}
	case header.Typeflag == tar.TypeLink:
		return os.Link(header.Linkname, path)
	case header.Typeflag == tar.TypeSymlink:
		err := os.Symlink(header.Linkname, path)
		if errors.Is(err, os.ErrExist) {
			if err = removeFile(path); err == nil {
				err = os.Symlink(header.Linkname, path)
			}
		}
		return err
	default:
		if err := writeNewFile(content, path); err != nil {
			return fmt.Errorf("failed to unpack `%s` into `%s`", header.Name, path)
		}
	}
	modified := header.ModTime
	if modified.Unix() == 0 {
		modified = time.Unix(1, 0)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func writeNewFile(content io.Reader, path string) error {
	if err := removeFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	return errors.Join(err, file.Close())
}

// removeFile is remove_file of Rust. Unlike os.Remove it leaves a directory: the one that the bundle goes into has to
// stay when the archive has a file in its place.
func removeFile(path string) error {
	if err := syscall.Unlink(path); err != nil {
		return &os.PathError{Op: "unlink", Path: path, Err: err}
	}
	return nil
}

// swapBundle is swap_bundle. renamex_np is this system call with the directory that the program is in. It is
// called without the function of libSystem, whose error is not to be had from here.
func swapBundle(target, staged string) error {
	const (
		sysRenameatxNp = 488
		atFdcwd        = -2
		renameSwap     = 2
	)
	from, err := syscall.BytePtrFromString(staged)
	if err != nil {
		return err
	}
	to, err := syscall.BytePtrFromString(target)
	if err != nil {
		return err
	}
	here := atFdcwd
	_, _, errno := syscall.Syscall6(sysRenameatxNp, uintptr(here), uintptr(unsafe.Pointer(from)), uintptr(here), uintptr(unsafe.Pointer(to)), renameSwap, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

// runScript runs an AppleScript on the main thread and waits for it.
func (u *Update) runScript(source string) error {
	done := make(chan error, 1)
	if err := u.context.runOnMainThread(func() { done <- executeAppleScript(source) }); err != nil {
		return err
	}
	return <-done
}

// executeAppleScript is Script::new_from_source, compile and execute of osakit 0.3.1.
func executeAppleScript(source string) (err error) {
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/OSAKit.framework/OSAKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
		return err
	}
	objc.AutoreleasePool(func() {
		language := pureobjc.ID(objc.Class("OSALanguage")).Send(objc.Sel("languageForName:"), objc.NSString("AppleScript"))
		script := pureobjc.ID(objc.Class("OSAScript")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithSource:language:"), objc.NSString(source), language)
		if script == 0 {
			err = errors.New("cannot create the script")
			return
		}
		defer objc.Release(script)
		var details pureobjc.ID
		if pureobjc.Send[bool](script, objc.Sel("compileAndReturnError:"), unsafe.Pointer(&details)) &&
			script.Send(objc.Sel("executeAndReturnError:"), unsafe.Pointer(&details)) != 0 {
			return
		}
		message := "the script failed"
		if details != 0 {
			message = objc.GoString(details.Send(objc.Sel("description")))
		}
		err = errors.New(message)
	})
	return err
}
