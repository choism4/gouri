//go:build windows

package updater

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"
)

var (
	advapi32                 = syscall.NewLazyDLL("advapi32.dll")
	procConvertStringSDToSD  = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procSetFileSecurityW     = advapi32.NewProc("SetFileSecurityW")
	procLocalFree            = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
	errNoPrivateDirAvailable = errors.New("no unused private directory name")
)

const (
	daclSecurityInformation          = 0x00000004
	protectedDACLSecurityInformation = 0x80000000
)

// The DACLs of private update directories, in SDDL. SY (SYSTEM) and BA
// (Administrators) may read and execute, so the elevated installer, msiexec's service
// and an over-the-shoulder administrator can run it; nobody else has access.
//
// writableSDDL is set when the directory is created, before anything is written:
// the current user has full control. lockedSDDL replaces it once the installer is
// written: the current user may only read, execute and delete (to clean up), so no
// process of that user can change a file or add one. The OW (OWNER RIGHTS) entry
// takes away the owner's implicit right to rewrite the DACL.
func writableSDDL(user string) string {
	return "D:P(A;OICI;FA;;;" + user + ")(A;OICI;FRFX;;;SY)(A;OICI;FRFX;;;BA)"
}

func lockedSDDL(user string) string {
	return "D:P(A;OICI;FRFXSD;;;" + user + ")(A;OICI;FRFX;;;OW)(A;OICI;FRFX;;;SY)(A;OICI;FRFX;;;BA)"
}

func currentUserSID() (string, error) {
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

// securityDescriptor converts sddl; free releases it.
func securityDescriptor(sddl string) (sd uintptr, free func(), err error) {
	p, err := syscall.UTF16PtrFromString(sddl)
	if err != nil {
		return 0, nil, err
	}
	if r, _, e := procConvertStringSDToSD.Call(uintptr(unsafe.Pointer(p)), 1, uintptr(unsafe.Pointer(&sd)), 0); r == 0 {
		return 0, nil, fmt.Errorf("ConvertStringSecurityDescriptorToSecurityDescriptorW: %w", e)
	}
	return sd, func() { _, _, _ = procLocalFree.Call(sd) }, nil
}

// privateDir creates a new directory in the temp dir that only the current user (plus
// SYSTEM and Administrators, read-only) can access. The DACL is set atomically at
// creation, so no other process ever sees it open; %TEMP%'s inherited ACL would let
// other processes of the user replace its files.
func privateDir(prefix string) (string, error) {
	user, err := currentUserSID()
	if err != nil {
		return "", err
	}
	sd, free, err := securityDescriptor(writableSDDL(user))
	if err != nil {
		return "", err
	}
	defer free()
	sa := &syscall.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	for range 100 {
		dir := filepath.Join(os.TempDir(), prefix+strconv.FormatUint(uint64(rand.Uint32()), 10))
		p, err := syscall.UTF16PtrFromString(dir)
		if err != nil {
			return "", err
		}
		err = syscall.CreateDirectory(p, sa)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, syscall.ERROR_ALREADY_EXISTS) {
			return "", fmt.Errorf("create private directory: %w", err)
		}
	}
	return "", errNoPrivateDirAvailable
}

// lockDir makes dir and everything in it read-only for the current user (see
// lockedSDDL), files first, then dir itself.
func lockDir(dir string) error {
	user, err := currentUserSID()
	if err != nil {
		return err
	}
	sd, free, err := securityDescriptor(lockedSDDL(user))
	if err != nil {
		return err
	}
	defer free()
	var paths []string
	if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, path)
		return nil
	}); err != nil {
		return err
	}
	for i := len(paths) - 1; i >= 0; i-- { // children before their directory
		p, err := syscall.UTF16PtrFromString(paths[i])
		if err != nil {
			return err
		}
		if r, _, e := procSetFileSecurityW.Call(uintptr(unsafe.Pointer(p)), daclSecurityInformation|protectedDACLSecurityInformation, sd); r == 0 {
			return fmt.Errorf("lock %s: %w", paths[i], e)
		}
	}
	return nil
}

// holdFiles opens every file under dir for reading and shares it for reading only,
// so while the handles are open no process can write, rename or delete those files
// even with delete rights. release closes them.
func holdFiles(dir string) (release func(), err error) {
	var handles []syscall.Handle
	release = func() {
		for _, h := range handles {
			_ = syscall.CloseHandle(h)
		}
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		p, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			return fmt.Errorf("hold %s: %w", path, err)
		}
		handles = append(handles, h)
		return nil
	})
	if err != nil {
		release()
		return nil, err
	}
	return release, nil
}
