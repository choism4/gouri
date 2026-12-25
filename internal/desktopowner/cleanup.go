package desktopowner

import (
	"io"
	"log/slog"
	"slices"
	"sync"
)

// What the process holds and has to let go of before it ends or starts itself again. In Tauri these are
// entries of resources_table, which cleanup_before_exit drops. Here it is a list of the process, because
// an application can take its lock before it makes the application. With the current backends nobody
// calls Cleanup.
var cleanups struct {
	mu   sync.Mutex
	list []io.Closer
}

// OnCleanup has c closed by the next Cleanup, on the owner thread. c is compared, so it is a pointer.
func OnCleanup(c io.Closer) {
	cleanups.mu.Lock()
	defer cleanups.mu.Unlock()
	cleanups.list = append(cleanups.list, c)
}

// Forget is for what is closed earlier.
func Forget(c io.Closer) {
	cleanups.mu.Lock()
	defer cleanups.mu.Unlock()
	cleanups.list = slices.DeleteFunc(cleanups.list, func(o io.Closer) bool { return o == c })
}

// Cleanup closes everything once, in the order of OnCleanup.
func Cleanup() {
	cleanups.mu.Lock()
	list := cleanups.list
	cleanups.list = nil
	cleanups.mu.Unlock()
	for _, c := range list { // without the lock: Close may call Forget
		if err := c.Close(); err != nil {
			slog.Error("cleanup_before_exit", "error", err)
		}
	}
}
