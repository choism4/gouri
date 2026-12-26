// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10, src/error/{mod,format,kind}.rs.

package clap

import (
	"slices"
	"strings"
)

// Kind is ErrorKind.
type Kind int

// The help and the version are errors too, as in clap: they end the parsing.
const (
	DisplayHelp Kind = iota + 1
	DisplayVersion
	argumentConflict
	noEquals
	invalidValue
	invalidSubcommand
	missingRequiredArgument
	invalidUTF8
	tooManyValues
	tooFewValues
	valueValidation
	wrongNumberOfValues
	unknownArgument
)

// Error is clap::Error. Its text is for people and has several lines.
type Error struct {
	Kind Kind
	text string
}

func (e *Error) Error() string { return e.text }

// Mismatch is where clap panics: the argument has values of another type than its action.
type Mismatch struct{ id string }

func (e *Mismatch) Error() string {
	return "Mismatch between definition and access of `" + e.id + "`."
}

// suggestion names what is similar to what was written.
type suggestion struct {
	context string
	names   []string
}

// failure is RichFormatter. text may have colours.
func (c *Command) failure(kind Kind, text string, close *suggestion, tips []string, usage *string) *Error {
	text = "\x1b[1m\x1b[31merror:\x1b[0m " + text
	if close != nil {
		text += "\n\n  " + valid("tip:")
		if len(close.names) == 1 {
			text += " a similar " + close.context + " exists: "
		} else {
			text += " some similar " + close.context + "s exist: "
		}
		for i, name := range close.names {
			if i > 0 {
				text += ", "
			}
			text += "'" + valid(name) + "'"
		}
	} else if len(tips) > 0 {
		text += "\n"
	}
	for _, tip := range tips {
		text += "\n  " + valid("tip:") + " " + tip
	}
	if usage != nil {
		text += "\n\n" + *usage
	}
	if !c.noHelp {
		text += "\n\nFor more information, try '" + literal("--help") + "'."
	}
	return &Error{kind, strip(text + "\n")}
}

// conflict is argument_conflict.
func (c *Command) conflict(a *Arg, others []*Arg, usage *string) *Error {
	text := "the argument '" + invalid(a.String()) + "' cannot be used "
	switch {
	case len(others) == 1 && others[0].String() == a.String():
		text += "multiple times"
	case len(others) == 1:
		text += "with '" + invalid(others[0].String()) + "'"
	default:
		text += "with:"
		for _, other := range others {
			text += "\n  " + invalid(other.String())
		}
	}
	return c.failure(argumentConflict, text, nil, nil, usage)
}

func (p *parser) invalidValue(value string, a *Arg, possible []string) *Error {
	text := "invalid value '" + invalid(value) + "' for '" + literal(a.String()) + "'"
	if value == "" {
		text = "a value is required for '" + invalid(a.String()) + "' but none was supplied"
	}
	if len(possible) > 0 {
		names := slices.Clone(possible)
		for i, name := range names {
			names[i] = valid(escape(name))
		}
		text += "\n  [possible values: " + strings.Join(names, ", ") + "]"
	}
	var close *suggestion
	if names := didYouMean(value, possible); len(names) > 0 {
		close = &suggestion{"value", names[len(names)-1:]}
	}
	return p.cmd.failure(invalidValue, text, close, nil, nil)
}

func (p *parser) tooMany(value string, a *Arg, used []string) *Error {
	return p.cmd.failure(tooManyValues, "unexpected value '"+invalid(value)+"' for '"+literal(a.String())+"' found; no more were expected",
		nil, nil, usage{cmd: p.cmd}.withTitle(used))
}

// Matches are the values that were found, ArgMatches.
type Matches struct{ m *matcher }

// Count is get_count: how often a flag was there.
func (m Matches) Count(id string) (uint8, error) {
	found := m.m.get(id)
	if found == nil || !found.counts {
		return 0, &Mismatch{id}
	}
	n := uint8(0)
	for _, c := range found.values[0] {
		n = n*10 + uint8(c-'0')
	}
	return n, nil
}

// Values is get_many::<String>. The argument is not there if ok is false.
func (m Matches) Values(id string) (values []string, ok bool, err error) {
	found := m.m.get(id)
	if found == nil {
		return nil, false, nil
	}
	if found.counts {
		return nil, false, &Mismatch{id}
	}
	return found.values, true, nil
}

// Subcommand is the subcommand that was used.
func (m Matches) Subcommand() (name string, matches Matches, ok bool) {
	return m.m.name, Matches{m.m.subcommand}, m.m.subcommand != nil
}
