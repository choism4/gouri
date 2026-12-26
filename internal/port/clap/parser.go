// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10 (src/parser/{parser,arg_matcher}.rs, src/parser/matches/*.rs,
// src/builder/value_parser.rs) and clap_lex 1.1.0.

package clap

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/rustpath"
)

// source says where a value is from. A later one counts more.
type source int

const (
	byDefault source = iota
	commandLine
)

// matched is what was found for one argument. The values of a count are also its numbers as text.
type matched struct {
	id     string
	source source
	counts bool
	values []string
}

type matcher struct {
	args       []*matched
	subcommand *matcher
	name       string // of the subcommand

	pending       string // the id of the argument that pendingValues are for
	waiting       bool
	pendingValues []string
}

func (m *matcher) get(id string) *matched {
	for _, a := range m.args {
		if a.id == id {
			return a
		}
	}
	return nil
}

func (m *matcher) set(a *matched) {
	if i := slices.IndexFunc(m.args, func(old *matched) bool { return old.id == a.id }); i >= 0 {
		m.args[i] = a
	} else {
		m.args = append(m.args, a)
	}
}

func (m *matcher) remove(id string) bool {
	n := len(m.args)
	m.args = slices.DeleteFunc(m.args, func(a *matched) bool { return a.id == id })
	return len(m.args) < n
}

func (a *matched) explicit(equals *string) bool {
	return a.source == commandLine && (equals == nil || slices.Contains(a.values, *equals))
}

// explicit is check_explicit: the argument is on the command line, and with this value if equals is not nil.
func (m *matcher) explicit(id string, equals *string) bool {
	a := m.get(id)
	return a != nil && a.explicit(equals)
}

// used are the arguments on the command line.
func (m *matcher) used() []string {
	var ids []string
	for _, a := range m.args {
		if a.explicit(nil) {
			ids = append(ids, a.id)
		}
	}
	return ids
}

func (m *matcher) start(a *Arg, from source) *matched {
	found := m.get(a.ID)
	if found == nil {
		found = &matched{id: a.ID, counts: a.counts}
		m.args = append(m.args, found)
	}
	found.source = max(found.source, from)
	return found
}

type parser struct {
	cmd  *Command
	args []string // what is left
	m    *matcher
}

// Parse is try_get_matches_from: args begins with the name of the program.
func (c *Command) Parse(args []string) (*Matches, error) {
	if len(args) > 0 {
		if name, ok := rustpath.Host.FileName(args[0]); ok && utf8.ValidString(name) && c.binName == nil {
			c.binName = &name
		}
		args = args[1:]
	}
	c.build()
	p := parser{cmd: c, args: args, m: &matcher{}}
	if err := p.run(); err != nil {
		return nil, err
	}
	var global []string
	for cmd, m := c, p.m; ; cmd, m = cmd.findSubcommand(m.name), m.subcommand {
		for _, a := range cmd.args {
			if a.Global {
				global = append(global, a.ID)
			}
		}
		if m.subcommand == nil {
			break
		}
	}
	p.m.propagateGlobals(global)
	return &Matches{p.m}, nil
}

// propagateGlobals gives the values of global arguments to every command that was used.
func (m *matcher) propagateGlobals(ids []string) {
	var values matcher
	for at := m; at != nil; at = at.subcommand {
		for _, id := range ids {
			if own, before := at.get(id), values.get(id); own != nil && (before == nil || before.source <= own.source) {
				values.set(own)
			}
		}
	}
	for ; m != nil; m = m.subcommand {
		for _, v := range values.args {
			m.set(v)
		}
	}
}

// run is get_matches_with.
func (p *parser) run() error {
	if err := p.parse(); err != nil {
		return err
	}
	if err := p.resolvePending(); err != nil {
		return err
	}
	for _, a := range p.cmd.args {
		if value, ok := a.defaultValue(); ok && p.m.get(a.ID) == nil {
			if err := p.store(a, []string{value}, byDefault); err != nil {
				return err
			}
		}
	}
	return p.validate()
}

func (p *parser) usage() *string { return usage{cmd: p.cmd}.withTitle(nil) }

func isLong(arg string) bool { return strings.HasPrefix(arg, "--") && arg != "--" }
func isShort(arg string) bool {
	return strings.HasPrefix(arg, "-") && arg != "-" && !strings.HasPrefix(arg, "--")
}

