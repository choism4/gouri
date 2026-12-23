// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/system_profile.rs.
// All external command execution goes through util.Runner.

package systemprofile

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var developerToolsVersionRe = regexp.MustCompile(`\bVersion: (?P<major>\d+)\.(?P<minor>\d+)\b`)

// ErrorKind tags Error.
type ErrorKind int

const (
	ErrSystemProfilerFailed ErrorKind = iota
	ErrXcodeNotInstalled
	ErrMajorVersionInvalid
	ErrMinorVersionInvalid
)

// Error mirrors cargo_mobile2::apple::system_profile::Error.
type Error struct {
	Kind  ErrorKind
	Raw   string
	Cause error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrSystemProfilerFailed:
		return e.Cause.Error()
	case ErrXcodeNotInstalled:
		return "Xcode doesn't appear to be installed."
	case ErrMajorVersionInvalid:
		return fmt.Sprintf("The major version %q wasn't a valid number: %v", e.Raw, e.Cause)
	case ErrMinorVersionInvalid:
		return fmt.Sprintf("The minor version %q wasn't a valid number: %v", e.Raw, e.Cause)
	default:
		return "system_profiler error"
	}
}

func (e *Error) Unwrap() error { return e.Cause }

// DeveloperTools mirrors cargo_mobile2::apple::system_profile::DeveloperTools.
type DeveloperTools struct {
	Major uint32
	Minor uint32
}

// ParseDeveloperTools parses the stdout of `system_profiler SPDeveloperToolsDataType`.
func ParseDeveloperTools(commandString, output string) (DeveloperTools, error) {
	if output == "" {
		return DeveloperTools{}, &Error{Kind: ErrXcodeNotInstalled}
	}
	caps := developerToolsVersionRe.FindStringSubmatch(output)
	if caps == nil {
		return DeveloperTools{}, &Error{
			Kind: ErrSystemProfilerFailed,
			Cause: &util.RunAndSearchError{
				Command: commandString,
				Output:  output,
			},
		}
	}
	majorRaw := caps[developerToolsVersionRe.SubexpIndex("major")]
	major, err := strconv.ParseUint(majorRaw, 10, 32)
	if err != nil {
		return DeveloperTools{}, &Error{Kind: ErrMajorVersionInvalid, Raw: majorRaw, Cause: err}
	}
	minorRaw := caps[developerToolsVersionRe.SubexpIndex("minor")]
	minor, err := strconv.ParseUint(minorRaw, 10, 32)
	if err != nil {
		return DeveloperTools{}, &Error{Kind: ErrMinorVersionInvalid, Raw: minorRaw, Cause: err}
	}
	return DeveloperTools{Major: uint32(major), Minor: uint32(minor)}, nil
}

// NewDeveloperTools mirrors DeveloperTools::new using runner.
func NewDeveloperTools(runner util.Runner) (DeveloperTools, error) {
	cmd := util.Cmd(util.AddEnv(nil), "system_profiler", "SPDeveloperToolsDataType")
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return DeveloperTools{}, &Error{
			Kind: ErrSystemProfilerFailed,
			Cause: &util.RunAndSearchError{
				Command: cmdStr,
				Err:     err,
			},
		}
	}
	// Match duct::Expression::read: require valid UTF-8 and strip all trailing CR/LF.
	if !utf8.Valid(out.Stdout) {
		return DeveloperTools{}, &Error{
			Kind: ErrSystemProfilerFailed,
			Cause: &util.RunAndSearchError{
				Command: cmdStr,
				Err:     fmt.Errorf("stream did not contain valid UTF-8"),
			},
		}
	}
	text := strings.TrimRight(string(out.Stdout), "\r\n")
	return ParseDeveloperTools(cmdStr, text)
}

// AtLeast reports whether dt version >= (major, minor).
func (dt DeveloperTools) AtLeast(major, minor uint32) bool {
	if dt.Major != major {
		return dt.Major > major
	}
	return dt.Minor >= minor
}
