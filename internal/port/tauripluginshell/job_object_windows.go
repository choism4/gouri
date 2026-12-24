//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/process/job_object.rs, which is
// adapted from process-wrap (https://github.com/watchexec/process-wrap,
// Apache-2.0 OR MIT).

package tauripluginshell

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	processTerminate    = 0x0001
	processSetQuota     = 0x0100
	threadSuspendResume = 0x0002
	resumeThreadFailed  = 0xFFFFFFFF
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
	procThread32First            = kernel32.NewProc("Thread32First")
	procThread32Next             = kernel32.NewProc("Thread32Next")
	procOpenThread               = kernel32.NewProc("OpenThread")
	procResumeThread             = kernel32.NewProc("ResumeThread")
)

type threadEntry32 struct {
	size           uint32
	usage          uint32
	threadID       uint32
	ownerProcessID uint32
	basePri        int32
	deltaPri       int32
	flags          uint32
}

// jobObject is an owned job object handle. Closing it leaves the processes in the
// job running.
type jobObject struct{ handle syscall.Handle }

// assignJobObject mirrors JobObject::assign: it creates a job object, assigns the
// CREATE_SUSPENDED child to it and resumes the child.
func assignJobObject(child *os.Process) (*jobObject, error) {
	h, _, err := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return nil, os.NewSyscallError("CreateJobObjectW", err)
	}
	job := &jobObject{syscall.Handle(h)}
	// child keeps its own handle, so its ID still names it. That handle is not
	// available, and need not have the two rights this takes.
	process, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(child.Pid))
	if err != nil {
		job.close()
		return nil, os.NewSyscallError("OpenProcess", err)
	}
	ok, _, err := procAssignProcessToJobObject.Call(uintptr(job.handle), uintptr(process))
	_ = syscall.CloseHandle(process)
	if ok == 0 {
		job.close()
		return nil, os.NewSyscallError("AssignProcessToJobObject", err)
	}
	if err := resumeThreads(uint32(child.Pid)); err != nil {
		job.close()
		return nil, err
	}
	return job, nil
}

func (j *jobObject) terminate() error {
	if ok, _, err := procTerminateJobObject.Call(uintptr(j.handle), 1); ok == 0 {
		return os.NewSyscallError("TerminateJobObject", err)
	}
	return nil
}

// close mirrors <JobObject as Drop>::drop.
func (j *jobObject) close() {
	if j != nil {
		_ = syscall.CloseHandle(j.handle)
	}
}

// resumeThreads resumes a suspended child. Its main thread handle was closed right
// after CreateProcess, so its threads have to be looked up again.
func resumeThreads(pid uint32) error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return os.NewSyscallError("CreateToolhelp32Snapshot", err)
	}
	defer func() { _ = syscall.CloseHandle(snapshot) }()
	return resumeSnapshotThreads(snapshot, pid)
}

func resumeSnapshotThreads(snapshot syscall.Handle, pid uint32) error {
	var entry threadEntry32
	entry.size = uint32(unsafe.Sizeof(entry))
	found, _, _ := procThread32First.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
	for found != 0 {
		if entry.ownerProcessID == pid {
			thread, _, err := procOpenThread.Call(threadSuspendResume, 0, uintptr(entry.threadID))
			if thread == 0 {
				return os.NewSyscallError("OpenThread", err)
			}
			count, _, err := procResumeThread.Call(thread)
			_ = syscall.CloseHandle(syscall.Handle(thread))
			if uint32(count) == resumeThreadFailed {
				return os.NewSyscallError("ResumeThread", err)
			}
		}
		found, _, _ = procThread32Next.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
	}
	return nil
}
