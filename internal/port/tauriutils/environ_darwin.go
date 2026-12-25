// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from Rust std, library/std/src/sys/env/unix.rs: environ and env for Apple systems.
package tauriutils

import (
	"os"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The Go runtime copies the environment from where the kernel put it. A library that was loaded with the
// program can have changed it before, and macOS may keep the changed one elsewhere. Rust reads that one and
// gives it to child processes.
func init() {
	current := environ()
	if current == nil {
		return
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, ok := current[name]; !ok {
			_ = os.Unsetenv(name)
		}
	}
	for name, value := range current {
		if v, ok := os.LookupEnv(name); !ok || v != value {
			_ = os.Setenv(name, value)
		}
	}
}

// environ is the environment of the C library, nil if it cannot be read.
func environ() map[string]string {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	symbol, err := purego.Dlsym(lib, "_NSGetEnviron")
	if err != nil {
		return nil
	}
	var get func() ***byte
	purego.RegisterFunc(&get, symbol)

	vars := map[string]string{}
	entry := *get()
	if entry == nil {
		return vars
	}
	for ; *entry != nil; entry = (**byte)(unsafe.Add(unsafe.Pointer(entry), unsafe.Sizeof(*entry))) {
		n := 0
		for *(*byte)(unsafe.Add(unsafe.Pointer(*entry), n)) != 0 {
			n++
		}
		name, value, ok := strings.Cut(string(unsafe.Slice(*entry, n)), "=")
		if _, twice := vars[name]; ok && name != "" && !twice { // getenv finds the first one
			vars[name] = value
		}
	}
	return vars
}
