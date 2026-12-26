package autolaunch

import (
	"errors"
	"fmt"
	"syscall"

	"github.com/choism4/gouri/internal/port/windowsregistry"
)

type native struct{}

func nativeRegistry() registry { return native{} }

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
func with(r root, path string, access uint32, f func(windowsregistry.Key) error) error {
	parent := windowsregistry.LocalMachine
	if r == currentUser {
		parent = windowsregistry.CurrentUser
	}
	key, err := windowsregistry.Key(0), error(nil)
	if access == 0 {
		key, err = parent.Create(path)
	} else {
		key, err = parent.Open(path, access)
	}
	if err != nil {
		return ioFailure(err)
	}
	defer key.Close()
	return ioFailure(f(key))
}

func (native) setString(r root, key, name, value string) error {
	return with(r, key, 0, func(k windowsregistry.Key) error { return k.SetString(name, value) })
}

func (native) setBytes(r root, key, name, value string) error {
	return with(r, key, windowsregistry.Write, func(k windowsregistry.Key) error { return k.SetBytes(name, []byte(value)) })
}

func (native) remove(r root, key, name string) error {
	return with(r, key, windowsregistry.Write, func(k windowsregistry.Key) error { return k.RemoveValue(name) })
}

func (native) hasString(r root, key, name string) error {
	return with(r, key, windowsregistry.Read, func(k windowsregistry.Key) error { _, err := k.String(name); return err })
}

func (native) bytes(r root, key, name string) (value string, err error) {
	err = with(r, key, windowsregistry.Read, func(k windowsregistry.Key) error {
		data, err := k.Bytes(name)
		value = string(data)
		return err
	})
	return value, err
}
