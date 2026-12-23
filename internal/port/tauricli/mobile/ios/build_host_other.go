//go:build !darwin && !linux

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"context"
	"errors"
	"os"

	u "github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Only fake tools can run on hosts without the Apple toolchain.
func runHost(context.Context, u.Command) (u.CommandOutput, error) {
	return u.CommandOutput{}, errors.New("iOS tools require a macOS host")
}
func lockBuild(name string) (*os.File, error) {
	return os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
}
func unlockBuild(f *os.File) error { return errors.Join(f.Close(), os.Remove(f.Name())) }