func lossy(s string) string { return strings.ToValidUTF8(s, "\ufffd") }

func (p *parser) subcommandNamed(arg string) *Command {
	if !utf8.ValidString(arg) {
		return nil
	}
	return p.cmd.findSubcommand(arg)
}

func (p *parser) parse() error {
	position, trailing := uint(1), false
	// inside is the argument that takes the next values: an option, or a positional argument.
	var inside *Arg
	positionals := p.cmd.positionals()
	for len(p.args) > 0 {
		arg := p.args[0]
		p.args = p.args[1:]
		if !trailing {
			if inside == nil {
				if sub := p.subcommandNamed(arg); sub != nil {
					if sub.name == "help" && !p.cmd.noHelpCommand {
						return p.helpSubcommand()
					}
					return p.subcommand(sub.name)
				}
			}
			if arg == "--" {
				trailing = true
				continue
			}
			if isLong(arg) || isShort(arg) {
				parse := p.short
				if isLong(arg) {
					parse = p.long
				}
				var err error
				if inside, err = parse(arg); err != nil {
					return err
				}
				continue
			}
			if inside != nil && !inside.positional() {
				p.m.pendingValues = append(p.m.pendingValues, arg)
				if uint(len(p.m.pendingValues)) >= inside.NumArgs.Max {
					inside = nil
				}
				continue
			}
		}
		// The last but one waits if there may be several values, and gets this one if it is the only one left.
		if position+1 == uint(len(positionals)) && slices.ContainsFunc(positionals, func(a *Arg) bool {
			return a.multiple() && *a.Index != uint(len(positionals))
		}) {
			skip := true
			if len(p.args) > 0 && slices.ContainsFunc(positionals, func(a *Arg) bool { return *a.Index == position }) {
				next := p.args[0]
				skip = isLong(next) || isShort(next) || p.subcommandNamed(next) != nil
			}
			if skip {
				position++
			}
		}
		a := p.cmd.byIndex(position)
		if a == nil {
			return p.unexpected(arg, trailing)
		}
		if !p.m.waiting || p.m.pending != a.ID || !a.multipleValues() {
			if err := p.resolvePending(); err != nil {
				return err
			}
		}
		p.m.pending, p.m.waiting = a.ID, true
		p.m.pendingValues = append(p.m.pendingValues, arg)
		inside = a
		if !a.multiple() {
			position++
			inside = nil
		}
	}
	return nil
}

// unexpected is match_arg_error.
func (p *parser) unexpected(arg string, trailing bool) error {
	if trailing && p.subcommandNamed(arg) != nil {
		return p.cmd.failure(unknownArgument, "unexpected argument '"+invalid(arg)+"' found", nil,
			[]string{"subcommand '" + valid(arg) + "' exists; to use it, remove the '" + invalid("--") + "' before it"}, p.usage())
	}
	arg = lossy(arg)
	if len(p.cmd.subcommands) > 0 {
		if close := didYouMean(arg, p.cmd.subcommandNames()); len(close) > 0 {
			return p.cmd.failure(invalidSubcommand, "unrecognized subcommand '"+invalid(arg)+"'",
				&suggestion{"subcommand", close}, nil, p.usage())
		}
		if len(p.cmd.positionals()) == 0 {
			return p.cmd.unrecognizedSubcommand(arg)
		}
	}
	return p.unknown(arg, nil, false, p.usage())
}

func (c *Command) unrecognizedSubcommand(name string) error {
	return c.failure(invalidSubcommand, "unrecognized subcommand '"+invalid(name)+"'", nil, nil, usage{cmd: c}.withTitle(nil))
}

// helpSubcommand is parse_help_subcommand.
func (p *parser) helpSubcommand() error {
	c := p.cmd
	for _, name := range p.args {
		if c.findSubcommand(name) == nil {
			return c.unrecognizedSubcommand(lossy(name))
		}
		c = c.buildSubcommand(name)
	}
	return c.helpError(true)
}

func (p *parser) subcommand(name string) error {
	sub := parser{cmd: p.cmd.buildSubcommand(name), args: p.args, m: &matcher{}}
	p.args = nil
	if err := sub.run(); err != nil {
		return err
	}
	p.m.subcommand, p.m.name = sub.m, name
	return nil
}

