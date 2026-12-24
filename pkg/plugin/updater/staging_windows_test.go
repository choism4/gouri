//go:build windows

package updater

import (
	"archive/zip"
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func openForTest(path string, access uint32) error {
	p, _ := syscall.UTF16PtrFromString(path)
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	h, err := syscall.CreateFile(p, access, share, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err == nil {
		_ = syscall.CloseHandle(h)
	}
	return err
}

const (
	testWriteDAC   = 0x00040000
	testWriteOwner = 0x00080000
	testDelete     = 0x00010000
	testAddFile    = 0x0002
)

// From the moment the outer directory exists, no other process of the user can list
// it (so nobody learns the staging directory's name before it is locked) or get
// WRITE_DAC, WRITE_OWNER, write or delete access to it.
func TestStagingOuterDirectoryIsOpaqueFromCreation(t *testing.T) {
	tok := filteredUserToken(t)
	user, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	sd, free, err := securityDescriptor(outerDirSDDL(user))
	if err != nil {
		t.Fatal(err)
	}
	defer free()
	outer := filepath.Join(t.TempDir(), "gouri-staging-probe")
	h, err := createDir(outer, sd, fileTraverse|readControl|synchronize)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.CloseHandle(h); _ = os.Remove(outer) }()
	if err := os.Mkdir(filepath.Join(outer, "child"), 0o700); err != nil {
		t.Fatalf("a subdirectory cannot be created: %v", err)
	}
	asFilteredUser(tok, func() {
		if _, err := os.ReadDir(outer); err == nil {
			t.Error("the outer directory can be listed")
		}
		for name, access := range map[string]uint32{"WRITE_DAC": testWriteDAC, "WRITE_OWNER": testWriteOwner, "DELETE": testDelete, "list": 0x1} {
			if err := openForTest(outer, access); err == nil {
				t.Errorf("a handle with %s to the outer directory opened", name)
			}
		}
	})
	_ = os.Remove(filepath.Join(outer, "child"))
}

// A staged tree cannot be written, renamed, re-ACLed or added to, and verify passes;
// remove deletes it.
func TestStagedTreeIsLockedAndHeld(t *testing.T) {
	tok := filteredUserToken(t)
	t.Setenv("TMP", t.TempDir())
	t.Setenv("TEMP", os.Getenv("TMP"))
	s, err := stage("gouri-staging-test-", []stagedEntry{
		{rel: "sub", dir: true},
		{rel: "installer.exe", data: exeBytes},
		{rel: filepath.Join("sub", "helper.dll"), data: []byte("MZ helper")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(s.dir) != s.outer || len(filepath.Base(s.dir)) != 32 {
		t.Fatalf("staging dir %q is not a 128-bit name inside %q", s.dir, s.outer)
	}
	asFilteredUser(tok, func() {
		for _, d := range []string{s.dir, filepath.Join(s.dir, "sub")} {
			for name, access := range map[string]uint32{"WRITE_DAC": testWriteDAC, "WRITE_OWNER": testWriteOwner, "DELETE": testDelete, "FILE_ADD_FILE": testAddFile} {
				if err := openForTest(d, access); err == nil {
					t.Errorf("%s: a handle with %s opened", d, name)
				}
			}
			if err := os.WriteFile(filepath.Join(d, "version.dll"), []byte("MZ"), 0o600); err == nil {
				t.Errorf("%s: a file could be added", d)
			}
		}
		for _, f := range []string{filepath.Join(s.dir, "installer.exe"), filepath.Join(s.dir, "sub", "helper.dll")} {
			for name, access := range map[string]uint32{"write": syscall.GENERIC_WRITE, "WRITE_DAC": testWriteDAC, "DELETE": testDelete} {
				if err := openForTest(f, access); err == nil {
					t.Errorf("%s: a handle with %s opened", f, name)
				}
			}
			if err := os.Rename(f, f+".old"); err == nil {
				t.Errorf("%s could be renamed", f)
			}
		}
	})
	if err := s.verify(); err != nil {
		t.Fatalf("verify: %v", err)
	}
	s.remove()
	if _, err := os.Stat(s.outer); !os.IsNotExist(err) {
		t.Fatalf("staging directory left behind: %v", err)
	}
}

// A zip's nested files are staged with their directories, and the installer is its
// first top-level .exe or .msi.
func TestZipEntriesStagesNestedFiles(t *testing.T) {
	entries, installer, err := zipEntries(zipOf(t, map[string][]byte{"b-setup.exe": exeBytes, "a.txt": []byte("x"), "lib/x/helper.dll": []byte("MZ")}))
	if err != nil {
		t.Fatal(err)
	}
	if installer != "b-setup.exe" {
		t.Fatalf("installer = %q", installer)
	}
	var got []string
	for _, e := range entries {
		got = append(got, filepath.ToSlash(e.rel))
	}
	want := []string{"lib", "lib/x", "a.txt", "b-setup.exe", "lib/x/helper.dll"}
	if len(got) != len(want) {
		t.Fatalf("entries = %q, want %q", got, want)
	}
	for i := range 2 {
		if got[i] != want[i] {
			t.Fatalf("directories = %q, want parents first %q", got[:2], want[:2])
		}
	}
	if _, _, err := zipEntries(zipOf(t, map[string][]byte{"../evil.exe": exeBytes})); err == nil {
		t.Fatal("entry escaping the archive accepted")
	}
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(files[name])
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Once createStagingDir returns, no other handle can get WRITE_DAC to the staging
// directory, not even one opened by file ID (no name needed), while its creation
// handle can still lock it.
func TestStagingDirRefusesWriteDACByFileID(t *testing.T) {
	tok := filteredUserToken(t)
	user, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	create, free1, err := securityDescriptor(stagingDirSDDL(user))
	if err != nil {
		t.Fatal(err)
	}
	defer free1()
	filling, free2, err := securityDescriptor(filledDirSDDL(user))
	if err != nil {
		t.Fatal(err)
	}
	defer free2()
	locked, free3, err := securityDescriptor(lockedDirSDDL(user))
	if err != nil {
		t.Fatal(err)
	}
	defer free3()
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "staging")
	h, err := createStagingDir(dir, stagingSDs{create: create, filling: filling})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.CloseHandle(h); _ = os.Remove(dir) }()
	pd, _ := syscall.UTF16PtrFromString(dir)
	attrs, err := syscall.CreateFile(pd, 0x80, 7, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0) // FILE_READ_ATTRIBUTES
	if err != nil {
		t.Fatal(err)
	}
	id, err := fidFileID(attrs)
	_ = syscall.CloseHandle(attrs)
	if err != nil {
		t.Fatal(err)
	}
	pv, _ := syscall.UTF16PtrFromString(tmp)
	vol, err := syscall.CreateFile(pv, 0, 7, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(vol)
	asFilteredUser(tok, func() {
		for name, access := range map[string]uint32{"WRITE_DAC": testWriteDAC, "WRITE_OWNER": testWriteOwner} {
			if h2, err := fidOpenByID(vol, id, access); err == nil {
				_ = syscall.CloseHandle(h2)
				t.Errorf("opened the staging directory by file ID with %s", name)
			}
			if err := openForTest(dir, access); err == nil {
				t.Errorf("opened the staging directory by path with %s", name)
			}
		}
	})
	if r, _, e := procSetKernelObjectSecurity.Call(uintptr(h), daclSecurityInformation|protectedDACLSecurityInformation, locked); r == 0 {
		t.Fatalf("the creation handle cannot lock the directory: %v", e)
	}
}
