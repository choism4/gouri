//go:build windows

package updater

import (
	"bytes"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"unsafe"
)

// Staging an installer that runs elevated.
//
// UAC elevates whatever the installer path holds when the user consents, so no
// other process of the same user may be able to change it, or add a file beside it
// (a DLL the installer loads), from the moment it is written. Windows checks access
// when a handle is opened, not when it is used, so locking things down after writing
// them is not enough on its own: a handle opened while they were writable keeps
// working. And the directory cannot be both filled by this process and impossible to
// re-ACL for every other process of the same user from its creation. Hence:
//
//   - An outer directory is created (NtCreateFile, which returns a handle) with a
//     protected DACL that lets the user traverse it and create subdirectories but not
//     list it, and never gives anyone WRITE_DAC or WRITE_OWNER (the OWNER RIGHTS
//     entry takes the owner's implicit rights away). Its handle shares reading only,
//     so from creation on nobody else can hold write or delete access to it (it
//     cannot be renamed and replaced).
//   - Inside it, the staging directory gets a 128-bit random name, so it cannot be
//     found by listing (the outer directory cannot be listed or watched). It is
//     created the same way, writable by the user, and held from creation. Its
//     creation handle is granted the owner's implicit WRITE_DAC, and uses it at once
//     to add an OWNER RIGHTS entry, so no other handle can get WRITE_DAC. That
//     matters because a directory can also be opened by its NTFS file ID, without
//     its name, and file IDs are predictable (freed records are reused with the next
//     sequence number). An OWNER RIGHTS entry given at creation would also keep
//     WRITE_DAC from the creation handle, so this is a separate call: between it and
//     NtCreateFile a process that predicted the ID can still get WRITE_DAC. That gap
//     is a few microseconds and cannot be closed without a SID only this process
//     has, which normal tokens do not offer.
//   - Each file is created with its final DACL (read, execute and delete for the
//     user) and written through the handle that created it, which shares nothing.
//   - The staging directory's DACL is then replaced through its creation handle with
//     one that lets the user only read, execute and delete, again with an OWNER
//     RIGHTS entry: from here on nobody can add a file or re-ACL it.
//   - Every file is held open sharing reading only, so nothing can write, rename or
//     delete it until this process exits. Opening a hold fails if anyone still has
//     write or delete access.
//   - Right before launch, verify reads every file through its held handle and
//     compares its SHA-256 with the bytes that were verified, and checks that each
//     directory holds exactly the staged entries.
//
// This is defense in depth: a process of the same user can also open this process
// and change its memory, which no file layout prevents.
//
// SYSTEM and Administrators may read and execute, for the elevated installer and
// msiexec's service. The user keeps delete rights so the directories can be removed
// when the launch fails.

var (
	advapi32                    = syscall.NewLazyDLL("advapi32.dll")
	procConvertStringSDToSD     = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procSetKernelObjectSecurity = advapi32.NewProc("SetKernelObjectSecurity")
	procLocalFree               = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
	ntdll                       = syscall.NewLazyDLL("ntdll.dll")
	procNtCreateFile            = ntdll.NewProc("NtCreateFile")
	procRtlNtStatusToDosError   = ntdll.NewProc("RtlNtStatusToDosError")
)

const (
	daclSecurityInformation          = 0x00000004
	protectedDACLSecurityInformation = 0x80000000

	// FILE_ALL_ACCESS without WRITE_DAC and WRITE_OWNER.
	userDirRights = "0x1301ff"
)

// Without inheritance flags: every directory and file gets its own explicit DACL.

// outerDirRights: traverse, add subdirectory, read attributes, delete, read control
// and synchronize; not list.
const outerDirRights = "0x1300a4"

func outerDirSDDL(user string) string {
	return "D:P(A;;" + outerDirRights + ";;;" + user + ")(A;;" + outerDirRights + ";;;OW)(A;;FRFX;;;SY)(A;;FRFX;;;BA)"
}

