//go:build darwin

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

const renameSwap = 0x2 // RENAME_SWAP from <stdio.h>

var (
	renamexOnce sync.Once
	renamexFn   uintptr
	renamexErr  error
)

// swapPaths exchanges staged and target in one step with renamex_np(RENAME_SWAP), so
// target never stops existing. File systems without the swap (HFS+, some network
// volumes) return an error and the caller falls back to two renames.
func swapPaths(staged, target string) error {
	renamexOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			renamexErr = err
			return
		}
		renamexFn, renamexErr = purego.Dlsym(lib, "renamex_np")
	})
	if renamexErr != nil {
		return fmt.Errorf("renamex_np unavailable: %w", renamexErr)
	}
	from := append([]byte(staged), 0)
	to := append([]byte(target), 0)
	r1, _, errno := purego.SyscallN(renamexFn, uintptr(unsafe.Pointer(&from[0])), uintptr(unsafe.Pointer(&to[0])), renameSwap)
	if int32(r1) == 0 {
		return nil
	}
	if errno == 0 {
		return fmt.Errorf("renamex_np(%q, %q) failed", staged, target)
	}
	return &os.LinkError{Op: "renamex_np", Old: staged, New: target, Err: syscall.Errno(errno)}
}

// runPrivilegedShell runs shellCommand as root through osascript's "with administrator
// privileges", which shows the system authentication dialog, like the Tauri updater.
func runPrivilegedShell(shellCommand string) error {
	script := "do shell script " + appleScriptString(shellCommand) + " with administrator privileges"
	out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}
