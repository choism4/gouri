// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/deps/update.rs.
// All external command execution goes through util.Runner.

package deps

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Upstream quirk preserved: the regex defines capture group `latest_version`,
// while Formula.from_gem_outdated_str looks up `current_version`, which fails
// with CaptureGroupError whenever a line matches.
var gemOutdatedRe = regexp.MustCompile(`(?P<name>.+) \((?P<installed_version>.+) < (?P<latest_version>.+)\)`)

// RegexErrorKind tags RegexError.
type RegexErrorKind int

const (
	RegexErrSearchFailed RegexErrorKind = iota
	RegexErrInvalidCaptureGroup
)

// RegexError mirrors cargo_mobile2::apple::deps::update::RegexError.
type RegexError struct {
	Kind     RegexErrorKind
	Revision string
	Cause    error
}

func (e *RegexError) Error() string {
	switch e.Kind {
	case RegexErrSearchFailed:
		return fmt.Sprintf("Failed to match regex in string %q", e.Revision)
	case RegexErrInvalidCaptureGroup:
		return e.Cause.Error()
	default:
		return "regex error"
	}
}

func (e *RegexError) Unwrap() error { return e.Cause }

// OutdatedErrorKind tags OutdatedError.
type OutdatedErrorKind int

const (
	OutdatedErrCommandFailed OutdatedErrorKind = iota
	OutdatedErrParseFailed
	OutdatedErrRegexError
)

// OutdatedError mirrors cargo_mobile2::apple::deps::update::OutdatedError.
type OutdatedError struct {
	Kind    OutdatedErrorKind
	Command string
	Cause   error
}

func (e *OutdatedError) Error() string {
	switch e.Kind {
	case OutdatedErrCommandFailed:
		return fmt.Sprintf("Failed to check for outdated packages with %s: %v", e.Command, e.Cause)
	case OutdatedErrParseFailed:
		return fmt.Sprintf("Failed to parse outdated package list: %v", e.Cause)
	case OutdatedErrRegexError:
		return e.Cause.Error()
	default:
		return "outdated error"
	}
}

func (e *OutdatedError) Unwrap() error { return e.Cause }

// Formula mirrors cargo_mobile2::apple::deps::update::Formula.
type Formula struct {
	Name              string   `json:"name"`
	InstalledVersions []string `json:"installed_versions"`
	CurrentVersion    string   `json:"current_version"`
}

func (f Formula) printNotice(w io.Writer) {
	if len(f.InstalledVersions) == 1 {
		_, _ = fmt.Fprintf(w, "  - `%s` is at %s; latest version is %s\n", f.Name, f.InstalledVersions[0], f.CurrentVersion)
	} else {
		_, _ = fmt.Fprintf(w, "  - `%s` is at [%s]; latest version is %s\n", f.Name, strings.Join(f.InstalledVersions, ", "), f.CurrentVersion)
	}
}

// FormulaFromGemOutdatedStr mirrors Formula::from_gem_outdated_str.
// Preserves the upstream bug where the regex group is named `latest_version`
// while lookup requests `current_version`.
func FormulaFromGemOutdatedStr(revision string) (Formula, error) {
	caps := gemOutdatedRe.FindStringSubmatch(revision)
	if caps == nil {
		return Formula{}, &RegexError{Kind: RegexErrSearchFailed, Revision: revision}
	}
	name, err := util.GetStringForGroup(gemOutdatedRe, caps, "name", revision)
	if err != nil {
		return Formula{}, &RegexError{Kind: RegexErrInvalidCaptureGroup, Cause: err}
	}
	installedVersion, err := util.GetStringForGroup(gemOutdatedRe, caps, "installed_version", revision)
	if err != nil {
		return Formula{}, &RegexError{Kind: RegexErrInvalidCaptureGroup, Cause: err}
	}
	currentVersion, err := util.GetStringForGroup(gemOutdatedRe, caps, "current_version", revision)
	if err != nil {
		return Formula{}, &RegexError{Kind: RegexErrInvalidCaptureGroup, Cause: err}
	}
	return Formula{
		Name:              name,
		InstalledVersions: []string{installedVersion},
		CurrentVersion:    currentVersion,
	}, nil
}

// Outdated mirrors cargo_mobile2::apple::deps::update::Outdated.
type Outdated struct {
	Packages []Formula
}

func outdatedGemDeps(outdatedStrings string, gemCache *GemCache) ([]Formula, error) {
	var out []Formula
	for _, line := range splitLines(outdatedStrings) {
		if line == "" || !gemCache.ContainsUnchecked(line) {
			continue
		}
		f, err := FormulaFromGemOutdatedStr(line)
		if err != nil {
			return nil, &OutdatedError{Kind: OutdatedErrRegexError, Cause: err}
		}
		out = append(out, f)
	}
	return out, nil
}

func outdatedBrewDeps(runner util.Runner) ([]Formula, error) {
	cmd := util.Command{Program: "brew", Args: []string{"outdated", "--json=v2"}}
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &OutdatedError{Kind: OutdatedErrCommandFailed, Command: cmdStr, Cause: err}
	}
	var raw struct {
		Formulae []Formula `json:"formulae"`
	}
	if err := json.Unmarshal(out.Stdout, &raw); err != nil {
		return nil, &OutdatedError{Kind: OutdatedErrParseFailed, Cause: err}
	}
	var filtered []Formula
	for _, f := range raw.Formulae {
		for _, spec := range Packages {
			if f.Name == spec.PkgName {
				filtered = append(filtered, f)
				break
			}
		}
	}
	return filtered, nil
}

// LoadOutdated mirrors Outdated::load using runner.
func LoadOutdated(runner util.Runner, gemCache *GemCache) (*Outdated, error) {
	cmd := util.Command{Program: "gem", Args: []string{"outdated"}}
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	gemOut, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &OutdatedError{Kind: OutdatedErrCommandFailed, Command: cmdStr, Cause: err}
	}
	brewPkgs, err := outdatedBrewDeps(runner)
	if err != nil {
		return nil, err
	}
	gemPkgs, err := outdatedGemDeps(string(gemOut.Stdout), gemCache)
	if err != nil {
		return nil, err
	}
	packages := append(brewPkgs, gemPkgs...)
	return &Outdated{Packages: packages}, nil
}

// PackageNames mirrors Outdated::iter.
func (o *Outdated) PackageNames() []string {
	out := make([]string, 0, len(o.Packages))
	for _, f := range o.Packages {
		found := ""
		for _, spec := range Packages {
			if spec.PkgName == f.Name {
				found = spec.PkgName
				break
			}
		}
		if found == "" {
			panic("developer error: outdated package list should be a subset of `PACKAGES`")
		}
		out = append(out, found)
	}
	return out
}

// IsEmpty mirrors Outdated::is_empty.
func (o *Outdated) IsEmpty() bool {
	return len(o.Packages) == 0
}

// PrintNotice mirrors Outdated::print_notice.
func (o *Outdated) PrintNotice(w io.Writer) {
	if !o.IsEmpty() {
		_, _ = fmt.Fprintln(w, "Outdated dependencies:")
		for _, f := range o.Packages {
			f.printNotice(w)
		}
	} else {
		_, _ = fmt.Fprintln(w, "Apple dependencies are up to date")
	}
}
