// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/config/raw.rs.

package config

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/apple/teams"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// PlistValue mirrors cargo_mobile2::apple::config::PlistValue.
type PlistValue interface {
	isPlistValue()
}

// PlistBool is a boolean PlistValue.
type PlistBool bool

func (PlistBool) isPlistValue() {}

// PlistString is a string PlistValue.
type PlistString string

func (PlistString) isPlistValue() {}

// PlistArray is an array PlistValue.
type PlistArray []PlistValue

func (PlistArray) isPlistValue() {}

// PlistDictionary mirrors cargo_mobile2::apple::config::PlistDictionary.
type PlistDictionary struct {
	Dictionary []PListPair
}

func (PlistDictionary) isPlistValue() {}

// String returns the upstream Serialize representation ("{key: value,...}").
func (d PlistDictionary) String() string {
	return dictionaryToString(d)
}

func (d PlistDictionary) MarshalJSON() ([]byte, error) {
	return json.Marshal(dictionaryToString(d))
}

func valueToString(v PlistValue) string {
	switch x := v.(type) {
	case PlistBool:
		if x {
			return "true"
		}
		return "false"
	case PlistString:
		return string(x)
	case PlistArray:
		parts := make([]string, len(x))
		for i, elem := range x {
			parts[i] = valueToString(elem)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case PlistDictionary:
		return dictionaryToString(x)
	default:
		return ""
	}
}

func pairToString(key string, val PlistValue) string {
	return fmt.Sprintf("%s: %s", key, valueToString(val))
}

func dictionaryToString(dict PlistDictionary) string {
	parts := make([]string, len(dict.Dictionary))
	for i, pair := range dict.Dictionary {
		parts[i] = pairToString(pair.Key, pair.Value)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// PListPair mirrors cargo_mobile2::apple::config::PListPair.
type PListPair struct {
	Key   string     `json:"key"`
	Value PlistValue `json:"value"`
}

func unmarshalPlistValue(data []byte) (PlistValue, error) {
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		return PlistBool(b), nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		return PlistString(s), nil
	}
	var arrRaw []json.RawMessage
	if err := json.Unmarshal(data, &arrRaw); err == nil {
		arr := make(PlistArray, len(arrRaw))
		for i, elem := range arrRaw {
			v, err := unmarshalPlistValue(elem)
			if err != nil {
				return nil, err
			}
			arr[i] = v
		}
		return arr, nil
	}
	var dict struct {
		Dictionary []PListPair `json:"dictionary"`
	}
	if err := json.Unmarshal(data, &dict); err == nil && dict.Dictionary != nil {
		return PlistDictionary{Dictionary: dict.Dictionary}, nil
	}
	return nil, fmt.Errorf("invalid PlistValue %s", string(data))
}

func (p *PListPair) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw.Value) == 0 {
		return fmt.Errorf("missing field `value` in PListPair")
	}
	v, err := unmarshalPlistValue(raw.Value)
	if err != nil {
		return err
	}
	p.Key = raw.Key
	p.Value = v
	return nil
}

// Raw mirrors cargo_mobile2::apple::config::Raw.
type Raw struct {
	DevelopmentTeam        *string     `json:"development-team"`
	ProjectDir             *string     `json:"project-dir"`
	IOSNoDefaultFeatures   *bool       `json:"ios-no-default-features"`
	IOSFeatures            []string    `json:"ios-features"`
	MacOSNoDefaultFeatures *bool       `json:"macos-no-default-features"`
	MacOSFeatures          []string    `json:"macos-features"`
	BundleVersion          *string     `json:"bundle-version"`
	BundleVersionShort     *string     `json:"bundle-version-short"`
	IOSVersion             *string     `json:"ios-version"`
	MacOSVersion           *string     `json:"macos-version"`
	UseLegacyBuildSystem   *bool       `json:"use-legacy-build-system"`
	PlistPairs             []PListPair `json:"plist-pairs"`
	EnableBitcode          *bool       `json:"enable-bitcode"`
	ExportOptionsPlistPath *string     `json:"export-options-plist-path"`
}

// DetectError mirrors cargo_mobile2::apple::config::DetectError.
type DetectError struct {
	Cause *teams.Error
}

func (e *DetectError) Error() string {
	return fmt.Sprintf("Failed to find Apple developer teams: %v", e.Cause)
}

func (e *DetectError) Unwrap() error { return e.Cause }

// PromptErrorKind tags PromptError.
type PromptErrorKind int

const (
	ErrDeveloperTeamLookupFailed PromptErrorKind = iota
	ErrDeveloperTeamPromptFailed
)

// PromptError mirrors cargo_mobile2::apple::config::PromptError.
type PromptError struct {
	Kind  PromptErrorKind
	Cause error
}

func (e *PromptError) Error() string {
	switch e.Kind {
	case ErrDeveloperTeamLookupFailed:
		return fmt.Sprintf("Failed to find Apple developer teams: %v", e.Cause)
	case ErrDeveloperTeamPromptFailed:
		return fmt.Sprintf("Failed to prompt for Apple developer team: %v", e.Cause)
	default:
		return "prompt error"
	}
}

func (e *PromptError) Unwrap() error { return e.Cause }

// Detect mirrors Raw::detect using runner.
func Detect(runner util.Runner) (Raw, error) {
	developmentTeams, err := teams.FindDevelopmentTeams(runner)
	if err != nil {
		if te, ok := err.(*teams.Error); ok {
			return Raw{}, &DetectError{Cause: te}
		}
		return Raw{}, &DetectError{Cause: &teams.Error{Kind: teams.ErrSecurityCommandFailed, Cause: err}}
	}
	var teamID *string
	if len(developmentTeams) > 0 {
		id := developmentTeams[0].ID
		teamID = &id
	}
	return Raw{DevelopmentTeam: teamID}, nil
}

// Prompt mirrors Raw::prompt using runner, prompter, and wrapper.
func Prompt(runner util.Runner, prompter *util.Prompter, wrapper util.TextWrapper) (Raw, error) {
	developmentTeams, err := teams.FindDevelopmentTeams(runner)
	if err != nil {
		return Raw{}, &PromptError{Kind: ErrDeveloperTeamLookupFailed, Cause: err}
	}
	var defaultTeam *string
	if len(developmentTeams) > 0 {
		zero := "0"
		defaultTeam = &zero
	}
	_, _ = fmt.Fprintln(prompter.Out, "Detected development teams:")
	for i, team := range developmentTeams {
		_, _ = fmt.Fprintf(prompter.Out, "  [%d] %s (%s)\n", i, team.Name, team.ID)
	}
	if len(developmentTeams) == 0 {
		_, _ = fmt.Fprintln(prompter.Out, "  -- none --")
	}
	var teamID string
	for {
		_, _ = fmt.Fprintln(prompter.Out, "  Enter an index for a team above, or enter a team ID manually.")
		input, err := prompter.Default("Apple development team", defaultTeam)
		if err != nil {
			return Raw{}, &PromptError{Kind: ErrDeveloperTeamPromptFailed, Cause: err}
		}
		resolved := input
		if idx, parseErr := strconv.Atoi(input); parseErr == nil && idx >= 0 && idx < len(developmentTeams) {
			resolved = developmentTeams[idx].ID
		}
		if resolved != "" {
			teamID = resolved
			break
		}
		_, _ = fmt.Fprintln(prompter.Out, wrapper.Fill("Uh-oh, you need to specify a development team ID."))
	}
	return Raw{DevelopmentTeam: &teamID}, nil
}
