// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/lib_name.rs.
// Note: transliterate and transliterate_initial_number rely on deunicode and
// english_numbers solely for error suggestion strings; omitted here.

package app

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/reserved_names"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// LibNameInvalidKind identifies a lib name validation error variant.
type LibNameInvalidKind int

const (
	LibNameInvalidEmpty LibNameInvalidKind = iota
	LibNameInvalidNotASCII
	LibNameInvalidStartsWithDigit
	LibNameInvalidReservedKeyword
	LibNameInvalidReservedWindows
	LibNameInvalidReservedArtifacts
	LibNameInvalidNotAlphanumericOrUnderscore
)

// LibNameInvalid mirrors cargo_mobile2::config::app::lib_name::Invalid.
type LibNameInvalid struct {
	Kind         LibNameInvalidKind
	AppName      string
	NaughtyChars []rune
	Suggested    *string
}

func (e *LibNameInvalid) Error() string {
	var msg string
	switch e.Kind {
	case LibNameInvalidEmpty:
		msg = "The app name can't be empty."
	case LibNameInvalidNotASCII:
		msg = fmt.Sprintf("%q isn't valid ASCII.", e.AppName)
	case LibNameInvalidStartsWithDigit:
		msg = fmt.Sprintf("%q starts with a digit.", e.AppName)
	case LibNameInvalidReservedKeyword:
		msg = fmt.Sprintf("%q is a reserved keyword: https://doc.rust-lang.org/reference/keywords.html", e.AppName)
	case LibNameInvalidReservedWindows:
		msg = fmt.Sprintf("%q is a reserved name on Windows.", e.AppName)
	case LibNameInvalidReservedArtifacts:
		msg = fmt.Sprintf("%q is reserved by Cargo.", e.AppName)
	case LibNameInvalidNotAlphanumericOrUnderscore:
		quoted := make([]string, len(e.NaughtyChars))
		for i, c := range e.NaughtyChars {
			quoted[i] = fmt.Sprintf("'%c'", c)
		}
		msg = fmt.Sprintf(
			"%q contains %s, but only lowercase letters, numbers, and underscores are allowed.",
			e.AppName,
			util.ListDisplay(quoted),
		)
	}
	if e.Suggested != nil {
		msg += fmt.Sprintf(" %q would work, if you'd like!", *e.Suggested)
	}
	return msg
}

func libNameInvalidFromReservation(r reserved_names.Reservation, appName string) *LibNameInvalid {
	switch r {
	case reserved_names.ReservationKeywords:
		return &LibNameInvalid{Kind: LibNameInvalidReservedKeyword, AppName: appName}
	case reserved_names.ReservationWindows:
		return &LibNameInvalid{Kind: LibNameInvalidReservedWindows, AppName: appName}
	default:
		return &LibNameInvalid{Kind: LibNameInvalidReservedArtifacts, AppName: appName}
	}
}

// Note: matches upstream quirk in lib_name.rs where char_allowed allows '-'
// even though char_naughty flags '-'.
func libNameCharAllowed(c rune) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

func libNameCharNaughty(c rune) bool {
	return !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_')
}

func libNameStripNaughtyChars(s string) string {
	var b strings.Builder
	for _, c := range s {
		if libNameCharAllowed(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func validateLibNameNonRecursive(appName string) (string, *LibNameInvalid) {
	if appName == "" {
		return "", &LibNameInvalid{Kind: LibNameInvalidEmpty}
	}
	if !isASCIIString(appName) {
		return "", &LibNameInvalid{Kind: LibNameInvalidNotASCII, AppName: appName}
	}
	if hasInitialNumber(appName) {
		return "", &LibNameInvalid{Kind: LibNameInvalidStartsWithDigit, AppName: appName}
	}
	if res, reserved := reserved_names.IsReserved(appName); reserved {
		return "", libNameInvalidFromReservation(res, appName)
	}
	if allAllowed := func() bool {
		for _, c := range appName {
			if !libNameCharAllowed(c) {
				return false
			}
		}
		return true
	}(); allAllowed {
		return appName, nil
	}
	var naughty []rune
	for _, c := range appName {
		if libNameCharNaughty(c) && !containsRune(naughty, c) {
			naughty = append(naughty, c)
		}
	}
	return "", &LibNameInvalid{
		Kind:         LibNameInvalidNotAlphanumericOrUnderscore,
		AppName:      appName,
		NaughtyChars: naughty,
	}
}

// ValidateLibName mirrors cargo_mobile2::config::app::lib_name::validate.
// Suggestion strings for NotAscii and StartsWithDigit are omitted (see file header).
func ValidateLibName(appName string) (string, error) {
	okName, inv := validateLibNameNonRecursive(appName)
	if inv == nil {
		return okName, nil
	}
	if inv.Kind == LibNameInvalidNotAlphanumericOrUnderscore {
		if suggested, err := validateLibNameNonRecursive(libNameStripNaughtyChars(nameNormalizeCase(inv.AppName))); err == nil {
			inv.Suggested = &suggested
		}
	}
	return "", inv
}
