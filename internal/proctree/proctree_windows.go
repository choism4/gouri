//go:build windows

package proctree

import (
	"fmt"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	createJobObject          = kernel32.NewProc("CreateJobObjectW")
	setInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	assignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	terminateJobObject       = kernel32.NewProc("TerminateJobObject")
	ntResumeProcess          = syscall.NewLazyDLL("ntdll.dll").NewProc("NtResumeProcess")
)

// killAfterEnd: the job and the handle of the process stay valid until release, and as long as
// the handle is open, no other process gets the number.
const killAfterEnd = true

type tree struct {
	mu      sync.Mutex // Release can come while a context ends the tree
	process syscall.Handle
	job     syscall.Handle // 0 if there is none
}

// start has the command in its job before it runs, so nothing that it starts can be missed.
func (p *Process) start() error {
	const createSuspended = 0x4
	job, err := newJob()
	if err != nil {
		p.NoJob = err
	} else {
		if p.cmd.SysProcAttr == nil {
			p.cmd.SysProcAttr = &syscall.SysProcAttr{}
		}
		p.cmd.SysProcAttr.CreationFlags |= createSuspended
	}
	p.tree.job = job
	if err := p.cmd.Start(); err != nil {
		p.tree.release()
		return err
	}
	if err := p.assignAndResume(); err != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
		p.tree.release()
		return err
	}
	return nil
}

func (p *Process) assignAndResume() error {
	const terminate, setQuota, suspendResume = 0x1, 0x100, 0x800
	// cmd holds the process until Wait, so this number is its own.
	process, err := syscall.OpenProcess(terminate|setQuota|suspendResume, false, uint32(p.cmd.Process.Pid))
	if err != nil {
		return fmt.Errorf("OpenProcess: %w", err)
	}
	p.tree.process = process
	if p.tree.job == 0 {
		return nil // it is not suspended
	}
	if ok, _, err := assignProcessToJobObject.Call(uintptr(p.tree.job), uintptr(process)); ok == 0 {
		p.NoJob = fmt.Errorf("AssignProcessToJobObject: %w", err)
		_ = syscall.CloseHandle(p.tree.job)
		p.tree.job = 0
	}
	// ResumeThread would need the handle of the thread, which os/exec has closed.
	if status, _, _ := ntResumeProcess.Call(uintptr(process)); int32(status) < 0 {
		return fmt.Errorf("NtResumeProcess: status %#x", uint32(status))
	}
	return nil
}

func newJob() (syscall.Handle, error) {
	h, _, err := createJobObject.Call(0, 0)
	if h == 0 {
		return 0, fmt.Errorf("CreateJobObject: %w", err)
	}
	const breakawayOK, killOnJobClose = 0x800, 0x2000
	job := syscall.Handle(h)
	if err := limitJob(job, breakawayOK|killOnJobClose); err != nil {
		_ = syscall.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// limitJob sets the LimitFlags of a job and no other limit.
func limitJob(job syscall.Handle, flags uint64) error {
	// A JOBOBJECT_EXTENDED_LIMIT_INFORMATION has 144 bytes, or 112 on 32-bit Windows. Its
	// LimitFlags are at byte 16.
	info := [18]uint64{2: flags}
	const extendedLimitInformation, size = 9, 80 + 8*unsafe.Sizeof(uintptr(0))
	if ok, _, err := setInformationJobObject.Call(uintptr(job), extendedLimitInformation, uintptr(unsafe.Pointer(&info)), size); ok == 0 {
		return fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return nil
}

func (t *tree) kill(cmd *exec.Cmd, _ bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.process == 0 {
		return // released
	}
	if t.job != 0 {
		if ok, _, _ := terminateJobObject.Call(uintptr(t.job), 1); ok != 0 {
			return
		}
	}
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
		_ = cmd.Process.Kill()
	}
}

func (t *tree) release() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job != 0 {
		_ = limitJob(t.job, 0) // or closing the handle would end the job
		_ = syscall.CloseHandle(t.job)
		t.job = 0
	}
	if t.process != 0 {
		_ = syscall.CloseHandle(t.process)
		t.process = 0
	}
}
