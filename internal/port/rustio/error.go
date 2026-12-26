// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package rustio gives errors of the system the text that std::io::Error has, because pages see it.
package rustio

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"syscall"
)

type osError struct{ syscall.Errno }

func (e osError) Unwrap() error { return e.Errno }
func (e osError) Error() string { return fmt.Sprintf("%s (os error %d)", text(e.Errno), uint(e.Errno)) }

// Text is what the system says about e, without its number.
func Text(e syscall.Errno) string { return text(e) }

// IsReset says that the kind of err is ConnectionReset.
func IsReset(err error) bool { return errors.Is(err, connectionReset) }

// ErrNUL is the error for a path with a NUL.
var ErrNUL = errors.New(nulText)

// Error returns err without the operation and the path that package os adds.
func Error(err error) error {
	if err == nil {
		return nil
	}
	if errno := syscall.Errno(0); errors.As(err, &errno) {
		return osError{errno}
	}
	if errors.Is(err, exec.ErrNotFound) { // Rust asks the system for the program
		return osError{syscall.ENOENT}
	}
	if d := (*net.DNSError)(nil); errors.As(err, &d) {
		return lookupError(d.IsNotFound)
	}
	var p *fs.PathError
	if errors.As(err, &p) {
		return p.Err
	}
	var l *os.LinkError
	if errors.As(err, &l) {
		return l.Err
	}
	return err
}
