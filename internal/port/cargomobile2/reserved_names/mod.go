// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/reserved_names/mod.rs.
// Taken from: https://github.com/rust-lang/cargo/blob/5fe8ab57e2a88ccaaab0821c306203eb19edf8fd/src/cargo/util/restricted_names.rs

package reserved_names

import "slices"

var Keywords = []string{
	"Self", "abstract", "as", "async", "await", "become", "box", "break", "const", "continue",
	"crate", "do", "dyn", "else", "enum", "extern", "false", "final", "fn", "for", "if", "impl",
	"in", "let", "loop", "macro", "match", "mod", "move", "mut", "override", "priv", "pub", "ref",
	"return", "self", "static", "struct", "super", "trait", "true", "try", "type", "typeof",
	"unsafe", "unsized", "use", "virtual", "where", "while", "yield",
}

var Windows = []string{
	"con", "prn", "aux", "nul", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8",
	"com9", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9",
}

var Artifacts = []string{"deps", "examples", "build", "incremental"}

var KotlinOnlyKeywords = []string{
	"as",
	"fun",
	"in",
	"is",
	"object",
	"typealias",
	"typeof",
	"val",
	"var",
	"when",
}

var PrimitiveTypes = []string{
	"i8", "i16", "i32", "i64", "i128", "isize", "u8", "u16", "u32", "u64", "u128", "usize", "f32",
	"f64", "bool", "str",
}

func InKeywords(s string) bool       { return slices.Contains(Keywords, s) }
func InWindows(s string) bool        { return slices.Contains(Windows, s) }
func InArtifacts(s string) bool      { return slices.Contains(Artifacts, s) }
func InPrimitiveTypes(s string) bool { return slices.Contains(PrimitiveTypes, s) }

// Reservation mirrors cargo_mobile2::reserved_names::Reservation.
type Reservation int

const (
	ReservationKeywords Reservation = iota
	ReservationWindows
	ReservationArtifacts
)

func (r Reservation) Error() string {
	switch r {
	case ReservationKeywords:
		return "identifier is a reserved keyword"
	case ReservationWindows:
		return "identifier uses a reserved windows keyword"
	case ReservationArtifacts:
		return "identifier uses a reserved artifact"
	default:
		return "reserved"
	}
}

// IsReserved mirrors cargo_mobile2::reserved_names::is_reserved.
func IsReserved(s string) (Reservation, bool) {
	if InKeywords(s) {
		return ReservationKeywords, true
	}
	if InWindows(s) {
		return ReservationWindows, true
	}
	if InArtifacts(s) {
		return ReservationArtifacts, true
	}
	return 0, false
}
