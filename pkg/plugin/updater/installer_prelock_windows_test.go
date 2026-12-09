//go:build windows

package updater

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"
)

var (
	plAdvapi32                = syscall.NewLazyDLL("advapi32.dll")
	plSetKernelObjectSecurity = plAdvapi32.NewProc("SetKernelObjectSecurity")
	plCreateRestrictedToken   = plAdvapi32.NewProc("CreateRestrictedToken")
	plImpersonateLoggedOnUser = plAdvapi32.NewProc("ImpersonateLoggedOnUser")
	plRevertToSelf            = plAdvapi32.NewProc("RevertToSelf")
)

// filteredUserToken returns this user's token as a non-elevated process of the user
// has it: Administrators deny-only and no privileges. CI runs tests as an elevated
// administrator, whose group membership and backup/restore privileges bypass DACLs.
func filteredUserToken(t *testing.T) syscall.Token {
	t.Helper()
	p, _ := syscall.GetCurrentProcess()
	var tok syscall.Token
	if err := syscall.OpenProcessToken(p, 0x1|0x2|0x4|0x8, &tok); err != nil { // ASSIGN_PRIMARY|DUPLICATE|IMPERSONATE|QUERY
		t.Fatal(err)
	}
	defer tok.Close()
	admins, err := syscall.StringToSid("S-1-5-32-544")
	if err != nil {
		t.Fatal(err)
	}
	disable := struct {
		Sid  *syscall.SID
		Attr uint32
	}{Sid: admins}
	var filtered syscall.Token
	const disableMaxPrivilege = 0x1
	if r, _, e := plCreateRestrictedToken.Call(uintptr(tok), disableMaxPrivilege, 1, uintptr(unsafe.Pointer(&disable)), 0, 0, 0, 0, uintptr(unsafe.Pointer(&filtered))); r == 0 {
		t.Fatalf("CreateRestrictedToken: %v", e)
	}
	t.Cleanup(func() { _ = filtered.Close() })
	return filtered
}

// asFilteredUser runs fn on a thread impersonating tok.
func asFilteredUser(tok syscall.Token, fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // the thread is discarded with its impersonation
		if r, _, _ := plImpersonateLoggedOnUser.Call(uintptr(tok)); r == 0 {
			return
		}
		fn()
		_, _, _ = plRevertToSelf.Call()
		runtime.UnlockOSThread()
	}()
	<-done
}

// preLockAttacker is a process of the same user that watches the temp dir while the
// updater prepares an update and opens every handle it can on what appears there:
// WRITE_DAC on directories and write access on files (kept for the verified copy,
// written and closed again for anything else). Access is checked when a handle is
// opened, so anything opened before a lock keeps working after it.
type preLockAttacker struct {
	tok      syscall.Token
	tmp      string
	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}

	mu    sync.Mutex
	dirs  map[string]syscall.Handle
	files map[string]syscall.Handle
}

func startPreLockAttacker(tok syscall.Token, tmp string) *preLockAttacker {
	a := &preLockAttacker{tok: tok, tmp: tmp, stop: make(chan struct{}), done: make(chan struct{}),
		dirs: map[string]syscall.Handle{}, files: map[string]syscall.Handle{}}
	go asFilteredUser(tok, a.run)
	return a
}

var evilBytes = []byte("MZ\x90\x00 evil!")

func (a *preLockAttacker) run() {
	defer close(a.done)
	const writeDAC, readControl = 0x00040000, 0x00020000
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	for {
		select {
		case <-a.stop:
			return
		default:
		}
		_ = filepath.WalkDir(a.tmp, func(path string, d os.DirEntry, err error) error {
			if err != nil || path == a.tmp {
				return nil
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			p, _ := syscall.UTF16PtrFromString(path)
			if d.IsDir() {
				if _, ok := a.dirs[path]; !ok {
					if h, err := syscall.CreateFile(p, writeDAC|readControl, share, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0); err == nil {
						a.dirs[path] = h
					}
				}
				return nil
			}
			// Keep overwriting the start, so whatever the updater writes, this wins.
			h, ok := a.files[path]
			if !ok {
				var err error
				if h, err = syscall.CreateFile(p, syscall.GENERIC_WRITE, share, nil, syscall.OPEN_EXISTING, 0, 0); err != nil {
					return nil
				}
				// A handle kept open on the file to launch would only make a hold
				// taken before launch fail, so keep one only on the verified copy the
				// installer is made from, which nothing holds.
				if !strings.Contains(path, "gouri-verified-update-") {
					defer syscall.CloseHandle(h)
				} else {
					a.files[path] = h
				}
			}
			_, _ = syscall.Seek(h, 0, 0)
			var n uint32
			_ = syscall.WriteFile(h, evilBytes, &n, nil)
			return nil
		})
	}
}

// strike stops watching and uses the handles it got: it rewrites every file it holds,
// grants itself full access on every directory it holds and plants a DLL there. It
// returns what worked.
func (a *preLockAttacker) strike(t *testing.T) (got []string) {
	a.stopOnce.Do(func() { close(a.stop) })
	<-a.done
	asFilteredUser(a.tok, func() { got = a.strikeNow(t) })
	return got
}

func (a *preLockAttacker) strikeNow(t *testing.T) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var got []string
	for path, h := range a.files {
		_, _ = syscall.Seek(h, 0, 0)
		var n uint32
		if syscall.WriteFile(h, evilBytes, &n, nil) == nil {
			got = append(got, "wrote through a pre-lock handle to "+filepath.Base(path))
		}
	}
	user, err := currentUserSIDForTest()
	if err != nil {
		t.Fatal(err)
	}
	sd, free, err := sddlForTest("D:P(A;OICI;FA;;;" + user + ")")
	if err != nil {
		t.Fatal(err)
	}
	defer free()
	for path, h := range a.dirs {
		if r, _, _ := plSetKernelObjectSecurity.Call(uintptr(h), 0x4|0x80000000, sd); r == 0 {
			continue
		}
		got = append(got, "re-ACLed "+filepath.Base(path)+" through a pre-lock handle")
		if os.WriteFile(filepath.Join(path, "version.dll"), []byte("MZ dll"), 0o600) == nil {
			got = append(got, "planted version.dll in "+filepath.Base(path))
		}
	}
	return got
}

