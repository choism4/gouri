// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/deps/update.rs.
// All external command execution goes through util.Runner.

package deps

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/handlebars"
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
	cmd := util.Cmd(util.AddEnv(nil), "brew", "outdated", "--json=v2")
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	out, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &OutdatedError{Kind: OutdatedErrCommandFailed, Command: cmdStr, Cause: err}
	}
	if !utf8.Valid(out.Stdout) {
		return nil, &OutdatedError{Kind: OutdatedErrCommandFailed, Command: cmdStr, Cause: fmt.Errorf("stream did not contain valid UTF-8")}
	}
	formulae, err := parseBrewOutdatedJSON(out.Stdout)
	if err != nil {
		return nil, &OutdatedError{Kind: OutdatedErrParseFailed, Cause: err}
	}
	var filtered []Formula
	for _, f := range formulae {
		for _, spec := range Packages {
			if f.Name == spec.PkgName {
				filtered = append(filtered, f)
				break
			}
		}
	}
	return filtered, nil
}

// parseBrewOutdatedJSON mirrors serde_json::from_str::<BrewOutdated> strictness:
// requires non-null formulae, name, installed_versions (array of non-null strings),
// and current_version, and rejects duplicate keys.
func parseBrewOutdatedJSON(data []byte) ([]Formula, error) {
	if err := handlebars.ValidateSerdeJSONIgnoreOverflow(data); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("expected object for brew outdated output")
	}
	seenRoot := make(map[string]bool)
	var formulae []Formula
	hasFormulae := false
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, fmt.Errorf("expected string key")
		}
		if key != "formulae" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
			continue
		}
		if seenRoot[key] {
			return nil, fmt.Errorf("duplicate field `%s`", key)
		}
		seenRoot[key] = true
		hasFormulae = true
		arrTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if d, ok := arrTok.(json.Delim); !ok || d != '[' {
			return nil, fmt.Errorf("expected array for `formulae`")
		}
		for dec.More() {
			f, err := decodeStrictFormula(dec)
			if err != nil {
				return nil, err
			}
			formulae = append(formulae, f)
		}
		endArr, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if d, ok := endArr.(json.Delim); !ok || d != ']' {
			return nil, fmt.Errorf("expected end of `formulae` array")
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := endObj.(json.Delim); !ok || d != '}' {
		return nil, fmt.Errorf("expected end of object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON object")
	}
	if !hasFormulae {
		return nil, fmt.Errorf("missing field `formulae`")
	}
	return formulae, nil
}

func decodeStrictFormula(dec *json.Decoder) (Formula, error) {
	tok, err := dec.Token()
	if err != nil {
		return Formula{}, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return Formula{}, fmt.Errorf("expected object for formula")
	}
	seen := make(map[string]bool)
	var f Formula
	var hasName, hasInstalled, hasCurrent bool
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return Formula{}, err
		}
		key, ok := kTok.(string)
		if !ok {
			return Formula{}, fmt.Errorf("expected string key")
		}
		switch key {
		case "name":
			if seen[key] {
				return Formula{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return Formula{}, err
			}
			s, ok := vTok.(string)
			if !ok {
				return Formula{}, fmt.Errorf("expected string for `name`")
			}
			f.Name = s
			hasName = true
		case "current_version":
			if seen[key] {
				return Formula{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			vTok, err := dec.Token()
			if err != nil {
				return Formula{}, err
			}
			s, ok := vTok.(string)
			if !ok {
				return Formula{}, fmt.Errorf("expected string for `current_version`")
			}
			f.CurrentVersion = s
			hasCurrent = true
		case "installed_versions":
			if seen[key] {
				return Formula{}, fmt.Errorf("duplicate field `%s`", key)
			}
			seen[key] = true
			arrTok, err := dec.Token()
			if err != nil {
				return Formula{}, err
			}
			if d, ok := arrTok.(json.Delim); !ok || d != '[' {
				return Formula{}, fmt.Errorf("expected array for `installed_versions`")
			}
			versions := []string{}
			for dec.More() {
				sTok, err := dec.Token()
				if err != nil {
					return Formula{}, err
				}
				s, ok := sTok.(string)
				if !ok {
					return Formula{}, fmt.Errorf("expected string in `installed_versions`")
				}
				versions = append(versions, s)
			}
			endArr, err := dec.Token()
			if err != nil {
				return Formula{}, err
			}
			if d, ok := endArr.(json.Delim); !ok || d != ']' {
				return Formula{}, fmt.Errorf("expected end of `installed_versions` array")
			}
			f.InstalledVersions = versions
			hasInstalled = true
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return Formula{}, err
			}
		}
	}
	endObj, err := dec.Token()
	if err != nil {
		return Formula{}, err
	}
	if d, ok := endObj.(json.Delim); !ok || d != '}' {
		return Formula{}, fmt.Errorf("expected end of formula object")
	}
	if !hasName {
		return Formula{}, fmt.Errorf("missing field `name`")
	}
	if !hasInstalled {
		return Formula{}, fmt.Errorf("missing field `installed_versions`")
	}
	if !hasCurrent {
		return Formula{}, fmt.Errorf("missing field `current_version`")
	}
	return f, nil
}

// LoadOutdated mirrors Outdated::load using runner.
func LoadOutdated(runner util.Runner, gemCache *GemCache) (*Outdated, error) {
	cmd := util.Cmd(util.AddEnv(nil), "gem", "outdated")
	cmd.Stdout = util.Capture
	cmd.Stderr = util.Capture
	cmdStr := fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
	gemOut, err := util.RunCommand(runner, cmd)
	if err != nil {
		return nil, &OutdatedError{Kind: OutdatedErrCommandFailed, Command: cmdStr, Cause: err}
	}
	if !utf8.Valid(gemOut.Stdout) {
		return nil, &OutdatedError{Kind: OutdatedErrCommandFailed, Command: cmdStr, Cause: fmt.Errorf("stream did not contain valid UTF-8")}
	}
	brewPkgs, err := outdatedBrewDeps(runner)
	if err != nil {
		return nil, err
	}
	gemPkgs, err := outdatedGemDeps(trimTrailingCRLF(string(gemOut.Stdout)), gemCache)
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
