// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/source_props.rs.

package android

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// revisionRegex mirrors the regex in Revision::from_str.
var revisionRegex = regexp.MustCompile(`(?P<version>(?P<major>[0-9]+)\.(?P<minor>[0-9]+)\.(?P<patch>[0-9]+)(-beta(?P<beta>[0-9]+))?)`)

// RevisionErrorKind tags RevisionError.
type RevisionErrorKind int

const (
	RevisionErrSearchFailed RevisionErrorKind = iota
	RevisionErrTripleInvalid
	RevisionErrBetaInvalid
)

// RevisionError mirrors cargo_mobile2::android::source_props::RevisionError.
type RevisionError struct {
	Kind     RevisionErrorKind
	Revision string
	Err      error
}

func (e *RevisionError) Error() string {
	switch e.Kind {
	case RevisionErrSearchFailed:
		return fmt.Sprintf("Failed to match regex in string %q", e.Revision)
	case RevisionErrTripleInvalid:
		return e.Err.Error()
	default:
		return fmt.Sprintf("Failed to parse beta version from %q: %v", e.Revision, e.Err)
	}
}

func (e *RevisionError) Unwrap() error { return e.Err }

// Revision mirrors cargo_mobile2::android::source_props::Revision.
type Revision struct {
	Triple util.VersionTriple
	Beta   *uint32
}

// String mirrors Display for Revision.
func (r Revision) String() string {
	if r.Beta != nil {
		return fmt.Sprintf("%s-beta%d", r.Triple.String(), *r.Beta)
	}
	return r.Triple.String()
}

// ParseRevision mirrors Revision::from_str.
func ParseRevision(revision string) (Revision, error) {
	caps := revisionRegex.FindStringSubmatch(revision)
	if caps == nil {
		return Revision{}, &RevisionError{
			Kind:     RevisionErrSearchFailed,
			Revision: revision,
		}
	}
	versionStr, err := util.GetStringForGroup(revisionRegex, caps, "version", revision)
	if err != nil {
		return Revision{}, &RevisionError{Kind: RevisionErrTripleInvalid, Err: err}
	}
	triple, err := util.ParseVersionTriple(versionStr)
	if err != nil {
		// Upstream VersionTriple::from_caps parses major/minor/patch directly.
		majorStr, _ := util.GetStringForGroup(revisionRegex, caps, "major", revision)
		minorStr, _ := util.GetStringForGroup(revisionRegex, caps, "minor", revision)
		patchStr, _ := util.GetStringForGroup(revisionRegex, caps, "patch", revision)
		triple, err = parseTripleFromParts(versionStr, majorStr, minorStr, patchStr)
		if err != nil {
			return Revision{}, &RevisionError{Kind: RevisionErrTripleInvalid, Err: err}
		}
	}
	var betaPtr *uint32
	betaIdx := revisionRegex.SubexpIndex("beta")
	if betaIdx >= 0 && betaIdx < len(caps) && caps[betaIdx] != "" {
		n, err := strconv.ParseUint(caps[betaIdx], 10, 32)
		if err != nil {
			return Revision{}, &RevisionError{
				Kind:     RevisionErrBetaInvalid,
				Revision: versionStr,
				Err:      err,
			}
		}
		b := uint32(n)
		betaPtr = &b
	}
	return Revision{Triple: triple, Beta: betaPtr}, nil
}

func parseTripleFromParts(versionStr, majorStr, minorStr, patchStr string) (util.VersionTriple, error) {
	maj, err := strconv.ParseUint(majorStr, 10, 32)
	if err != nil {
		return util.VersionTriple{}, &util.VersionTripleError{Version: versionStr, Part: "major", Err: err}
	}
	min, err := strconv.ParseUint(minorStr, 10, 32)
	if err != nil {
		return util.VersionTriple{}, &util.VersionTripleError{Version: versionStr, Part: "minor", Err: err}
	}
	pat, err := strconv.ParseUint(patchStr, 10, 32)
	if err != nil {
		return util.VersionTriple{}, &util.VersionTripleError{Version: versionStr, Part: "patch", Err: err}
	}
	return util.VersionTriple{Major: uint32(maj), Minor: uint32(min), Patch: uint32(pat)}, nil
}

// PkgErrorKind tags PkgError.
type PkgErrorKind int

const (
	PkgErrRevisionMissing PkgErrorKind = iota
	PkgErrRevisionInvalid
)

// PkgError mirrors cargo_mobile2::android::source_props::PkgError.
type PkgError struct {
	Kind PkgErrorKind
	Err  error
}

func (e *PkgError) Error() string {
	if e.Kind == PkgErrRevisionMissing {
		return "`Pkg.Revision` missing."
	}
	return fmt.Sprintf("Failed to parse `Pkg.Revision`: %v", e.Err)
}

func (e *PkgError) Unwrap() error { return e.Err }

// Pkg mirrors cargo_mobile2::android::source_props::Pkg.
type Pkg struct {
	Revision Revision
}

func pkgFromProps(props map[string]string) (Pkg, error) {
	revStr, ok := props["Pkg.Revision"]
	if !ok {
		return Pkg{}, &PkgError{Kind: PkgErrRevisionMissing}
	}
	rev, err := ParseRevision(revStr)
	if err != nil {
		return Pkg{}, &PkgError{Kind: PkgErrRevisionInvalid, Err: err}
	}
	return Pkg{Revision: rev}, nil
}

// SourcePropsErrorKind tags SourcePropsError.
type SourcePropsErrorKind int

const (
	SourcePropsErrOpenFailed SourcePropsErrorKind = iota
	SourcePropsErrParseFailed
	SourcePropsErrPkgInvalid
)

