package autolaunch

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	regCreateKeyEx = win32.Advapi32DLL.NewProc("RegCreateKeyExW")
	regSetValueEx  = win32.Advapi32DLL.NewProc("RegSetValueExW")
	regDeleteValue = win32.Advapi32DLL.NewProc("RegDeleteValueW")
)

const (
	keyRead  = 0x20019
	keyWrite = 0x20006
	regSZ    = 1
	expandSZ = 2
	binary   = 3
)

type native struct{}

func nativeRegistry() registry { return native{} }

// code is a result of the registry. The text has the number of an HRESULT, as io::Error of Rust has after windows_result.
type code syscall.Errno

func (c code) Error() string {
	return fmt.Sprintf("%s (os error %d)", rustio.Text(syscall.Errno(c)), int32(uint32(c)|0x80070000))
}

func (c code) Is(target error) bool {
	return target == errNotFound && syscall.Errno(c) == syscall.ERROR_FILE_NOT_FOUND ||
		target == errAccessDenied && syscall.Errno(c) == syscall.ERROR_ACCESS_DENIED
}

func result(r uintptr) error {
	if r == 0 {
		return nil
	}
	return code(r)
}

func utf16(s string) (*uint16, error) {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return nil, errors.New("a name in the registry cannot contain NUL")
	}
	return p, nil
}

// with opens the key and runs f with it and the name of the value.
func with(r root, key, value string, access uintptr, create bool, f func(syscall.Handle, *uint16) error) error {
	path, err := utf16(key)
	if err != nil {
		return err
	}
	name, err := utf16(value)
	if err != nil {
		return err
	}
	parent := uintptr(syscall.HKEY_LOCAL_MACHINE)
	if r == currentUser {
		parent = syscall.HKEY_CURRENT_USER
	}
	var h syscall.Handle
	if create {
		r, _, _ := regCreateKeyEx.Call(parent, uintptr(unsafe.Pointer(path)), 0, 0, 0, access, 0, uintptr(unsafe.Pointer(&h)), 0)
		err = result(r)
	} else {
		r, _, _ := win32.ProcRegOpenKeyExW.Call(parent, uintptr(unsafe.Pointer(path)), 0, access, uintptr(unsafe.Pointer(&h)))
		err = result(r)
	}
	if err != nil {
		return err
	}
	defer func() { _ = syscall.RegCloseKey(h) }()
	return f(h, name)
}

func set(h syscall.Handle, name *uint16, kind uintptr, data unsafe.Pointer, size int) error {
	r, _, _ := regSetValueEx.Call(uintptr(h), uintptr(unsafe.Pointer(name)), 0, kind, uintptr(data), uintptr(size))
	return result(r)
}

func (native) setString(r root, key, name, value string) error {
	text, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	return with(r, key, name, keyRead|keyWrite, true, func(h syscall.Handle, name *uint16) error {
		return set(h, name, regSZ, unsafe.Pointer(&text[0]), 2*len(text))
	})
}

func (native) setBytes(r root, key, name, value string) error {
	data := []byte(value)
	return with(r, key, name, keyWrite, false, func(h syscall.Handle, name *uint16) error {
		return set(h, name, binary, unsafe.Pointer(&data[0]), len(data))
	})
}

func (native) remove(r root, key, name string) error {
	return with(r, key, name, keyWrite, false, func(h syscall.Handle, name *uint16) error {
		r, _, _ := regDeleteValue.Call(uintptr(h), uintptr(unsafe.Pointer(name)))
		return result(r)
	})
}

func (native) get(r root, key, name string) (kind uint32, data []byte, err error) {
	err = with(r, key, name, keyRead, false, func(h syscall.Handle, name *uint16) error {
		var size uint32
		if err := query(h, name, &kind, nil, &size); err != nil || size == 0 {
			return err
		}
		data = make([]byte, size)
		err := query(h, name, &kind, &data[0], &size)
		data = data[:min(int(size), len(data))]
		return err
	})
	return kind, data, err
}

func query(h syscall.Handle, name *uint16, kind *uint32, data *byte, size *uint32) error {
	err := syscall.RegQueryValueEx(h, name, nil, kind, data, size)
	if errno, ok := err.(syscall.Errno); ok {
		return result(uintptr(errno))
	}
	return err
}

func (n native) hasString(r root, key, name string) error {
	kind, _, err := n.get(r, key, name)
	if err == nil && kind != regSZ && kind != expandSZ {
		const invalidData = 13
		return code(invalidData)
	}
	return err
}

func (n native) bytes(r root, key, name string) (string, error) {
	_, data, err := n.get(r, key, name)
	return string(data), err
}
