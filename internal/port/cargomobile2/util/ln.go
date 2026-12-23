// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/ln.rs.
// Invokes `ln` through util.Runner (never os/exec directly or shell quoting).

package util

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

// LinkType mirrors cargo_mobile2::util::ln::LinkType.
type LinkType int

const (
	LinkHard LinkType = iota
	LinkSymbolic
)

func (t LinkType) String() string {
	if t == LinkHard {
		return "hard"
	}
	return "symbolic"
}

// Clobber mirrors cargo_mobile2::util::ln::Clobber.
type Clobber int

const (
	ClobberNever Clobber = iota
	ClobberFileOnly
	ClobberFileOrDirectory
)

func (c Clobber) String() string {
	switch c {
	case ClobberFileOnly:
		return "file clobbering enabled"
	case ClobberFileOrDirectory:
		return "file and directory clobbering enabled"
	default:
		return "clobbering disabled"
	}
}

// TargetStyle mirrors cargo_mobile2::util::ln::TargetStyle.
type TargetStyle int

const (
	TargetFile TargetStyle = iota
	TargetDirectory
)

func (s TargetStyle) String() string {
	if s == TargetDirectory {
		return "directory"
	}
	return "file"
}

// ErrMissingFileName mirrors ErrorCause::MissingFileName.
var ErrMissingFileName = errors.New("Neither the source nor target contained a file name.")

// ErrSymlinkNotAllowed mirrors ErrorCause::SymlinkNotAllowed.
var ErrSymlinkNotAllowed = errors.New(`
Creation symbolic link is not allowed for this system.

For Windows 10 or newer:
You should use developer mode.
See https://docs.microsoft.com/en-us/windows/apps/get-started/enable-your-device-for-development

For Window 8.1 or older:
You need ` + "`SeCreateSymbolicLinkPrivilege`" + ` security policy.
See https://docs.microsoft.com/en-us/windows/security/threat-protection/security-policy-settings/create-symbolic-links`)

// LinkErrorCauseKind tags LinkError cause.
type LinkErrorCauseKind int

const (
	LinkCauseMissingFileName LinkErrorCauseKind = iota
	LinkCauseCommandFailed
	LinkCauseIOError
	LinkCauseSymlinkNotAllowed
)

// LinkError mirrors cargo_mobile2::util::ln::Error.
type LinkError struct {
	LinkType    LinkType
	Force       Clobber
	Source      string
	Target      string
	TargetStyle TargetStyle
	Kind        LinkErrorCauseKind
	Cause       error
}

func (e *LinkError) Error() string {
	var cause string
	switch e.Kind {
	case LinkCauseMissingFileName:
		cause = ErrMissingFileName.Error()
	case LinkCauseCommandFailed:
		cause = fmt.Sprintf("`ln` command failed: %v", e.Cause)
	case LinkCauseIOError:
		cause = fmt.Sprintf("IO error: %v", e.Cause)
	case LinkCauseSymlinkNotAllowed:
		cause = ErrSymlinkNotAllowed.Error()
	}
	return fmt.Sprintf("Failed to create a %s link from %q to %s %q (%s): %s",
		e.LinkType, e.Source, e.TargetStyle, e.Target, e.Force, cause)
}

func (e *LinkError) Unwrap() error { return e.Cause }

// LinkCall mirrors cargo_mobile2::util::ln::Call.
type LinkCall struct {
	LinkType       LinkType
	Force          Clobber
	Source         string
	Target         string
	TargetOverride string
	TargetStyle    TargetStyle
}

// NewLinkCall mirrors Call::new using Rust Path::file_name() rules.
func NewLinkCall(linkType LinkType, force Clobber, source, target string, targetStyle TargetStyle) (*LinkCall, error) {
	return NewLinkCallForOS(linkType, force, source, target, targetStyle, runtime.GOOS)
}

// NewLinkCallForOS mirrors Call::new for an explicit GOOS.
func NewLinkCallForOS(linkType LinkType, force Clobber, source, target string, targetStyle TargetStyle, goos string) (*LinkCall, error) {
	targetOverride := target
	if targetStyle == TargetDirectory {
		name, ok := RustFileNameForOS(source, goos)
		if !ok {
			return nil, &LinkError{
				LinkType:    linkType,
				Force:       force,
				Source:      source,
				Target:      target,
				TargetStyle: targetStyle,
				Kind:        LinkCauseMissingFileName,
				Cause:       ErrMissingFileName,
			}
		}
		targetOverride = PrefixPathForOS(target, name, goos)
	}
	return &LinkCall{
		LinkType:       linkType,
		Force:          force,
		Source:         source,
		Target:         target,
		TargetOverride: targetOverride,
		TargetStyle:    targetStyle,
	}, nil
}