// stagingDirSDDL is the staging directory's DACL at creation. It has no OWNER RIGHTS
// entry, so the owner's implicit WRITE_DAC is granted to the creation handle (NTFS
// silently leaves WRITE_DAC out of a creation handle when the new DACL denies it).
// filledDirSDDL replaces it through that handle at once: with OWNER RIGHTS, nobody
// else can get WRITE_DAC, while the creation handle keeps the access it was granted
// and locks the directory once it is filled.
func stagingDirSDDL(user string) string {
	return "D:P(A;;" + userDirRights + ";;;" + user + ")(A;;FRFX;;;SY)(A;;FRFX;;;BA)"
}

func filledDirSDDL(user string) string {
	return "D:P(A;;" + userDirRights + ";;;" + user + ")(A;;" + userDirRights + ";;;OW)(A;;FRFX;;;SY)(A;;FRFX;;;BA)"
}

func lockedDirSDDL(user string) string {
	return "D:P(A;;FRFXSD;;;" + user + ")(A;;FRFX;;;OW)(A;;FRFX;;;SY)(A;;FRFX;;;BA)"
}

func stagedFileSDDL(user string) string {
	return "D:P(A;;FRFXSD;;;" + user + ")(A;;FRFX;;;OW)(A;;FRFX;;;SY)(A;;FRFX;;;BA)"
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

type unicodeString struct {
	Length, MaximumLength uint16
	Buffer                *uint16
}

type objectAttributes struct {
	Length             uint32
	RootDirectory      syscall.Handle
	ObjectName         *unicodeString
	Attributes         uint32
	SecurityDescriptor uintptr
	SecurityQoS        uintptr
}

type ioStatusBlock struct {
	Status, Information uintptr
}

const (
	statusObjectNameCollision = 0xC0000035

	objCaseInsensitive = 0x40
	fileCreate         = 2
	fileDirectoryFile  = 0x1
	fileSyncIONonAlert = 0x20
	fileOpenReparse    = 0x00200000

	fileListDirectory = 0x0001
	fileTraverse      = 0x0020
	readControl       = 0x00020000
	writeDAC          = 0x00040000
	synchronize       = 0x00100000
)

var errNameCollision = errors.New("name exists")

// createDir creates the directory path with security descriptor sd and returns a
// handle that shares reading only and has whatever of access the descriptor allows.
func createDir(path string, sd uintptr, access uint32) (syscall.Handle, error) {
	nt, err := syscall.UTF16FromString(`\??\` + path)
	if err != nil {
		return 0, err
	}
	name := unicodeString{Length: uint16(2 * (len(nt) - 1)), MaximumLength: uint16(2 * len(nt)), Buffer: &nt[0]}
	oa := objectAttributes{ObjectName: &name, Attributes: objCaseInsensitive, SecurityDescriptor: sd}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h syscall.Handle
	var iosb ioStatusBlock
	status, _, _ := procNtCreateFile.Call(
		uintptr(unsafe.Pointer(&h)),
		uintptr(access),
		uintptr(unsafe.Pointer(&oa)),
		uintptr(unsafe.Pointer(&iosb)),
		0,
		syscall.FILE_ATTRIBUTE_DIRECTORY,
		syscall.FILE_SHARE_READ,
		fileCreate,
		fileDirectoryFile|fileSyncIONonAlert|fileOpenReparse,
		0, 0)
	if status == statusObjectNameCollision {
		return 0, errNameCollision
	}
	if status != 0 {
		e, _, _ := procRtlNtStatusToDosError.Call(status)
		return 0, fmt.Errorf("create %s: %w", path, syscall.Errno(e))
	}
	runtime.KeepAlive(nt)
	return h, nil
}

// stagingSDs are the security descriptors a staging directory goes through.
type stagingSDs struct{ create, filling uintptr }

// createStagingDir creates a staging directory (see stagingDirSDDL) and returns its
// creation handle, which alone can change its DACL from then on.
func createStagingDir(path string, sds stagingSDs) (syscall.Handle, error) {
	h, err := createDir(path, sds.create, stagingDirAccess)
	if err != nil {
		return 0, err
	}
	if r, _, e := procSetKernelObjectSecurity.Call(uintptr(h), daclSecurityInformation|protectedDACLSecurityInformation, sds.filling); r == 0 {
		_ = syscall.CloseHandle(h)
		_ = os.Remove(path)
		return 0, fmt.Errorf("drop owner rights on %s: %w", path, e)
	}
	return h, nil
}

// stagedEntry is a file (data) or directory (dir) to stage, by slash-free relative
// path components.
type stagedEntry struct {
	rel  string
	dir  bool
	data []byte
}

// staging is a staged, locked and held directory tree; see the comment at the top.
type staging struct {
	outer    string
	dir      string
	outerH   syscall.Handle
	dirs     map[string]syscall.Handle // by relative path ("" is the staging dir)
	files    map[string]syscall.Handle
	expected map[string][sha256.Size]byte
	children map[string][]string // expected entries of each directory
}

const stagingDirAccess = fileListDirectory | fileTraverse | readControl | writeDAC | synchronize

// stage creates a new outer directory in the temp dir named prefix plus a random
// suffix, and in it a staging directory holding entries, as described at the top of
// this file. On error nothing is left behind.
func stage(prefix string, entries []stagedEntry) (_ *staging, err error) {
	user, err := currentUserSID()
	if err != nil {
		return nil, err
	}
	outerSD, freeOuter, err := securityDescriptor(outerDirSDDL(user))
	if err != nil {
		return nil, err
	}
	defer freeOuter()
	dirSD, freeDir, err := securityDescriptor(stagingDirSDDL(user))
	if err != nil {
		return nil, err
	}
	defer freeDir()
	fillingSD, freeFilling, err := securityDescriptor(filledDirSDDL(user))
	if err != nil {
		return nil, err
	}
	defer freeFilling()
	sds := stagingSDs{create: dirSD, filling: fillingSD}
	fileSD, freeFile, err := securityDescriptor(stagedFileSDDL(user))
	if err != nil {
		return nil, err
	}
	defer freeFile()
	lockedSD, freeLocked, err := securityDescriptor(lockedDirSDDL(user))
	if err != nil {
		return nil, err
	}
	defer freeLocked()

	s := &staging{dirs: map[string]syscall.Handle{}, files: map[string]syscall.Handle{},
		expected: map[string][sha256.Size]byte{}, children: map[string][]string{"": nil}}
	for range 100 {
		outer := filepath.Join(os.TempDir(), prefix+strconv.FormatUint(uint64(mrand.Uint32()), 10))
		h, err := createDir(outer, outerSD, fileTraverse|readControl|synchronize)
		if errors.Is(err, errNameCollision) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.outer, s.outerH = outer, h
		break
	}
	if s.outer == "" {
		return nil, errors.New("no unused private directory name")
	}
	defer func() {
		if err != nil {
			s.remove()
		}
	}()
	var secret [16]byte
	if _, err := crand.Read(secret[:]); err != nil {
		return nil, err
	}
	s.dir = filepath.Join(s.outer, hex.EncodeToString(secret[:]))
	h, err := createStagingDir(s.dir, sds)
	if err != nil {
		return nil, err
	}
	s.dirs[""] = h

	for _, e := range entries {
		parent, base := filepath.Split(filepath.Clean(e.rel))
		parent = filepath.Clean(parent)
		if parent == "." {
			parent = ""
		}
		if _, ok := s.dirs[parent]; !ok {
			return nil, fmt.Errorf("stage %s: parent directory not staged first", e.rel)
		}
		rel := filepath.Join(parent, base)
		if _, dup := s.expected[rel]; dup {
			return nil, fmt.Errorf("stage %s: duplicate entry", e.rel)
		}
		if _, dup := s.dirs[rel]; dup {
			return nil, fmt.Errorf("stage %s: duplicate entry", e.rel)
		}
		path := filepath.Join(s.dir, rel)
		s.children[parent] = append(s.children[parent], base)
		if e.dir {
			h, err := createStagingDir(path, sds)
			if err != nil {
				return nil, err
			}
			s.dirs[rel], s.children[rel] = h, nil
			continue
		}
		if err := createWrittenFile(path, e.data, fileSD); err != nil {
			return nil, err
		}
		s.expected[rel] = sha256.Sum256(e.data)
	}

	// No more entries: nobody can add any or re-ACL. Deepest first.
	rels := make([]string, 0, len(s.dirs))
	for rel := range s.dirs {
		rels = append(rels, rel)
	}
	slices.SortFunc(rels, func(a, b string) int { return len(b) - len(a) })
	for _, rel := range rels {
		if r, _, e := procSetKernelObjectSecurity.Call(uintptr(s.dirs[rel]), daclSecurityInformation|protectedDACLSecurityInformation, lockedSD); r == 0 {
			return nil, fmt.Errorf("lock %s: %w", filepath.Join(s.dir, rel), e)
		}
	}
	for rel := range s.expected {
		p, err := syscall.UTF16PtrFromString(filepath.Join(s.dir, rel))
		if err != nil {
			return nil, err
		}
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			return nil, fmt.Errorf("hold %s: %w", rel, err)
		}
		s.files[rel] = h
	}
	return s, s.verify()
}

// createWrittenFile creates path with security descriptor sd, sharing nothing, and
// writes data through that handle.
func createWrittenFile(path string, data []byte, sd uintptr) error {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa := &syscall.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	h, err := syscall.CreateFile(p, syscall.GENERIC_WRITE, 0, sa, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	f := os.NewFile(uintptr(h), path)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// verify reads every staged file through its held handle and checks it against the
// verified bytes, and checks that every directory holds exactly the staged entries.
func (s *staging) verify() error {
	for rel, want := range s.expected {
		h := s.files[rel]
		if _, err := syscall.Seek(h, 0, io.SeekStart); err != nil {
			return err
		}
		sum := sha256.New()
		buf := make([]byte, 64<<10)
		for {
			var n uint32
			if err := syscall.ReadFile(h, buf, &n, nil); err != nil {
				return fmt.Errorf("recheck %s: %w", rel, err)
			}
			if n == 0 {
				break
			}
			sum.Write(buf[:n])
		}
		if got := sum.Sum(nil); !bytes.Equal(got, want[:]) {
			return fmt.Errorf("%s: staged installer file %s changed after it was written", ErrCodeSignatureInvalid, rel)
		}
	}
	for rel, want := range s.children {
		entries, err := os.ReadDir(filepath.Join(s.dir, rel))
		if err != nil {
			return err
		}
		got := make([]string, 0, len(entries))
		for _, e := range entries {
			got = append(got, e.Name())
		}
		want = slices.Clone(want)
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			return fmt.Errorf("%s: staged directory %q holds %q, not %q", ErrCodeSignatureInvalid, filepath.Join(s.dir, rel), got, want)
		}
	}
	return nil
}

// release closes the holds. Until then nothing in the directories can change.
func (s *staging) release() {
	for rel, h := range s.files {
		_ = syscall.CloseHandle(h)
		delete(s.files, rel)
	}
	for rel, h := range s.dirs {
		_ = syscall.CloseHandle(h)
		delete(s.dirs, rel)
	}
	if s.outerH != 0 {
		_ = syscall.CloseHandle(s.outerH)
		s.outerH = 0
	}
}

// remove releases the holds and deletes the directories.
func (s *staging) remove() {
	s.release()
	removeStaged(s.outer, s.dir)
}

// removeStaged deletes a staging directory and its outer directory, which cannot be
// listed, so the staging directory is named.
func removeStaged(outer, dir string) {
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	_ = os.Remove(outer)
}

// writePrivateCopy writes data to a new staged private directory and returns its
// path; cleanup removes it.
func writePrivateCopy(data []byte) (path string, cleanup func(), err error) {
	s, err := stage("gouri-verified-update-", []stagedEntry{{rel: "update", data: data}})
	if err != nil {
		return "", nil, err
	}
	s.release()
	return filepath.Join(s.dir, "update"), func() { removeStaged(s.outer, s.dir) }, nil
}
