// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/app/identifier.rs.

package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var reservedPackageNames = []string{"kotlin", "java"}

// https://docs.oracle.com/javase/tutorial/java/nutsandbolts/_keywords.html
var reservedJavaKeywords = []string{
	"abstract",
	"assert",
	"boolean",
	"break",
	"byte",
	"case",
	"catch",
	"char",
	"class",
	"const",
	"continue",
	"default",
	"do",
	"double",
	"else",
	"enum",
	"extends",
	"false",
	"final",
	"finally",
	"float",
	"for",
	"goto",
	"if",
	"implements",
	"import",
	"instanceof",
	"int",
	"interface",
	"long",
	"native",
	"new",
	"null",
	"package",
	"private",
	"protected",
	"public",
	"return",
	"short",
	"static",
	"strictfp",
	"super",
	"switch",
	"synchronized",
	"this",
	"throw",
	"throws",
	"transient",
	"true",
	"try",
	"void",
	"volatile",
	"while",
}

// IdentifierErrorKind identifies an IdentifierError variant.
type IdentifierErrorKind int

const (
	IdentifierErrEmpty IdentifierErrorKind = iota
	IdentifierErrNotASCIIAlphanumeric
	IdentifierErrStartsWithDigit
	IdentifierErrReservedPackageName
	IdentifierErrReservedKeyword
	IdentifierErrStartsOrEndsWithADot
	IdentifierErrEmptyLabel
)

// IdentifierError mirrors cargo_mobile2::config::app::identifier::IdentifierError.
type IdentifierError struct {
	Kind        IdentifierErrorKind
	BadChars    []rune
	Label       string
	PackageName string
	Keyword     string
}

func (e *IdentifierError) Error() string {
	switch e.Kind {
	case IdentifierErrEmpty:
		return "Identifier can't be empty."
	case IdentifierErrNotASCIIAlphanumeric:
		quoted := make([]string, len(e.BadChars))
		for i, c := range e.BadChars {
			quoted[i] = fmt.Sprintf("'%c'", c)
		}
		return fmt.Sprintf(
			"%s characters were used in identifier, but only ASCII letters and numbers are allowed.",
			util.ListDisplay(quoted),
		)
	case IdentifierErrReservedPackageName:
		return fmt.Sprintf(
			"%q is a reserved package name in this project and can't be used as a top-level identifier.",
			e.PackageName,
		)
	case IdentifierErrReservedKeyword:
		return fmt.Sprintf(
			"%q is a reserved keyword in java/kotlin and can't be used. For more info, please visit https://kotlinlang.org/docs/reference/keyword-reference.html and https://docs.oracle.com/javase/tutorial/java/nutsandbolts/_keywords.html",
			e.Keyword,
		)
	case IdentifierErrStartsWithDigit:
		return fmt.Sprintf(
			"%q label starts with a digit, which is not allowed in java/kotlin packages.",
			e.Label,
		)
	case IdentifierErrStartsOrEndsWithADot:
		return "Identifier can't start or end with a dot."
	case IdentifierErrEmptyLabel:
		return "Labels can't be empty."
	default:
		return "invalid identifier"
	}
}

func isASCIIAlphanumeric(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// CheckIdentifierSyntax mirrors cargo_mobile2::config::app::identifier::check_identifier_syntax.
func CheckIdentifierSyntax(identifierName string) error {
	if identifierName == "" {
		return &IdentifierError{Kind: IdentifierErrEmpty}
	}
	if strings.HasPrefix(identifierName, ".") || strings.HasSuffix(identifierName, ".") {
		return &IdentifierError{Kind: IdentifierErrStartsOrEndsWithADot}
	}
	labels := strings.Split(identifierName, ".")
	for _, label := range labels {
		if label == "" {
			return &IdentifierError{Kind: IdentifierErrEmptyLabel}
		}
		if slices.Contains(reservedJavaKeywords, label) {
			return &IdentifierError{Kind: IdentifierErrReservedKeyword, Keyword: label}
		}
		if isASCIIDigit(label[0]) {
			return &IdentifierError{Kind: IdentifierErrStartsWithDigit, Label: label}
		}
		var badChars []rune
		for _, c := range label {
			if !(isASCIIAlphanumeric(c) || c == '_' || c == '-' || slices.Contains(badChars, c)) {
				badChars = append(badChars, c)
			}
		}
		if len(badChars) > 0 {
			return &IdentifierError{Kind: IdentifierErrNotASCIIAlphanumeric, BadChars: badChars}
		}
	}
	// Match upstream quirk: checks ends_with(pkg_name) without requiring a preceding dot.
	for _, pkgName := range reservedPackageNames {
		if strings.HasSuffix(identifierName, pkgName) {
			return &IdentifierError{Kind: IdentifierErrReservedPackageName, PackageName: pkgName}
		}
	}
	return nil
}
