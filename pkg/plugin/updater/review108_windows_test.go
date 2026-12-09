//go:build windows

package updater

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

// Review probe for #108: a same-user process that opens a handle while the private
// directory is still writable keeps that access after lockDir/holdFiles.

var rvSetKernelObjectSecurity = syscall.NewLazyDLL("advapi32.dll").NewProc("SetKernelObjectSecurity")

// A write handle to the verified copy, opened before lockDir, still writes after it,
// and installWindows then launches those bytes.
func TestReview108VerifiedCopyWriteHandleSurvivesLock(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	dir, err := privateDir("gouri-verified-update-")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "update")
	if err := os.WriteFile(path, exeBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	attacker, err := os.OpenFile(path, os.O_WRONLY, 0) // during the writable window
	if err != nil {
		t.Fatal(err)
	}
	if err := lockDir(dir); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Fatal("fresh write open after lock succeeded (unexpected)")
	}
	evil := []byte("MZ\x90\x00 evil!")
	_, werr := attacker.WriteAt(evil, 0)
	attacker.Close()
	_ = captureLaunch(t)
	var launched []byte
	shellExecute = func(file, _ string) error { launched, _ = os.ReadFile(file); return nil }
	ierr := installWindows(path, UpdateInfo{Version: "2.0.0"}, WindowsConfig{}, true, nil)
	t.Logf("write via pre-lock handle err=%v; installWindows err=%v; launched=%q", werr, ierr, launched)
	if werr == nil && bytes.Equal(launched, evil) {
		t.Errorf("BYPASS: bytes written through a pre-lock handle were launched")
	}
}

// A directory handle with WRITE_DAC, opened before lockDir, re-ACLs the locked and
// held directory, after which a DLL can be planted beside the installer.
func TestReview108DirWriteDACHandleSurvivesLock(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	dir, err := privateDir("gouri-2.0.0-updater-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "installer.exe"), exeBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	p, _ := syscall.UTF16PtrFromString(dir)
	const writeDAC, readControl = 0x00040000, 0x00020000
	h, err := syscall.CreateFile(p, writeDAC|readControl, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	if err := lockDir(dir); err != nil {
		t.Fatal(err)
	}
	release, err := holdFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := tryOpenDACL(dir); err == nil {
		t.Fatal("path re-ACL after lock succeeded (unexpected)")
	}
	user, _ := currentUserSID()
	sd, free, err := securityDescriptor("D:P(A;OICI;FA;;;" + user + ")")
	if err != nil {
		t.Fatal(err)
	}
	defer free()
	r, _, e := rvSetKernelObjectSecurity.Call(uintptr(h), daclSecurityInformation|protectedDACLSecurityInformation, sd)
	planted := os.WriteFile(filepath.Join(dir, "version.dll"), []byte("MZ dll"), 0o600)
	t.Logf("re-ACL via pre-lock handle ok=%v (%v); plant err=%v", r != 0, e, planted)
	if r != 0 && planted == nil {
		t.Errorf("BYPASS: DLL planted beside the held installer after lock")
	}
	_ = unsafe.Pointer(nil)
}
