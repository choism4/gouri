//go:build windows

package updater

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

var (
	testAdvapi32         = syscall.NewLazyDLL("advapi32.dll")
	testConvertSDDL      = testAdvapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	testSetFileSecurityW = testAdvapi32.NewProc("SetFileSecurityW")
	testLocalFree        = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

// tryOpenDACL tries to replace path's DACL with one that lets Everyone do anything,
// as a same-user process would to undo the lock.
func tryOpenDACL(path string) error {
	sddl, err := syscall.UTF16PtrFromString("D:P(A;OICI;FA;;;WD)")
	if err != nil {
		return err
	}
	var sd uintptr
	if r, _, e := testConvertSDDL.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&sd)), 0); r == 0 {
		return e
	}
	defer testLocalFree.Call(sd)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	const daclSecurityInformation = 0x4
	if r, _, e := testSetFileSecurityW.Call(uintptr(unsafe.Pointer(p)), daclSecurityInformation, sd); r == 0 {
		return e
	}
	return nil
}

// The installer UAC runs must be the verified bytes. %TEMP% lets any process of the
// same user replace files there, so between the copy and the UAC prompt the setup
// could be swapped (tauri-plugin-updater has the same window). The installer now
// sits in a directory only the current user can read, which is locked read-only
// before launch: no write, no new file, no DACL change. Before the fix every one of
// these succeeded.
func TestWindowsInstallerIsLockedBeforeLaunch(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	for name, data := range map[string][]byte{"nsis": exeBytes, "msi": msiBytes} {
		t.Run(name, func(t *testing.T) {
			l := captureLaunch(t)
			var installer string
			var lockedAtLaunch []string
			shellExecute = func(file, params string) error {
				cleanupStaged(t, file, params)
				installer = file
				if name == "msi" {
					installer = msiPathFromParams(t, params)
				}
				if f, err := os.OpenFile(installer, os.O_WRONLY, 0); err == nil {
					_ = f.Close()
					lockedAtLaunch = append(lockedAtLaunch, "installer is writable")
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(installer), "planted.exe"), []byte("MZ"), 0o600); err == nil {
					lockedAtLaunch = append(lockedAtLaunch, "a file can be added beside the installer")
				}
				if err := os.Rename(installer, installer+".old"); err == nil {
					_ = os.Rename(installer+".old", installer)
					lockedAtLaunch = append(lockedAtLaunch, "the installer can be renamed away")
				}
				if err := tryOpenDACL(installer); err == nil {
					lockedAtLaunch = append(lockedAtLaunch, "the installer's DACL can be rewritten")
				}
				if err := tryOpenDACL(filepath.Dir(installer)); err == nil {
					lockedAtLaunch = append(lockedAtLaunch, "the directory's DACL can be rewritten")
				}
				if got, err := os.ReadFile(installer); err != nil || string(got) != string(data) {
					lockedAtLaunch = append(lockedAtLaunch, "installer unreadable or not the verified bytes")
				}
				return nil
			}
			if err := installWindows(data, UpdateInfo{Version: "2.0.0"}, WindowsConfig{}, true, nil); err != nil {
				t.Fatalf("installWindows = %v", err)
			}
			if !l.exited || installer == "" {
				t.Fatal("installer was not launched")
			}
			if len(lockedAtLaunch) != 0 {
				t.Fatalf("at launch: %v", lockedAtLaunch)
			}
		})
	}
}

// msiPathFromParams returns the quoted .msi path from msiexec's /i "<path>" argument.
func msiPathFromParams(t *testing.T, params string) string {
	t.Helper()
	const prefix = `/i "`
	if len(params) < len(prefix) || params[:len(prefix)] != prefix {
		t.Fatalf("msiexec params %q do not start with /i", params)
	}
	rest := params[len(prefix):]
	for i := range rest {
		if rest[i] == '"' {
			return rest[:i]
		}
	}
	t.Fatalf("unterminated msi path in %q", params)
	return ""
}
