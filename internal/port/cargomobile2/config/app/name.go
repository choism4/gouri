// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/name.rs.
// Note: transliterate and transliterate_initial_number rely on the deunicode
// and english_numbers crates solely for error suggestion strings and Raw::detect;
// they are not called by tauri-cli src/mobile/{mod,init}.rs and are omitted here.

package app

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/reserved_names"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/heck"
)

// NameInvalidKind identifies an app name validation error variant.
type NameInvalidKind int

const (
	NameInvalidEmpty NameInvalidKind = iota
	NameInvalidNotASCII
	NameInvalidStartsWithDigit
	NameInvalidReservedKeyword
	NameInvalidReservedWindows
	NameInvalidReservedArtifacts
	NameInvalidNotAlphanumericHyphenOrUnderscore
)

// NameInvalid mirrors cargo_mobile2::config::app::name::Invalid.
type NameInvalid struct {
	Kind         NameInvalidKind
	AppName      string
	NaughtyChars []rune
	Suggested    *string
}

func (e *NameInvalid) Error() string {
	var msg string
	switch e.Kind {
	case NameInvalidEmpty:
		msg = "The app name can't be empty."
	case NameInvalidNotASCII:
		msg = fmt.Sprintf("%q isn't valid ASCII.", e.AppName)
	case NameInvalidStartsWithDigit:
		msg = fmt.Sprintf("%q starts with a digit.", e.AppName)
	case NameInvalidReservedKeyword:
		msg = fmt.Sprintf("%q is a reserved keyword: https://doc.rust-lang.org/reference/keywords.html", e.AppName)
	case NameInvalidReservedWindows:
		msg = fmt.Sprintf("%q is a reserved name on Windows.", e.AppName)
	case NameInvalidReservedArtifacts:
		msg = fmt.Sprintf("%q is reserved by Cargo.", e.AppName)
	case NameInvalidNotAlphanumericHyphenOrUnderscore:
		quoted := make([]string, len(e.NaughtyChars))
		for i, c := range e.NaughtyChars {
			quoted[i] = fmt.Sprintf("'%c'", c)
		}
		msg = fmt.Sprintf(
			"%q contains %s, but only lowercase letters, numbers, hyphens, and underscores are allowed.",
			e.AppName,
			util.ListDisplay(quoted),
		)
	}
	if e.Suggested != nil {
		msg += fmt.Sprintf(" %q would work, if you'd like!", *e.Suggested)
	}
	return msg
}

func nameInvalidFromReservation(r reserved_names.Reservation, appName string) *NameInvalid {
	switch r {
	case reserved_names.ReservationKeywords:
		return &NameInvalid{Kind: NameInvalidReservedKeyword, AppName: appName}
	case reserved_names.ReservationWindows:
		return &NameInvalid{Kind: NameInvalidReservedWindows, AppName: appName}
	default:
		return &NameInvalid{Kind: NameInvalidReservedArtifacts, AppName: appName}
	}
}

func nameNormalizeCase(s string) string {
	if strings.ContainsRune(s, '_') {
		return heck.ToSnekCase(s)
	}
	return heck.ToKebabCase(s)
}

func hasInitialNumber(s string) bool {
	return len(s) > 0 && s[0] >= '0' && s[0] <= '9'
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7f {
			return false
		}
	}
	return true
}

func nameCharAllowed(c rune) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

func nameCharNaughty(c rune) bool {
	return !nameCharAllowed(c)
}

func containsRune(rs []rune, target rune) bool {
	for _, r := range rs {
		if r == target {
			return true
		}
	}
	return false
}

func nameStripNaughtyChars(s string) string {
	var b strings.Builder
	for _, c := range s {
		if nameCharAllowed(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func validateNameNonRecursive(appName string) (string, *NameInvalid) {
	if appName == "" {
		return "", &NameInvalid{Kind: NameInvalidEmpty}
	}
	if !isASCIIString(appName) {
		return "", &NameInvalid{Kind: NameInvalidNotASCII, AppName: appName}
	}
	if hasInitialNumber(appName) {
		return "", &NameInvalid{Kind: NameInvalidStartsWithDigit, AppName: appName}
	}
	if res, reserved := reserved_names.IsReserved(appName); reserved {
		return "", nameInvalidFromReservation(res, appName)
	}
	var naughty []rune
	for _, c := range appName {
		if nameCharNaughty(c) && !containsRune(naughty, c) {
			naughty = append(naughty, c)
		}
	}
	if len(naughty) > 0 {
		return "", &NameInvalid{
			Kind:         NameInvalidNotAlphanumericHyphenOrUnderscore,
			AppName:      appName,
			NaughtyChars: naughty,
		}
	}
	return appName, nil
}

// ValidateName mirrors cargo_mobile2::config::app::name::validate.
// Suggestion strings for NotAscii and StartsWithDigit are omitted (see file header).
func ValidateName(appName string) (string, error) {
	okName, inv := validateNameNonRecursive(appName)
	if inv == nil {
		return okName, nil
	}
	if inv.Kind == NameInvalidNotAlphanumericHyphenOrUnderscore {
		if suggested, err := validateNameNonRecursive(nameStripNaughtyChars(nameNormalizeCase(inv.AppName))); err == nil {
			inv.Suggested = &suggested
		}
	}
	return "", inv
}