func (a *preLockAttacker) close() {
	a.stopOnce.Do(func() { close(a.stop) })
	<-a.done
	for _, h := range a.files {
		_ = syscall.CloseHandle(h)
	}
	for _, h := range a.dirs {
		_ = syscall.CloseHandle(h)
	}
}

func currentUserSIDForTest() (string, error) {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String()
}

func sddlForTest(sddl string) (uintptr, func(), error) {
	p, _ := syscall.UTF16PtrFromString(sddl)
	var sd uintptr
	if r, _, e := testConvertSDDL.Call(uintptr(unsafe.Pointer(p)), 1, uintptr(unsafe.Pointer(&sd)), 0); r == 0 {
		return 0, nil, e
	}
	return sd, func() { _, _, _ = testLocalFree.Call(sd) }, nil
}

// A same-user process that opens handles while the update is being prepared must not
// be able to change what UAC elevates: not the bytes of the installer (directly, or
// through the verified copy it is made from) and not the files beside it.
func TestWindowsInstallerSurvivesPreLockHandles(t *testing.T) {
	for name, head := range map[string][]byte{"nsis": exeBytes, "msi": msiBytes} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMP", tmp)
			t.Setenv("TEMP", tmp)
			// Large enough that preparing it takes a while, as a real installer does.
			data := append(append([]byte{}, head...), bytes.Repeat([]byte{0x5a}, 32<<20)...)
			archive := artifact(t, data)
			_ = captureLaunch(t)
			attacker := startPreLockAttacker(filteredUserToken(t), tmp)
			defer attacker.close()
			var problems []string
			launched := false
			shellExecute = func(file, params string) error {
				cleanupStaged(t, file, params)
				launched = true
				installer := file
				if strings.EqualFold(filepath.Base(file), "msiexec.exe") {
					installer = msiPathFromParams(t, params)
				} else if name == "msi" {
					problems = append(problems, "an .msi update was launched as "+filepath.Base(file))
				}
				problems = append(problems, attacker.strike(t)...)
				if got, err := os.ReadFile(installer); err != nil || !bytes.Equal(got, data) {
					problems = append(problems, fmt.Sprintf("installer at launch is not the verified bytes (read err %v, starts %q)", err, head16(got)))
				}
				return nil
			}
			err := InstallAndRelaunch(archive, "", signedFor(t, data)...)
			if !launched {
				t.Fatalf("installer was not launched: %v", err)
			}
			if len(problems) > 0 {
				t.Errorf("pre-lock handles changed what UAC runs:\n  %s", joinLines(problems))
			}
		})
	}
}

func head16(b []byte) []byte {
	if len(b) > 16 {
		return b[:16]
	}
	return b
}

func joinLines(s []string) string {
	out := ""
	for i, l := range s {
		if i > 0 {
			out += "\n  "
		}
		out += l
	}
	return out
}

// cleanupStaged removes the staged directories of a launched installer when the test
// ends: the outer one cannot be listed, so t.TempDir could not remove it.
func cleanupStaged(t *testing.T, file, params string) {
	installer := file
	if strings.EqualFold(filepath.Base(file), "msiexec.exe") {
		if rest, ok := strings.CutPrefix(params, `/i "`); ok {
			if j := strings.IndexByte(rest, '"'); j >= 0 {
				installer = rest[:j]
			}
		}
	}
	dir := filepath.Dir(installer)
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
		if outer := filepath.Dir(dir); strings.HasPrefix(filepath.Base(outer), "gouri-") {
			_ = os.Remove(outer)
		}
	})
}
