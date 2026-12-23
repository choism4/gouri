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
	"path/filepath"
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

// NewLinkCall mirrors Call::new.
func NewLinkCall(linkType LinkType, force Clobber, source, target string, targetStyle TargetStyle) (*LinkCall, error) {
	targetOverride := target
	if targetStyle == TargetDirectory {
		base := filepath.Base(source)
		if source == "" || base == "." || base == string(filepath.Separator) {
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
		targetOverride = filepath.Join(target, base)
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
			if err := os.RemoveAll(c.Target); err != nil {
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

// ForceSymlink mirrors cargo_mobile2::util::ln::force_symlink.
func ForceSymlink(runner Runner, source, target string, targetStyle TargetStyle) error {
	call, err := NewLinkCall(LinkSymbolic, ClobberFileOrDirectory, source, target, targetStyle)
	if err != nil {
		return err
	}
	return call.Exec(runner)
}

// ForceSymlinkRelative mirrors cargo_mobile2::util::ln::force_symlink_relative.
func ForceSymlinkRelative(runner Runner, absSource, absTarget string, targetStyle TargetStyle) error {
	relSource := RelativizePath(absSource, absTarget)
	base := filepath.Base(relSource)
	if targetStyle == TargetDirectory && (relSource == "" || base == "." || base == string(filepath.Separator)) {
		srcBase := filepath.Base(absSource)
		if absSource != "" && srcBase != "." && srcBase != string(filepath.Separator) {
			return ForceSymlink(runner, relSource, filepath.Join(absTarget, srcBase), TargetFile)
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
	return ForceSymlink(runner, relSource, absTarget, targetStyle)
}
