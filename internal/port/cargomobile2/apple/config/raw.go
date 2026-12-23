// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/config/raw.rs.
// Not translated: detect, prompt (Apple team lookup/interactive prompts; C3/C7).

package config

import (
	"encoding/json"
	"fmt"
	"strings"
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
