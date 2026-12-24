//go:build windows

package tauripluginshell

import (
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
)

func TestKillProcessThatHasEnded(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which ends at once")
	cmd := helper(t, "exit:3").buildExecCmd()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.CloseHandle(ended) }()
	if s, err := syscall.WaitForSingleObject(ended, 20_000); s != syscall.WAIT_OBJECT_0 {
		t.Fatalf("the child did not end: %#x %v", s, err)
	}
	if err := killProcess(cmd.Process); err != nil {
		t.Errorf("before the wait: %v", err)
	}
	state, err := cmd.Process.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if state.ExitCode() != 3 {
		t.Errorf("exit code %d, want the child's own", state.ExitCode())
	}
	if err := killProcess(cmd.Process); err != nil {
		t.Errorf("after the wait: %v", err)
	}
}

// os_pipe makes handles that no other child of this process gets.
func TestPipeIsNotInherited(t *testing.T) {
	r, w, err := pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = r.Close(), w.Close() }()
	getHandleInformation := kernel32.NewProc("GetHandleInformation")
	for _, h := range []uintptr{r.Fd(), w.Fd()} {
		var flags uint32
		if ok, _, err := getHandleInformation.Call(h, uintptr(unsafe.Pointer(&flags))); ok == 0 {
			t.Fatal(err)
		}
		if flags&syscall.HANDLE_FLAG_INHERIT != 0 {
			t.Errorf("another child would inherit the handle: flags %#x", flags)
		}
	}
}
