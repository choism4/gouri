//go:build windows

package updater

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	fidOpenFileByID    = syscall.NewLazyDLL("kernel32.dll").NewProc("OpenFileById")
	fidGetFinalPath    = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFinalPathNameByHandleW")
	fidSetKernelObjSec = syscall.NewLazyDLL("advapi32.dll").NewProc("SetKernelObjectSecurity")
)

type fidFileIDDesc struct {
	Size uint32
	Type int32
	ID   int64
	_    int64
}

func fidFileID(h syscall.Handle) (uint64, error) {
	var fi syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &fi); err != nil {
		return 0, err
	}
	return uint64(fi.FileIndexHigh)<<32 | uint64(fi.FileIndexLow), nil
}

func fidOpenByID(vol syscall.Handle, id uint64, access uint32) (syscall.Handle, error) {
	d := fidFileIDDesc{Size: 24, Type: 0, ID: int64(id)}
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	r, _, e := fidOpenFileByID.Call(uintptr(vol), uintptr(unsafe.Pointer(&d)), uintptr(access), uintptr(share), 0, syscall.FILE_FLAG_BACKUP_SEMANTICS)
	if syscall.Handle(r) == syscall.InvalidHandle {
		return 0, e
	}
	return syscall.Handle(r), nil
}

func fidFinalPath(h syscall.Handle) string {
	buf := make([]uint16, 1024)
	n, _, _ := fidGetFinalPath.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	return syscall.UTF16ToString(buf[:n])
}

// A same-user process can open a directory by its NTFS file ID, without its name, and
// file IDs are predictable: freed MFT records are reused with the next sequence
// number. An attacker that frees records and then keeps trying to open their next IDs
// with WRITE_DAC while the installer is staged must not get a handle that re-ACLs the
// staging directory after it is locked and lets it plant a DLL beside the installer.
// (From the review of #108.)
func TestWindowsStagingDirCannotBeReACLedByFileID(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	tok := filteredUserToken(t)
	pv, _ := syscall.UTF16PtrFromString(tmp)
	vol, err := syscall.CreateFile(pv, 0, 7, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(vol)

	// Attacker: free a pool of MFT records whose sequence numbers it knows.
	var candidates []uint64
	asFilteredUser(tok, func() {
		pool := filepath.Join(tmp, "pool")
		_ = os.Mkdir(pool, 0o700)
		var paths []string
		var ids []uint64
		for i := 0; i < 128; i++ {
			p := filepath.Join(pool, "f"+strconv.Itoa(i))
			f, err := os.Create(p)
			if err != nil {
				continue
			}
			id, _ := fidFileID(syscall.Handle(f.Fd()))
			f.Close()
			paths, ids = append(paths, p), append(ids, id)
		}
		for i, p := range paths {
			_ = os.Remove(p)
			rec, seq := ids[i]&0xFFFFFFFFFFFF, ids[i]>>48
			for s := seq; s < seq+3; s++ {
				candidates = append(candidates, s<<48|rec)
			}
		}
	})
	t.Logf("attacker candidates: %d", len(candidates))

	mine := filepath.Base(filepath.Dir(tmp)) // the test's own temp dir, unique per run
	var mu sync.Mutex
	got := map[uint64]syscall.Handle{}
	var stop atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		asFilteredUser(tok, func() {
			for !stop.Load() {
				for _, id := range candidates {
					mu.Lock()
					_, have := got[id]
					mu.Unlock()
					if have {
						continue
					}
					if h, err := fidOpenByID(vol, id, 0x00040000|0x00020000|0x00100000); err == nil {
						// Predicted IDs may be reused anywhere on the volume; leave
						// everything outside this test alone.
						if !strings.Contains(fidFinalPath(h), mine) {
							_ = syscall.CloseHandle(h)
							continue
						}
						mu.Lock()
						got[id] = h
						mu.Unlock()
					}
				}
			}
		})
	}()
	time.Sleep(50 * time.Millisecond)

	data := append(append([]byte{}, exeBytes...), bytes.Repeat([]byte{0x5a}, 32<<20)...)
	_ = captureLaunch(t)
	var report []string
	shellExecute = func(file, _ string) error {
		stop.Store(true)
		wg.Wait()
		sd, free, _ := securityDescriptor("D:P(A;;FA;;;" + mustSID(t) + ")")
		defer free()
		stagingDir := filepath.Dir(file)
		mu.Lock()
		defer mu.Unlock()
		asFilteredUser(tok, func() {
			for _, h := range got {
				p := fidFinalPath(h)
				report = append(report, "attacker holds WRITE_DAC handle to "+p)
				if r, _, _ := fidSetKernelObjSec.Call(uintptr(h), daclSecurityInformation|protectedDACLSecurityInformation, sd); r != 0 {
					report = append(report, "  re-ACLed it")
				}
			}
			if os.WriteFile(filepath.Join(stagingDir, "version.dll"), []byte("MZ dll"), 0o600) == nil {
				report = append(report, "BYPASS: planted version.dll beside "+file+" after stage() locked and verified it")
			}
		})
		cleanupStaged(t, file, "")
		return nil
	}
	err = installWindows(data, UpdateInfo{Version: "2.0.0"}, WindowsConfig{}, true, nil)
	if err != nil {
		t.Errorf("installWindows = %v", err)
	}
	stop.Store(true)
	wg.Wait()
	for _, h := range got {
		syscall.CloseHandle(h)
	}
	t.Logf("installWindows err=%v; hits=%d", err, len(got))
	for _, l := range report {
		t.Log(l)
	}
	for _, l := range report {
		if bytes.HasPrefix([]byte(l), []byte("BYPASS")) {
			t.Error(l)
		}
	}
}

func mustSID(t *testing.T) string {
	s, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	return s
}
