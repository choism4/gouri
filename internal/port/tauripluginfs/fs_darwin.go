// SPDX-License-Identifier: MIT OR Apache-2.0

package tauripluginfs

import (
	"errors"
	"runtime"
	"sync"
	"syscall"

	"github.com/ebitengine/purego"
)

func times(st *syscall.Stat_t) (at, mt syscall.Timespec) { return st.Atimespec, st.Mtimespec }

func birthtime(st *syscall.Stat_t, _ int, _ string, _ bool) *uint64 {
	return msec(st.Birthtimespec.Nano())
}

var libSystem = sync.OnceValues(func() (c struct {
	fclonefileat func(from, dir int32, to string, flags uint32) int32
	fcopyfile    func(from, to int32, state uintptr, flags uint32) int32
	errno        func() *int32
}, err error) {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return c, err
	}
	for name, f := range map[string]any{"fclonefileat": &c.fclonefileat, "fcopyfile": &c.fcopyfile, "__error": &c.errno} {
		symbol, err := purego.Dlsym(lib, name)
		if err != nil {
			return c, err
		}
		purego.RegisterFunc(f, symbol)
	}
	return c, nil
})

// copyFile makes a clone where the disk can, and else copies the data, the times, the rights and the attributes, such as
// the tags of the Finder.
func copyFile(from, to string) error {
	c, err := libSystem()
	if err != nil {
		return err
	}
	r, mode, err := openSource(from)
	if err != nil {
		return err
	}
	defer r.Close()
	run := func(f func() int32) error {
		runtime.LockOSThread() // errno is of the thread
		defer runtime.UnlockOSThread()
		if f() == 0 {
			return nil
		}
		return syscall.Errno(*c.errno()) //nolint:gosec // is positive
	}
	const cwd = -2 // AT_FDCWD
	err = control(r, func(fd int) error {
		return run(func() int32 { return c.fclonefileat(int32(fd), cwd, to, 0) }) //nolint:gosec // is a descriptor
	})
	if !errors.Is(err, syscall.ENOTSUP) && !errors.Is(err, syscall.EEXIST) && !errors.Is(err, syscall.EXDEV) {
		return err
	}
	w, regular, err := openTarget(to, mode)
	if err != nil {
		return err
	}
	const metadata, data = 7, 8 // COPYFILE_METADATA, COPYFILE_DATA
	flags := uint32(data)
	if regular {
		flags |= metadata
	}
	err = control(r, func(source int) error {
		return control(w, func(target int) error {
			return run(func() int32 { return c.fcopyfile(int32(source), int32(target), 0, flags) }) //nolint:gosec // are descriptors
		})
	})
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}
