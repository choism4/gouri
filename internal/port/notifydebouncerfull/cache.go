// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from notify-debouncer-full 0.6.0, src/cache.rs, and file-id 0.2.3, src/lib.rs.

package notifydebouncerfull

import (
	"os"
	"runtime"

	"github.com/choism4/gouri/internal/port/notify"
	"github.com/choism4/gouri/internal/port/rustpath"
)

// cache is FileIdCache: it connects a rename by the numbers of files, where the system does not.
type cache interface {
	id(path string) any
	add(path string, recursive bool)
	remove(path string)
}

func recommendedCache() cache {
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		return noCache{}
	}
	return idMap{}
}

type noCache struct{}

func (noCache) id(string) any    { return nil }
func (noCache) add(string, bool) {}
func (noCache) remove(string)    {}

// idMap is FileIdMap.
type idMap map[string]any

func (m idMap) id(path string) any { return m[path] }

func (m idMap) add(path string, recursive bool) {
	depth := 1
	if recursive {
		depth = -1
	}
	_ = notify.Walk(path, depth, func(path string, info os.FileInfo) error {
		if id := fileID(path, info); id != nil {
			m[path] = id
		}
		return nil
	})
}

func (m idMap) remove(path string) {
	for p := range m {
		if rustpath.Host.StartsWith(p, path) {
			delete(m, p)
		}
	}
}
