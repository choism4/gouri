// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/mod.rs (pure helpers and types
// used by config, identifier, name, lib_name, and template rendering).
// Not translated: rustup_add, host_target_triple, RustVersion::check,
// run_and_search, command_present, open_in_editor, installed_commit_msg,
// with_working_dir, gradlew (subprocess/host tools; C2-C7).

package util

import (
	"fmt"
	"strconv"
	"strings"
)

// ListDisplay mirrors cargo_mobile2::util::list_display.
func ListDisplay(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	case 2:
		return list[0] + " and " + list[1]
	default:
		var b strings.Builder
		for i, item := range list {
			if i+1 == len(list) {
				b.WriteString("and ")
				b.WriteString(item)
			} else {
				b.WriteString(item)
				b.WriteString(", ")
			}
		}
		return b.String()
	}
}

// ReverseDomain mirrors cargo_mobile2::util::reverse_domain.
func ReverseDomain(domain string) string {
	parts := strings.Split(domain, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

// VersionTripleError mirrors cargo_mobile2::util::VersionTripleError.
type VersionTripleError struct {
	Version string
	Part    string
	Err     error
}

func (e *VersionTripleError) Error() string {
	if e.Part == "" {
		return fmt.Sprintf("Failed to parse version string %q: string must be in format <major>[.minor][.patch]", e.Version)
	}
	return fmt.Sprintf("Failed to parse %s version from %q: %v", e.Part, e.Version, e.Err)
}

// VersionTriple mirrors cargo_mobile2::util::VersionTriple.
type VersionTriple struct {
	Major uint32
	Minor uint32
	Patch uint32
}

func (v VersionTriple) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// parseUint32Strict mirrors Rust's u32::from_str (accepts optional leading '+').
func parseUint32Strict(s string) (uint32, error) {
	if s == "" {
		return 0, fmt.Errorf("cannot parse integer from empty string")
	}
	digits := s
	if digits[0] == '+' {
		digits = digits[1:]
		if digits == "" {
			return 0, fmt.Errorf("invalid digit found in string")
		}
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, fmt.Errorf("invalid digit found in string")
		}
	}
	n, err := strconv.ParseUint(digits, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("number too large to fit in target type")
	}
	return uint32(n), nil
}

// ParseVersionTriple mirrors VersionTriple::from_str.
func ParseVersionTriple(v string) (VersionTriple, error) {
	parts := strings.Split(v, ".")
	switch len(parts) {
	case 1:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "major", Err: err}
		}
		return VersionTriple{Major: major}, nil
	case 2:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "major", Err: err}
		}
		minor, err := parseUint32Strict(parts[1])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "minor", Err: err}
		}
		return VersionTriple{Major: major, Minor: minor}, nil
	case 3:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "major", Err: err}
		}
		minor, err := parseUint32Strict(parts[1])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "minor", Err: err}
		}
		patch, err := parseUint32Strict(parts[2])
		if err != nil {
			return VersionTriple{}, &VersionTripleError{Version: v, Part: "patch", Err: err}
		}
		return VersionTriple{Major: major, Minor: minor, Patch: patch}, nil
	default:
		return VersionTriple{}, &VersionTripleError{Version: v}
	}
}

// VersionDoubleError mirrors cargo_mobile2::util::VersionDoubleError.
type VersionDoubleError struct {
	Version string
	Part    string
	Err     error
}

func (e *VersionDoubleError) Error() string {
	if e.Part == "" {
		return fmt.Sprintf("Failed to parse version string %q: string must be in format <major>[.minor]", e.Version)
	}
	return fmt.Sprintf("Failed to parse %s version from %q: %v", e.Part, e.Version, e.Err)
}

// VersionDouble mirrors cargo_mobile2::util::VersionDouble.
type VersionDouble struct {
	Major uint32
	Minor uint32
}

func (v VersionDouble) String() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// ParseVersionDouble mirrors VersionDouble::from_str.
func ParseVersionDouble(v string) (VersionDouble, error) {
	parts := strings.Split(v, ".")
	switch len(parts) {
	case 1:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionDouble{}, &VersionDoubleError{Version: v, Part: "major", Err: err}
		}
		return VersionDouble{Major: major}, nil
	case 2:
		major, err := parseUint32Strict(parts[0])
		if err != nil {
			return VersionDouble{}, &VersionDoubleError{Version: v, Part: "major", Err: err}
		}
		minor, err := parseUint32Strict(parts[1])
		if err != nil {
			return VersionDouble{}, &VersionDoubleError{Version: v, Part: "minor", Err: err}
		}
		return VersionDouble{Major: major, Minor: minor}, nil
	default:
		return VersionDouble{}, &VersionDoubleError{Version: v}
	}
}

// Pod mirrors cargo_mobile2::util::Pod.
type Pod struct {
	Name    string  `json:"name"`
	Version *string `json:"version"`
}
