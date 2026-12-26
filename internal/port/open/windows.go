//go:build windows

// Copyright 2015 Sebastian Thiel
// SPDX-License-Identifier: MIT
//
// Translated from open 5.4.5, src/windows.rs, with the feature shellexecute-on-windows. No shell sees the target.

package open

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustpath"
)

var (
	shell32                    = syscall.NewLazyDLL("shell32.dll")
	ole32                      = syscall.NewLazyDLL("ole32.dll")
	shellExecuteEx             = shell32.NewProc("ShellExecuteExW")
	ilCreateFromPath           = shell32.NewProc("ILCreateFromPathW")
	ilFree                     = shell32.NewProc("ILFree")
	shOpenFolderAndSelectItems = shell32.NewProc("SHOpenFolderAndSelectItems")
	coInitializeEx             = ole32.NewProc("CoInitializeEx")
	coUninitialize             = ole32.NewProc("CoUninitialize")
)

const (
	swShowNormal            = 1
	coinitApartmentThreaded = 2
)

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       uintptr
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instApp    uintptr
	idList     uintptr
	class      *uint16
	classKey   uintptr
	hotKey     uint32
	icon       uintptr
	process    uintptr
}

func execute(info shellExecuteInfo) error {
	info.size, info.show = uint32(unsafe.Sizeof(info)), swShowNormal
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok != 1 {
		return osError{err.(syscall.Errno)}
	}
	return nil
}

func wide(s string) (*uint16, error) { return syscall.UTF16PtrFromString(s) }

func thatDetached(path string) error {
	stat, err := os.Stat(path)
	isDir := err == nil && stat.IsDir()
	if isDir && openFolder(path) == nil {
		return nil
	}
	return ExecuteItem(path, isDir)
}

// ExecuteItem opens a file or explores a folder.
func ExecuteItem(path string, isDir bool) error {
	var info shellExecuteInfo
	var err error
	if info.file, err = wide(path); err != nil {
		return err
	}
	if isDir {
		info.verb, _ = wide("explore")
		info.class, _ = wide("folder")
	}
	return execute(info)
}

func openFolder(path string) error {
	full, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return InApartment(func() error {
		list, err := NewItemIDList(rustpath.Windows.Simplified(full))
		if err != nil {
			return err
		}
		defer list.Free()
		return SelectItems(list, []ItemIDList{list})
	})
}

func withDetached(path, app string) error {
	file, err := wide(app)
	if err != nil {
		return err
	}
	// open gives the target as it is, and the program would take what follows a space for more arguments.
	parameters, err := wide(syscall.EscapeArg(path))
	if err != nil {
		return err
	}
	return execute(shellExecuteInfo{file: file, parameters: parameters})
}

// InApartment runs fn on a thread that has COM, which the folder functions of the shell need.
func InApartment(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := coInitializeEx.Call(0, coinitApartmentThreaded); int32(hr) >= 0 {
		defer coUninitialize.Call()
	}
	return fn()
}

// ItemIDList is a path in the form of the shell.
type ItemIDList uintptr

// NewItemIDList returns the list of a path. Free it.
func NewItemIDList(path string) (ItemIDList, error) {
	p, err := wide(path)
	if err != nil {
		return 0, err
	}
	list, _, err := ilCreateFromPath.Call(uintptr(unsafe.Pointer(p)))
	if list == 0 {
		return 0, osError{err.(syscall.Errno)}
	}
	return ItemIDList(list), nil
}

// Free gives the memory back.
func (l ItemIDList) Free() { ilFree.Call(uintptr(l)) }

// SelectItems shows a folder with these items selected. It needs InApartment.
func SelectItems(folder ItemIDList, items []ItemIDList) error {
	hr, _, _ := shOpenFolderAndSelectItems.Call(uintptr(folder), uintptr(len(items)), uintptr(unsafe.Pointer(&items[0])), 0)
	if hr != 0 {
		return osError{syscall.Errno(uint32(hr))}
	}
	return nil
}

func rawStatus(*os.ProcessState) (uint32, bool) { return 0, false }

func detach(*exec.Cmd) {}
