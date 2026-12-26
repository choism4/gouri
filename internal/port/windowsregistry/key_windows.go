// Copyright (c) Microsoft Corporation.
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from windows-registry 0.6.1, src/key.rs, src/open_options.rs and src/value.rs.

// Package windowsregistry translates what the plugins use of windows-registry 0.6.1.
package windowsregistry

import (
	"encoding/binary"
	"math"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	regCreateKeyEx = win32.Advapi32DLL.NewProc("RegCreateKeyExW")
	regSetValueEx  = win32.Advapi32DLL.NewProc("RegSetValueExW")
	regDeleteValue = win32.Advapi32DLL.NewProc("RegDeleteValueW")
	regDeleteTree  = win32.Advapi32DLL.NewProc("RegDeleteTreeW")
)

// Error is a windows_result::Error that a function of the registry has given. Its text has no number.
type Error syscall.Errno

func (e Error) Error() string { return rustio.Text(syscall.Errno(e)) }

// HRESULT is the code that the error has in Rust.
func (e Error) HRESULT() int32 { return int32(uint32(e) | 0x80070000) }

// Is makes errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) work.
func (e Error) Is(target error) bool { return target == error(syscall.Errno(e)) }

func check(r uintptr) error {
	if r == 0 {
		return nil
	}
	return Error(r)
}

// Key is a registry key.
type Key syscall.Handle

const (
	ClassesRoot  = Key(syscall.HKEY_CLASSES_ROOT)
	CurrentUser  = Key(syscall.HKEY_CURRENT_USER)
	LocalMachine = Key(syscall.HKEY_LOCAL_MACHINE)
)

const (
	Read  = 0x20019
	Write = 0x20006

	typeString       = 1
	typeExpandString = 2
	typeBytes        = 3
	typeUint32       = 4
	typeUint64       = 11

	invalidData = 13
)

// wide is pcwstr. What is behind a NUL counts for the data of a value but not for a name, as in Rust.
func wide(s string) []uint16 { return append(utf16.Encode([]rune(s)), 0) }

// Create opens the key and makes it if it does not exist.
func (k Key) Create(path string) (Key, error) {
	p, sub := wide(path), Key(0)
	r, _, _ := regCreateKeyEx.Call(uintptr(k), uintptr(unsafe.Pointer(&p[0])), 0, 0, 0, Read|Write, 0, uintptr(unsafe.Pointer(&sub)), 0)
	return sub, check(r)
}

// Open opens a key. access is Read, Write or both.
func (k Key) Open(path string, access uint32) (Key, error) {
	p, sub := wide(path), Key(0)
	r, _, _ := win32.ProcRegOpenKeyExW.Call(uintptr(k), uintptr(unsafe.Pointer(&p[0])), 0, uintptr(access), uintptr(unsafe.Pointer(&sub)))
	return sub, check(r)
}

func (k Key) Close() { _ = syscall.RegCloseKey(syscall.Handle(k)) }

// RemoveTree removes a key with all that is in it.
func (k Key) RemoveTree(path string) error {
	p := wide(path)
	r, _, _ := regDeleteTree.Call(uintptr(k), uintptr(unsafe.Pointer(&p[0])))
	return check(r)
}

func (k Key) RemoveValue(name string) error {
	p := wide(name)
	r, _, _ := regDeleteValue.Call(uintptr(k), uintptr(unsafe.Pointer(&p[0])))
	return check(r)
}

func (k Key) SetString(name, value string) error {
	v := wide(value)
	return k.set(name, typeString, unsafe.Slice((*byte)(unsafe.Pointer(&v[0])), 2*len(v)))
}

func (k Key) SetBytes(name string, value []byte) error { return k.set(name, typeBytes, value) }

func (k Key) set(name string, kind uintptr, value []byte) error {
	p := wide(name)
	r, _, _ := regSetValueEx.Call(uintptr(k), uintptr(unsafe.Pointer(&p[0])), 0, kind, uintptr(unsafe.Pointer(unsafe.SliceData(value))), uintptr(len(value)))
	return check(r)
}

// Bytes is get_value: the data, of whatever kind it is.
func (k Key) Bytes(name string) ([]byte, error) {
	_, data, err := k.value(name)
	return data, err
}

// Uint32 is get_u32.
func (k Key) Uint32(name string) (uint32, error) {
	kind, data, err := k.value(name)
	if err != nil {
		return 0, err
	}
	switch {
	case kind == typeUint32 && len(data) == 4:
		return binary.LittleEndian.Uint32(data), nil
	case kind == typeUint64 && len(data) == 8:
		if n := binary.LittleEndian.Uint64(data); n <= math.MaxUint32 {
			return uint32(n), nil
		}
	}
	return 0, Error(invalidData)
}

// String is get_string.
func (k Key) String(name string) (string, error) {
	kind, data, err := k.value(name)
	if err != nil {
		return "", err
	}
	if kind != typeString && kind != typeExpandString {
		return "", Error(invalidData)
	}
	text := make([]uint16, len(data)/2)
	for i := range text {
		text[i] = uint16(data[2*i]) | uint16(data[2*i+1])<<8
	}
	for len(text) > 0 && text[len(text)-1] == 0 {
		text = text[:len(text)-1]
	}
	return string(utf16.Decode(text)), nil
}

func (k Key) value(name string) (kind uint32, data []byte, err error) {
	p := wide(name)
	query := func(buffer *byte, size *uint32) error {
		r, _, _ := win32.ProcRegQueryValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(&p[0])), 0, uintptr(unsafe.Pointer(&kind)),
			uintptr(unsafe.Pointer(buffer)), uintptr(unsafe.Pointer(size)))
		return check(r)
	}
	var size uint32
	if err := query(nil, &size); err != nil {
		return 0, nil, err
	}
	data = make([]byte, size)
	err = query(unsafe.SliceData(data), &size)
	return kind, data[:min(int(size), len(data))], err
}