// SourcePropsError mirrors cargo_mobile2::android::source_props::Error.
type SourcePropsError struct {
	Kind SourcePropsErrorKind
	Path string
	Err  error
}

func (e *SourcePropsError) Error() string {
	switch e.Kind {
	case SourcePropsErrOpenFailed:
		return fmt.Sprintf("Failed to open %q: %v", e.Path, e.Err)
	case SourcePropsErrParseFailed:
		return fmt.Sprintf("Failed to parse %q: %v", e.Path, e.Err)
	default:
		return fmt.Sprintf("Failed to parse `Pkg` in %q: %v", e.Path, e.Err)
	}
}

func (e *SourcePropsError) Unwrap() error { return e.Err }

// SourceProps mirrors cargo_mobile2::android::source_props::SourceProps.
type SourceProps struct {
	Pkg Pkg
}

// SourcePropsFromPath mirrors SourceProps::from_path.
func SourcePropsFromPath(path string) (SourceProps, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SourceProps{}, &SourcePropsError{Kind: SourcePropsErrOpenFailed, Path: path, Err: err}
	}
	props, err := parseJavaProperties(string(data))
	if err != nil {
		return SourceProps{}, &SourcePropsError{Kind: SourcePropsErrParseFailed, Path: path, Err: err}
	}
	pkg, err := pkgFromProps(props)
	if err != nil {
		return SourceProps{}, &SourcePropsError{Kind: SourcePropsErrPkgInvalid, Path: path, Err: err}
	}
	return SourceProps{Pkg: pkg}, nil
}

// parseJavaProperties parses Java .properties files (key=value, key:value,
// key value, '#'/'!' comments, backslash escapes, and line continuations).
func parseJavaProperties(content string) (map[string]string, error) {
	props := make(map[string]string)
	content = strings.TrimPrefix(content, "\ufeff")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	rawLines := strings.Split(content, "\n")
	var logical []string
	var buf strings.Builder
	continuing := false
	for _, raw := range rawLines {
		line := strings.TrimSuffix(raw, "\r")
		if continuing {
			line = strings.TrimLeft(line, " \t\f")
		} else {
			trimmed := strings.TrimLeft(line, " \t\f")
			if trimmed == "" || trimmed[0] == '#' || trimmed[0] == '!' {
				continue
			}
			line = trimmed
		}
		// Count trailing backslashes to see if the line continues.
		bs := 0
		for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
			bs++
		}
		if bs%2 == 1 {
			buf.WriteString(line[:len(line)-1])
			continuing = true
			continue
		}
		buf.WriteString(line)
		logical = append(logical, buf.String())
		buf.Reset()
		continuing = false
	}
	if continuing {
		logical = append(logical, buf.String())
	}

	for _, line := range logical {
		if line == "" {
			continue
		}
		var keyBuf strings.Builder
		i := 0
		for i < len(line) {
			c := line[i]
			if c == '\\' {
				if i+1 >= len(line) {
					return nil, fmt.Errorf("dangling backslash escape")
				}
				u, next, err := unescapePropChar(line, i)
				if err != nil {
					return nil, err
				}
				keyBuf.WriteString(u)
				i = next
				continue
			}
			if c == '=' || c == ':' || c == ' ' || c == '\t' || c == '\f' {
				break
			}
			keyBuf.WriteByte(c)
			i++
		}
		for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == '\f') {
			i++
		}
		if i < len(line) && (line[i] == '=' || line[i] == ':') {
			i++
			for i < len(line) && (line[i] == ' ' || line[i] == '\t' || line[i] == '\f') {
				i++
			}
		}
		var valBuf strings.Builder
		for i < len(line) {
			c := line[i]
			if c == '\\' {
				if i+1 >= len(line) {
					return nil, fmt.Errorf("dangling backslash escape")
				}
				u, next, err := unescapePropChar(line, i)
				if err != nil {
					return nil, err
				}
				valBuf.WriteString(u)
				i = next
				continue
			}
			valBuf.WriteByte(c)
			i++
		}
		props[keyBuf.String()] = valBuf.String()
	}
	return props, nil
}

func unescapePropChar(s string, i int) (string, int, error) {
	if i+1 >= len(s) {
		return "", i + 1, fmt.Errorf("incomplete escape sequence")
	}
	switch s[i+1] {
	case 't':
		return "\t", i + 2, nil
	case 'r':
		return "\r", i + 2, nil
	case 'n':
		return "\n", i + 2, nil
	case 'f':
		return "\f", i + 2, nil
	case 'u':
		if i+6 > len(s) {
			return "", i + 6, fmt.Errorf("malformed \\uXXXX escape")
		}
		code, err := strconv.ParseUint(s[i+2:i+6], 16, 16)
		if err != nil {
			return "", i + 6, fmt.Errorf("malformed \\uXXXX escape: %w", err)
		}
		r := rune(code)
		if utf16.IsSurrogate(r) {
			if r >= 0xDC00 {
				return "", i + 6, fmt.Errorf("unexpected low surrogate \\u%04x", code)
			}
			if i+12 > len(s) || s[i+6] != '\\' || s[i+7] != 'u' {
				return "", i + 6, fmt.Errorf("unpaired high surrogate \\u%04x", code)
			}
			low, err := strconv.ParseUint(s[i+8:i+12], 16, 16)
			if err != nil || rune(low) < 0xDC00 || rune(low) > 0xDFFF {
				return "", i + 12, fmt.Errorf("invalid low surrogate after \\u%04x", code)
			}
			return string(utf16.DecodeRune(r, rune(low))), i + 12, nil
		}
		return string(r), i + 6, nil
	default:
		return string(s[i+1]), i + 2, nil
	}
}