// long is parse_long_arg. It returns the option that takes the next values.
func (p *parser) long(arg string) (*Arg, error) {
	name, value, attached := strings.Cut(arg[2:], "=")
	var a *Arg
	if utf8.ValidString(name) {
		a = p.cmd.byLong(name)
	}
	switch {
	case a == nil:
		_ = p.resolvePending()
		return nil, p.unknownLong(lossy(name))
	case a.takesValue():
		var attachedValue *string
		if attached {
			attachedValue = &value
		}
		inside, _, err := p.optionValue(a, attachedValue, attached, true)
		return inside, err
	case attached:
		required := p.cmd.required()
		used := slices.DeleteFunc(p.m.used(), func(id string) bool { return slices.Contains(required, id) })
		return nil, p.tooMany(lossy(value), a, append(used, a.ID))
	}
	return nil, p.react(a, nil, true)
}

// short is parse_short_arg.
func (p *parser) short(arg string) (*Arg, error) {
	for rest := arg[1:]; rest != ""; {
		r, size := utf8.DecodeRuneInString(rest)
		if r == utf8.RuneError && size == 1 {
			_ = p.resolvePending()
			return nil, p.unknownShort("-" + lossy(rest))
		}
		rest = rest[size:]
		a := p.cmd.byShort(r)
		if a == nil {
			_ = p.resolvePending()
			return nil, p.unknownShort("-" + string(r))
		}
		if !a.takesValue() {
			if err := p.react(a, nil, false); err != nil {
				return nil, err
			}
			continue
		}
		var value *string
		equals := false
		if rest != "" {
			v := rest
			v, equals = strings.CutPrefix(v, "=")
			value = &v
		}
		inside, consumed, err := p.optionValue(a, value, equals, false)
		if err != nil || consumed {
			return inside, err
		}
	}
	return nil, nil
}

// optionValue is parse_opt_value. The value is not consumed if it only may follow an equals sign.
func (p *parser) optionValue(a *Arg, value *string, equals, long bool) (inside *Arg, consumed bool, err error) {
	switch {
	case a.RequireEquals && !equals:
		if a.NumArgs.Min != 0 {
			_ = p.resolvePending()
			return nil, true, p.cmd.failure(noEquals, "equal sign is needed when assigning values to '"+invalid(a.String())+"'", nil, nil, p.usage())
		}
		return nil, value == nil, p.react(a, nil, long)
	case value != nil:
		return nil, true, p.react(a, []string{*value}, long)
	}
	if err := p.resolvePending(); err != nil {
		return nil, true, err
	}
	p.m.pending, p.m.waiting = a.ID, true
	return a, true, nil
}

func (p *parser) resolvePending() error {
	if !p.m.waiting {
		return nil
	}
	values := p.m.pendingValues
	p.m.waiting, p.m.pendingValues = false, nil
	return p.react(p.cmd.find(p.m.pending), values, true)
}

// react does what the argument is for. long is about the help, which --help writes with more text than -h.
func (p *parser) react(a *Arg, values []string, long bool) error {
	if err := p.resolvePending(); err != nil {
		return err
	}
	if err := p.checkNumber(a, values); err != nil {
		return err
	}
	switch a.Action {
	case help:
		return p.cmd.helpError(long)
	case version:
		return &Error{Kind: DisplayVersion}
	}
	return p.store(a, values, commandLine)
}

func (p *parser) store(a *Arg, values []string, from source) error {
	switch a.Action {
	case Set:
		if p.m.remove(a.ID) {
			return p.cmd.conflict(a, []*Arg{a}, p.usage())
		}
	case Count:
		if len(values) == 0 {
			n := uint64(0)
			if old := p.m.get(a.ID); old != nil {
				if !old.counts {
					return &Mismatch{a.ID}
				}
				n, _ = strconv.ParseUint(old.values[0], 10, 8)
			}
			values = []string{strconv.FormatUint(min(n+1, math.MaxUint8), 10)}
		}
		p.m.remove(a.ID)
	}
	found := p.m.start(a, from)
	for _, v := range values {
		if err := p.checkValue(a, v); err != nil {
			return err
		}
		if a.counts {
			n, _ := strconv.ParseInt(v, 10, 64)
			v = strconv.FormatInt(n, 10)
		}
		found.values = append(found.values, v)
	}
	return nil
}

