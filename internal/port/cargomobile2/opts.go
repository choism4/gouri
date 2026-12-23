// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/opts.rs.

package cargomobile2

import (
	"encoding/json"
	"fmt"
)

// NoiseLevel mirrors cargo_mobile2::opts::NoiseLevel.
type NoiseLevel int

const (
	NoiseLevelPolite NoiseLevel = iota
	NoiseLevelLoudAndProud
	NoiseLevelFranklyQuitePedantic
)

func (n NoiseLevel) MarshalJSON() ([]byte, error) {
	switch n {
	case NoiseLevelPolite:
		return json.Marshal("Polite")
	case NoiseLevelLoudAndProud:
		return json.Marshal("LoudAndProud")
	case NoiseLevelFranklyQuitePedantic:
		return json.Marshal("FranklyQuitePedantic")
	default:
		return nil, fmt.Errorf("unknown NoiseLevel %d", n)
	}
}

func (n *NoiseLevel) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch s {
	case "Polite":
		*n = NoiseLevelPolite
	case "LoudAndProud":
		*n = NoiseLevelLoudAndProud
	case "FranklyQuitePedantic":
		*n = NoiseLevelFranklyQuitePedantic
	default:
		return fmt.Errorf("unknown NoiseLevel %q", s)
	}
	return nil
}

// NoiseLevelFromOccurrences mirrors NoiseLevel::from_occurrences.
func NoiseLevelFromOccurrences(occurrences uint64) NoiseLevel {
	switch occurrences {
	case 0:
		return NoiseLevelPolite
	case 1:
		return NoiseLevelLoudAndProud
	default:
		return NoiseLevelFranklyQuitePedantic
	}
}

func (n NoiseLevel) Polite() bool   { return n == NoiseLevelPolite }
func (n NoiseLevel) Loud() bool     { return n == NoiseLevelLoudAndProud }
func (n NoiseLevel) Pedantic() bool { return n == NoiseLevelFranklyQuitePedantic }

// Profile mirrors cargo_mobile2::opts::Profile.
type Profile int

const (
	ProfileDebug Profile = iota
	ProfileRelease
)

// ProfileFromFlag mirrors Profile::from_flag.
func ProfileFromFlag(flag bool) Profile {
	if flag {
		return ProfileRelease
	}
	return ProfileDebug
}

func (p Profile) Debug() bool   { return p == ProfileDebug }
func (p Profile) Release() bool { return p == ProfileRelease }

func (p Profile) String() string {
	switch p {
	case ProfileDebug:
		return "debug"
	case ProfileRelease:
		return "release"
	default:
		return ""
	}
}

func (p Profile) AsStrPascalCase() string {
	switch p {
	case ProfileDebug:
		return "Debug"
	case ProfileRelease:
		return "Release"
	default:
		return ""
	}
}

func (p Profile) Suffixes() []string {
	switch p {
	case ProfileDebug:
		return []string{"debug"}
	case ProfileRelease:
		return []string{"release", "release-unsigned"}
	default:
		return nil
	}
}

// FilterLevel mirrors cargo_mobile2::opts::FilterLevel.
type FilterLevel int

const (
	FilterLevelError FilterLevel = iota
	FilterLevelWarn
	FilterLevelInfo
	FilterLevelDebug
	FilterLevelVerbose
)

func (f FilterLevel) Logcat() string {
	switch f {
	case FilterLevelError:
		return "E"
	case FilterLevelWarn:
		return "W"
	case FilterLevelInfo:
		return "I"
	case FilterLevelDebug:
		return "D"
	case FilterLevelVerbose:
		return "V"
	default:
		return ""
	}
}
