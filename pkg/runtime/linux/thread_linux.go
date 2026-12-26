//go:build !android

package linux

import (
	"log/slog"
	"os"
	"sync"
	"syscall"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/desktopowner"
)

// IsMainThread reports whether the caller is on the thread of GTK, which is the main one of the process.
func IsMainThread() bool { return syscall.Gettid() == os.Getpid() }

// DispatchMainAsync runs fn on the main thread later, like App.DispatchMainAsync of the application of the process.
// Without an application there is no loop that could run it, and the log says so.
func DispatchMainAsync(fn func()) {
	if fn == nil {
		return
	}
	app, ok := desktopowner.DialogService().(interface{ DispatchMainAsync(func()) })
	if !ok {
		slog.Error("linux: DispatchMainAsync without an application")
		return
	}
	app.DispatchMainAsync(fn)
}

// DispatchMainSync runs fn on the main thread and waits for it: at once if the caller is there or if there is no
// application yet.
func DispatchMainSync(fn func()) {
	if fn == nil {
		return
	}
	app, ok := desktopowner.DialogService().(interface{ DispatchMainSync(func()) })
	if !ok || IsMainThread() {
		fn()
		return
	}
	app.DispatchMainSync(fn)
}

var loadLibraries = sync.OnceValues(func() (*ResolvedLibraries, error) {
	return resolveLibraries(func(name string) (uintptr, error) {
		return purego.Dlopen(name, purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	})
})

// LoadLibraries opens GTK 3, WebKitGTK and what belongs to them, once. An application needs no call of it: it is for a
// program that wants to know before it starts one whether they are installed.
func LoadLibraries() (*ResolvedLibraries, error) { return loadLibraries() }
