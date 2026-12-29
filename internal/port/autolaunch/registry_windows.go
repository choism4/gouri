package autolaunch

import (
	"errors"
	"fmt"
	"syscall"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/windowsregistry"
)

type native struct{ perUser bool }

func nativeRegistry(v Version) registry { return native{perUser: v.is05()} }

// failure is an error of the registry as std::io::Error has it: with the number of an HRESULT.
type failure struct{ cause windowsregistry.Error }

func (f failure) Error() string {
	return fmt.Sprintf("%s (os error %d)", f.cause.Error(), f.cause.HRESULT())
}

func (f failure) Is(target error) bool {
	return target == errNotFound && f.cause.Is(syscall.ERROR_FILE_NOT_FOUND) || target == errAccessDenied && f.cause.Is(syscall.ERROR_ACCESS_DENIED)
}

func ioFailure(err error) error {
	if e := windowsregistry.Error(0); errors.As(err, &e) {
		return failure{e}
	}
	return err
}

// with runs f with the key open.
func (n native) with(r root, path string, access uint32, f func(windowsregistry.Key) error) error {
	parent := windowsregistry.LocalMachine
	if r == currentUser {
		parent = windowsregistry.CurrentUser
	}
	key, err := windowsregistry.Key(0), error(nil)
	// winreg (0.5) opens existing keys with KEY_SET_VALUE. Newer
	// versions use windows-registry and create the Run key as needed.
	if n.perUser && access != windowsregistry.Read {
		access = syscall.KEY_SET_VALUE
	}
	if access == 0 {
		key, err = parent.Create(path)
	} else {
		key, err = parent.Open(path, access)
	}
	if err != nil {
		if n.perUser {
			if path == taskManagerKey && access == syscall.KEY_SET_VALUE {
				return nil // optional key could not be opened
			}
			return winregError(err)
		}
		return ioFailure(err)
	}
	defer key.Close()
	err = f(key)
	if n.perUser {
		// The older plugin propagated failure to open Run, but treated
		// a missing or non-string value as a disabled entry.
		if path == runKey && access == windowsregistry.Read && err != nil {
			return errNotFound
		}
		return winregError(err)
	}
	return ioFailure(err)
}

// winreg returns the system error code directly, without the HRESULT prefix.
func winregError(err error) error {
	if e := windowsregistry.Error(0); errors.As(err, &e) {
		return rustio.Error(syscall.Errno(e))
	}
	return err
}

func (n native) setString(r root, key, name, value string) error {
	return n.with(r, key, 0, func(k windowsregistry.Key) error { return k.SetString(name, value) })
}

func (n native) setBytes(r root, key, name, value string) error {
	return n.with(r, key, windowsregistry.Write, func(k windowsregistry.Key) error { return k.SetBytes(name, []byte(value)) })
}

func (n native) remove(r root, key, name string) error {
	return n.with(r, key, windowsregistry.Write, func(k windowsregistry.Key) error { return k.RemoveValue(name) })
}

func (n native) hasString(r root, key, name string) error {
	return n.with(r, key, windowsregistry.Read, func(k windowsregistry.Key) error { _, err := k.String(name); return err })
}

func (n native) bytes(r root, key, name string) (value string, err error) {
	err = n.with(r, key, windowsregistry.Read, func(k windowsregistry.Key) error {
		data, err := k.Bytes(name)
		value = string(data)
		return err
	})
	return value, err
}
