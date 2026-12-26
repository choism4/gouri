// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from Rust std, library/std/src/sys/pal/unix/os.rs: current_exe for Apple systems.

//go:build !ios

package executable

import (
	"errors"

	"github.com/ebitengine/purego"
)

// path asks dyld, as Rust does. os.Executable looks behind the environment in the memory of the process, where nothing is
// found once a library that was loaded with the program has called unsetenv.
func path() (string, error) {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return "", err
	}
	symbol, err := purego.Dlsym(lib, "_NSGetExecutablePath")
	if err != nil {
		return "", err
	}
	var executablePath func(buf *byte, size *uint32) int32
	purego.RegisterFunc(&executablePath, symbol)

	// Rust returns the last OS error here, which dyld does not set.
	failed := errors.New("_NSGetExecutablePath failed")
	var size uint32
	executablePath(nil, &size)
	if size == 0 {
		return "", failed
	}
	buf := make([]byte, size)
	if executablePath(&buf[0], &size) != 0 {
		return "", failed
	}
	return string(buf[:size-1]), nil // without the NUL
}
