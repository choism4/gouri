// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin

package scope

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/ebitengine/purego"
)

const darwinPathMax = 1024 // MAXPATHLEN

var (
	realpathOnce sync.Once
	realpathFn   func(path string, resolved *byte) uintptr
	errnoFn      func() *int32
	realpathErr  error
)

func loadRealpath() {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		realpathErr = err
		return
	}
	sym, err := purego.Dlsym(lib, "realpath$DARWIN_EXTSN")
	if err != nil {
		sym, err = purego.Dlsym(lib, "realpath")
		if err != nil {
			realpathErr = err
			return
		}
	}
	purego.RegisterFunc(&realpathFn, sym)
	if errSym, err := purego.Dlsym(lib, "__error"); err == nil {
		purego.RegisterFunc(&errnoFn, errSym)
	}
}

// canonicalizeUnixPath matches Rust std::fs::canonicalize on Darwin by calling
// libSystem's realpath via purego without opening the target file for reading.
// This avoids blocking on named pipes (FIFOs) without a writer and preserves
// canonical APFS/HFS+ on-disk casing even for unreadable files.
func canonicalizeUnixPath(path string) (string, error) {
	if strings.IndexByte(path, 0) >= 0 {
		return "", syscall.EINVAL
	}
	realpathOnce.Do(loadRealpath)
	if realpathErr != nil {
		return "", realpathErr
	}
	buf := make([]byte, darwinPathMax)
	// Pin the goroutine to one OS thread so __error reads the errno set by realpath.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ret := realpathFn(path, &buf[0])
	if ret == 0 {
		if errnoFn != nil {
			if e := *errnoFn(); e != 0 {
				return "", syscall.Errno(e)
			}
		}
		return "", syscall.ENOENT
	}
	end := bytes.IndexByte(buf, 0)
	if end < 0 {
		return "", syscall.ENAMETOOLONG
	}
	return string(buf[:end]), nil
}

func canonicalizeWindowsPath(path string) (string, error) {
	// Fallback only reached when unit tests exercise Windows-mode paths on Darwin.
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return ensureWindowsVerbatim(real), nil
}

func tryCanonicalizeIfExistsWindows(p string) (string, error) {
	return p, nil
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}