// Exec mirrors Call::exec using runner (passes argv directly, no shell quoting).
// Safety note: when Force is ClobberFileOrDirectory and TargetOverride is a
// directory, removes TargetOverride (matching src/os/windows/ln.rs) rather than
// the parent Target directory.
func (c *LinkCall) Exec(runner Runner) error {
	args := []string{"-n"}
	if c.LinkType == LinkSymbolic {
		args = append(args, "-s")
	}
	switch c.Force {
	case ClobberFileOnly:
		args = append(args, "-f")
	case ClobberFileOrDirectory:
		if info, err := os.Stat(c.TargetOverride); err == nil && info.IsDir() {
			if err := os.RemoveAll(c.TargetOverride); err != nil {
				return c.makeError(LinkCauseIOError, err)
			}
		}
		args = append(args, "-f")
	}
	args = append(args, c.Source, c.TargetOverride)
	if _, err := RunCommand(runner, Command{Program: "ln", Args: args, InheritStdio: true}); err != nil {
		return c.makeError(LinkCauseCommandFailed, err)
	}
	return nil
}

func (c *LinkCall) makeError(kind LinkErrorCauseKind, err error) *LinkError {
	return &LinkError{
		LinkType:    c.LinkType,
		Force:       c.Force,
		Source:      c.Source,
		Target:      c.Target,
		TargetStyle: c.TargetStyle,
		Kind:        kind,
		Cause:       err,
	}
}

// ForceSymlink mirrors cargo_mobile2::util::ln::force_symlink (Unix `ln` via
// Runner; Windows native os.Symlink without cgo).
func ForceSymlink(runner Runner, source, target string, targetStyle TargetStyle) error {
	return ForceSymlinkForOS(runner, source, target, targetStyle, runtime.GOOS)
}

// ForceSymlinkForOS mirrors force_symlink for an explicit GOOS.
func ForceSymlinkForOS(runner Runner, source, target string, targetStyle TargetStyle, goos string) error {
	if goos == "windows" {
		return forceSymlinkNative(source, target, targetStyle, goos)
	}
	call, err := NewLinkCallForOS(LinkSymbolic, ClobberFileOrDirectory, source, target, targetStyle, goos)
	if err != nil {
		return err
	}
	return call.Exec(runner)
}

// forceSymlinkNative mirrors src/os/windows/ln.rs::force_symlink using pure Go
// os.Symlink / os.Remove / os.RemoveAll (no cgo).
func forceSymlinkNative(source, target string, targetStyle TargetStyle, goos string) error {
	makeErr := func(kind LinkErrorCauseKind, cause error) *LinkError {
		return &LinkError{
			LinkType:    LinkSymbolic,
			Force:       ClobberFileOnly,
			Source:      source,
			Target:      target,
			TargetStyle: targetStyle,
			Kind:        kind,
			Cause:       cause,
		}
	}
	dest := target
	if targetStyle == TargetDirectory {
		name, ok := RustFileNameForOS(source, goos)
		if !ok {
			return makeErr(LinkCauseMissingFileName, ErrMissingFileName)
		}
		dest = PrefixPathForOS(target, name, goos)
	}
	if fi, err := os.Lstat(dest); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			if err := os.Remove(dest); err != nil {
				return makeErr(LinkCauseIOError, err)
			}
		} else {
			if err := os.RemoveAll(dest); err != nil {
				return makeErr(LinkCauseIOError, err)
			}
		}
	}
	if err := os.Symlink(source, dest); err != nil {
		return makeErr(LinkCauseIOError, err)
	}
	return nil
}

// ForceSymlinkRelative mirrors cargo_mobile2::util::ln::force_symlink_relative.
func ForceSymlinkRelative(runner Runner, absSource, absTarget string, targetStyle TargetStyle) error {
	return ForceSymlinkRelativeForOS(runner, absSource, absTarget, targetStyle, runtime.GOOS)
}

// ForceSymlinkRelativeForOS mirrors force_symlink_relative for an explicit GOOS
// using Rust Path::file_name() semantics.
func ForceSymlinkRelativeForOS(runner Runner, absSource, absTarget string, targetStyle TargetStyle, goos string) error {
	relSource := RelativizePathForOS(absSource, absTarget, goos)
	if _, ok := RustFileNameForOS(relSource, goos); targetStyle == TargetDirectory && !ok {
		if srcName, srcOK := RustFileNameForOS(absSource, goos); srcOK {
			return ForceSymlinkForOS(runner, relSource, PrefixPathForOS(absTarget, srcName, goos), TargetFile, goos)
		}
		return &LinkError{
			LinkType:    LinkSymbolic,
			Force:       ClobberFileOrDirectory,
			Source:      relSource,
			Target:      absTarget,
			TargetStyle: targetStyle,
			Kind:        LinkCauseMissingFileName,
			Cause:       ErrMissingFileName,
		}
	}
	return ForceSymlinkForOS(runner, relSource, absTarget, targetStyle, goos)
}