// checkNumber is verify_num_args.
func (p *parser) checkNumber(a *Arg, values []string) error {
	n, want := uint(len(values)), *a.NumArgs
	number := func(n uint) string { return strconv.FormatUint(uint64(n), 10) }
	provided := " was provided"
	if n > 1 {
		provided = " were provided"
	}
	switch {
	case want.Min > 0 && n == 0:
		return p.invalidValue("", a, a.possibleCLI())
	case want.Min == want.Max && n != want.Min:
		return p.cmd.failure(wrongNumberOfValues, valid(number(want.Min))+" values required for '"+literal(a.String())+"' but "+
			invalid(number(n))+provided, nil, nil, p.usage())
	case n < want.Min:
		return p.cmd.failure(tooFewValues, valid(number(want.Min))+" values required by '"+literal(a.String())+"'; only "+
			invalid(number(n))+provided, nil, nil, p.usage())
	case n > want.Max:
		return p.tooMany(lossy(values[n-1]), a, nil)
	}
	return nil
}

// checkValue is the parser of the argument for its values.
func (p *parser) checkValue(a *Arg, value string) error {
	if !utf8.ValidString(value) {
		return p.cmd.failure(invalidUTF8, "invalid UTF-8 was detected in one or more arguments", nil, nil, p.usage())
	}
	switch {
	case a.PossibleValues != nil:
		if !slices.Contains(*a.PossibleValues, value) {
			return p.invalidValue(value, a, *a.PossibleValues)
		}
	case a.counts:
		if why := notAByte(value); why != "" {
			return p.cmd.failure(valueValidation, "invalid value '"+invalid(value)+"' for '"+literal(a.String())+"': "+why, nil, nil, nil)
		}
	}
	return nil
}

// notAByte says why a text is no number from 0 to 255, as the parser of an i64 in Rust and the range of clap do.
func notAByte(s string) string {
	if s == "" {
		return "cannot parse integer from empty string"
	}
	digits := s
	if len(s) > 1 && (s[0] == '-' || s[0] == '+') {
		digits = s[1:]
	}
	if strings.Trim(digits, "0123456789") != "" {
		return "invalid digit found in string"
	}
	n, err := strconv.ParseInt(s, 10, 64)
	switch {
	case err != nil && s[0] == '-':
		return "number too small to fit in target type"
	case err != nil:
		return "number too large to fit in target type"
	case n < 0 || n > math.MaxUint8:
		return strconv.FormatInt(n, 10) + " is not in 0..=255"
	}
	return ""
}

func (p *parser) unknownShort(arg string) error {
	return p.unknown(arg, nil, len(p.cmd.positionals()) > 0, p.usage())
}

func (p *parser) unknown(arg string, close *suggestion, mayBeValue bool, usage *string) error {
	var tips []string
	if mayBeValue {
		tips = append(tips, "to pass '"+invalid(arg)+"' as a value, use '"+valid("-- "+arg)+"'")
	}
	return p.cmd.failure(unknownArgument, "unexpected argument '"+invalid(arg)+"' found", close, tips, usage)
}

// unknownLong is did_you_mean_error.
func (p *parser) unknownLong(name string) error {
	flag, sub := p.closeFlag(name)
	if flag != nil {
		if a := p.cmd.byLong(*flag); a != nil {
			p.m.start(a, commandLine)
		}
	}
	used := slices.DeleteFunc(p.m.used(), func(id string) bool { return p.cmd.find(id) == nil })
	line := usage{cmd: p.cmd}.withTitle(used)
	switch {
	case flag == nil:
		return p.unknown("--"+name, nil, len(p.cmd.positionals()) > 0, line)
	case sub == "":
		return p.unknown("--"+name, &suggestion{"argument", []string{"--" + *flag}}, false, line)
	}
	return p.cmd.failure(unknownArgument, "unexpected argument '"+invalid("--"+name)+"' found", nil,
		[]string{"'" + valid(sub+" --"+*flag) + "' exists"}, line)
}

// closeFlag is did_you_mean_flag: a similar option of this command, or of the first subcommand in what is left.
func (p *parser) closeFlag(name string) (flag *string, subcommand string) {
	if close := didYouMean(name, p.cmd.longs()); len(close) > 0 {
		return &close[len(close)-1], ""
	}
	first := len(p.args)
	for _, sub := range p.cmd.subcommands {
		sub.build()
		if close := didYouMean(name, sub.longs()); len(close) > 0 {
			if i := slices.Index(p.args, sub.name); i >= 0 && i < first {
				first, flag, subcommand = i, &close[len(close)-1], sub.name
			}
		}
	}
	return flag, subcommand
}
