//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

const (
	createSuspended              = 0x00000004
	processTerminate             = 0x0001
	processSetQuota              = 0x0100
	jobObjectExtendedLimitInfo   = 9
	jobObjectLimitKillOnJobClose = 0x00002000
	th32csSnapThread             = 0x00000004
	threadSuspendResume          = 0x0002
	resumeThreadError            = ^uintptr(0)
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW     = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObj = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob   = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject   = kernel32.NewProc("TerminateJobObject")
	procCreateToolhelp32Snap = kernel32.NewProc("CreateToolhelp32Snapshot")
	procThread32First        = kernel32.NewProc("Thread32First")
	procThread32Next         = kernel32.NewProc("Thread32Next")
	procOpenThread           = kernel32.NewProc("OpenThread")
	procResumeThread         = kernel32.NewProc("ResumeThread")
)

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
	// Match MSVC 8-byte trailing alignment on 32-bit Windows (int64 is 4-byte aligned in Go on 386).
	_ [4 * (1 - unsafe.Sizeof(uintptr(0))/8)]byte
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type threadEntry32 struct {
	Size           uint32
	Usage          uint32
	ThreadID       uint32
	OwnerProcessID uint32
	BasePri        int32
	DeltaPri       int32
	Flags          uint32
}

// hookProcessTree owns the Windows Job Object assigned to a hook process before
// its main thread resumes, guaranteeing every descendant is contained and killed
// atomically by TerminateJobObject (and on handle close if the parent exits abruptly).
type hookProcessTree struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	job    syscall.Handle
	closed bool
}

func (pt *hookProcessTree) hasJob() bool {
	pt.mu.Lock()
	defer pt.mu.Unlock()
	return pt.job != 0 && !pt.closed
}

func (pt *hookProcessTree) terminate() {
	pt.mu.Lock()
	job := pt.job
	closed := pt.closed
	cmd := pt.cmd
	pt.mu.Unlock()
	if job != 0 && !closed {
		r1, _, _ := procTerminateJobObject.Call(uintptr(job), 1)
		if r1 != 0 {
			return
		}
	}
	killHookProcessTree(cmd)
}

func (pt *hookProcessTree) forceTerminate() {
	pt.mu.Lock()
	job := pt.job
	closed := pt.closed
	cmd := pt.cmd
	pt.mu.Unlock()
	if job != 0 && !closed {
		_, _, _ = procTerminateJobObject.Call(uintptr(job), 1)
		return
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (pt *hookProcessTree) close() {
	pt.mu.Lock()
	if pt.closed {
		pt.mu.Unlock()
		return
	}
	pt.closed = true
	job := pt.job
	pt.job = 0
	pt.mu.Unlock()
	if job != 0 {
		_ = syscall.CloseHandle(job)
	}
}

func assignNewKillOnCloseJob(pid uint32) (syscall.Handle, error) {
	r1, _, callErr := procCreateJobObjectW.Call(0, 0)
	if r1 == 0 {
		return 0, fmt.Errorf("CreateJobObjectW: %w", callErr)
	}
	job := syscall.Handle(r1)
	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r1, _, callErr = procSetInformationJobObj.Call(
		uintptr(job),
		jobObjectExtendedLimitInfo,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r1 == 0 {
		_ = syscall.CloseHandle(job)
		return 0, fmt.Errorf("SetInformationJobObject: %w", callErr)
	}
	procH, err := syscall.OpenProcess(processSetQuota|processTerminate, false, pid)
	if err != nil {
		_ = syscall.CloseHandle(job)
		return 0, fmt.Errorf("OpenProcess(%d): %w", pid, err)
	}
	defer syscall.CloseHandle(procH)
	r1, _, callErr = procAssignProcessToJob.Call(uintptr(job), uintptr(procH))
	if r1 == 0 {
		_ = syscall.CloseHandle(job)
		return 0, fmt.Errorf("AssignProcessToJobObject(%d): %w", pid, callErr)
	}
	return job, nil
}

func resumeProcessThreads(pid uint32) error {
	snapR, _, callErr := procCreateToolhelp32Snap.Call(th32csSnapThread, 0)
	if snapR == uintptr(syscall.InvalidHandle) {
		return fmt.Errorf("CreateToolhelp32Snapshot: %w", callErr)
	}
	snap := syscall.Handle(snapR)
	defer syscall.CloseHandle(snap)

	var te threadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	r1, _, callErr := procThread32First.Call(uintptr(snap), uintptr(unsafe.Pointer(&te)))
	if r1 == 0 {
		return fmt.Errorf("Thread32First: %w", callErr)
	}
	resumed := 0
	for {
		if te.OwnerProcessID == pid {
			thR, _, openErr := procOpenThread.Call(threadSuspendResume, 0, uintptr(te.ThreadID))
			if thR == 0 {
				return fmt.Errorf("OpenThread(%d): %w", te.ThreadID, openErr)
			}
			resR, _, resErr := procResumeThread.Call(thR)
			_ = syscall.CloseHandle(syscall.Handle(thR))
			if resR == resumeThreadError {
				return fmt.Errorf("ResumeThread(%d): %w", te.ThreadID, resErr)
			}
			resumed++
		}
		te.Size = uint32(unsafe.Sizeof(te))
		r1, _, _ = procThread32Next.Call(uintptr(snap), uintptr(unsafe.Pointer(&te)))
		if r1 == 0 {
			break
		}
	}
	if resumed == 0 {
		return fmt.Errorf("no threads found for suspended process %d", pid)
	}
	return nil
}

// startHookProcess starts cmd suspended, assigns it to a KILL_ON_JOB_CLOSE Job
// Object before its main thread executes any instruction, and then resumes it.
// If job creation or assignment fails (for example on a host policy disallowing
// nested jobs), the process is still resumed and falls back to taskkill /T /F.
func startHookProcess(cmd *exec.Cmd, shouldCancel func() bool) (*hookProcessTree, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createSuspended
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := uint32(cmd.Process.Pid)
	job, _ := assignNewKillOnCloseJob(pid)
	pt := &hookProcessTree{cmd: cmd, job: job}
	if shouldCancel != nil && shouldCancel() {
		pt.terminate()
		pt.close()
		_ = cmd.Wait()
		return nil, context.Canceled
	}
	if err := resumeProcessThreads(pid); err != nil {
		pt.terminate()
		pt.close()
		_ = cmd.Wait()
		return nil, err
	}
	return pt, nil
}

func hostExeSuffix() string {
	return ".exe"
}

func terminateChildProcess(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}

func configureHookProcess(*exec.Cmd) {}

// configureBlockingHook is retained for parity with Unix; runBlockingHook
// assigns cmd.Cancel to terminate the hookProcessTree directly.
func configureBlockingHook(*exec.Cmd) {}

// killHookProcessTree stops the hook and every descendant (cmd.exe -> npm -> node)
// as a fallback when no Job Object handle is attached.
func killHookProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
		_ = cmd.Process.Kill()
	}
}

// shellCommand runs script through `cmd /S /C`, like tauri-cli hooks on Windows. The command
// line is passed verbatim: Go's default argument quoting escapes inner quotes with
// backslashes, which cmd.exe does not understand, so `echo x > "C:\a b\f"` would break.
func shellCommand(ctx context.Context, script string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /S /C "` + script + `"`}
	return cmd
}
