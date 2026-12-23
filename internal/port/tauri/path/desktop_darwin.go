//go:build darwin && !ios

package path

import (
	"os"
	"sync"

	"github.com/ebitengine/purego"
)

const csDarwinUserTempDir = 65537 // _CS_DARWIN_USER_TEMP_DIR on macOS

var (
	confstrOnce sync.Once
	confstrFn   func(name int32, buf *byte, length uintptr) uintptr
	confstrErr  error
)

func loadConfstr() error {
	confstrOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			confstrErr = err
			return
		}
		purego.RegisterLibFunc(&confstrFn, lib, "confstr")
	})
	return confstrErr
}

// platformTempDir mirrors Rust std::env::temp_dir() on macOS: prefers TMPDIR
// when non-empty, otherwise queries confstr(_CS_DARWIN_USER_TEMP_DIR), falling
// back to /tmp.
func platformTempDir() string {
	if v := os.Getenv("TMPDIR"); v != "" {
		return v
	}
	if err := loadConfstr(); err == nil && confstrFn != nil {
		n := confstrFn(csDarwinUserTempDir, nil, 0)
		if n > 1 && n < 4096 {
			buf := make([]byte, n)
			got := confstrFn(csDarwinUserTempDir, &buf[0], n)
			if got > 1 && got <= n {
				// Strip trailing NUL.
				end := got - 1
				for end > 0 && buf[end-1] == 0 {
					end--
				}
				if end > 0 {
					return string(buf[:end])
				}
			}
		}
	}
	return os.TempDir()
}
