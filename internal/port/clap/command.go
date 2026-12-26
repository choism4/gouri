// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10: src/builder/{command,arg,range,action}.rs, src/mkeymap.rs and src/util/graph.rs.

// Package clap is the part of crate clap 4.6.10 that tauri-plugin-cli can reach: options, positional arguments,
// subcommands, their conditions, and all texts. What the plugin cannot ask for is not here, such as groups, aliases,
// defaults, colours on a terminal and values that start with a hyphen.
package clap

import (
	"math"
	"slices"
	"strings"
)

// Action is ArgAction: what an argument does.
type Action int

// The actions of the plugin, and those of --help and --version.
const (
	Set Action = iota
	Append
	Count
	help
	version
)

// ValueRange is the number of values that an argument takes at a time.
type ValueRange struct{ Min, Max uint }

func (r ValueRange) multiple() bool { return r.Min != r.Max || r.Min > 1 }

// Requirement is another argument that has to be there, in the case of Equals only with this value.
type Requirement struct {
	Equals *string
	ID     string
}

// Arg is an argument. One without Long and Short is positional and has an Index.
type Arg struct {
	ID                string
	Short             *rune
	Long              *string
	Help, LongHelp    *string
	Action            Action
	NumArgs           *ValueRange
	PossibleValues    *[]string
	Required, Global  bool
	RequireEquals     bool
	Index             *uint
	Conflicts         []string
	Requires          []Requirement
	RequiredIfEq      [][2]string // an argument and its value
	RequiredUnless    []string
	RequiredUnlessAll []string

	valueName string
	order     *int
	counts    bool // the values are numbers
}

// Command is a program or one of its subcommands.
type Command struct {
	name                  string
	about, longAbout      *string
	beforeHelp, afterHelp *string
	args                  []*Arg
	subcommands           []*Command

	binName, usageName *string
	order              *int
	nextOrder          int
	noVersion, noHelp  bool
	noHelpCommand      bool
	longHelpExists     bool
	built              bool
	keys               []key
}

// key is a way to name an argument on the command line.
type key struct {
	short *rune
	long  *string
	index *uint
	arg   *Arg
}

// NewCommand is Command::new with a version.
func NewCommand(name string) *Command { return &Command{name: name} }

// About is the description of the command.
func (c *Command) About(text string) { c.about = &text }

// LongAbout is the description for --help.
func (c *Command) LongAbout(text string) { c.longAbout = &text }

// BeforeHelp is written before the help.
func (c *Command) BeforeHelp(text string) { c.beforeHelp = &text }

// AfterHelp is written after the help.
func (c *Command) AfterHelp(text string) { c.afterHelp = &text }

// Arg adds an argument.
func (c *Command) Arg(a Arg) {
	if !a.positional() {
		order := c.nextOrder
		a.order = &order
		c.nextOrder++
	}
	c.args = append(c.args, &a)
}

// Subcommand adds a subcommand.
func (c *Command) Subcommand(sub *Command) {
	order := c.nextOrder
	sub.order = &order
	c.nextOrder++
	c.subcommands = append(c.subcommands, sub)
}

func displayOrder(order *int) int {
	if order == nil {
		return 999
	}
	return *order
}

func (a *Arg) positional() bool     { return a.Long == nil && a.Short == nil }
func (a *Arg) takesValue() bool     { return a.NumArgs == nil || a.NumArgs.Max != 0 }
func (a *Arg) multipleValues() bool { return a.NumArgs != nil && a.NumArgs.multiple() }
func (a *Arg) multiple() bool       { return a.multipleValues() || a.Action == Append }
func (a *Arg) isBuiltin() bool      { return a.Action == help || a.Action == version }
func (a *Arg) possibleCLI() []string { // get_possible_values
	if !a.takesValue() || a.PossibleValues == nil {
		return nil
	}
	return *a.PossibleValues
}

func (a *Arg) build() {
	a.counts = a.Action == Count && a.PossibleValues == nil
	if a.NumArgs == nil {
		a.NumArgs = &ValueRange{1, 1}
		if a.Action != Set && a.Action != Append {
			a.NumArgs = &ValueRange{}
		}
	}
}

// defaultValue is that of the action. The plugin has no other.
func (a *Arg) defaultValue() (string, bool) { return "0", a.Action == Count }

// String is the argument as in a text for people, without colours.
func (a *Arg) String() string { return strip(a.stylized(nil)) }

func (a *Arg) stylized(required *bool) string {
	if a.Long == nil {
		return a.suffix(required)
	}
	return literal("--"+*a.Long) + a.suffix(required)
}

// suffix is stylize_arg_suffix.
func (a *Arg) suffix(required *bool) string {
	s, end := "", ""
	if a.takesValue() && !a.positional() {
		optional := a.NumArgs != nil && a.NumArgs.Min == 0
		switch {
		case a.RequireEquals && optional:
			s, end = "[=", "]"
		case a.RequireEquals:
			s = literal("=")
		case optional:
			s, end = " [", "]"
		default:
			s = " "
		}
	}
	if a.takesValue() || a.positional() {
		if required == nil {
			required = &a.Required
		}
		s += a.renderValue(*required)
	} else if a.Action == Count {
		s += "..."
	}
	return s + end
}

func (a *Arg) renderValue(required bool) string {
	n := ValueRange{1, 1}
	if a.NumArgs != nil {
		n = *a.NumArgs
	}
	name := a.ID
	if a.valueName != "" {
		name = a.valueName
	}
	names := make([]string, max(n.Min, 1))
	for i := range names {
		pastMin := n.Min <= uint(i)
		if a.positional() && (!required || pastMin) || !a.positional() && n.Min != 0 && pastMin {
			names[i] = "[" + name + "]"
		} else {
			names[i] = "<" + name + ">"
		}
	}
	s := strings.Join(names, " ")
	if uint(len(names)) < n.Max || a.positional() && a.Action == Append {
		s += "..."
	}
	return s
}

func (c *Command) find(id string) *Arg {
	for _, a := range c.args {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (c *Command) findSubcommand(name string) *Command {
	for _, s := range c.subcommands {
		if s.name == name {
			return s
		}
	}
	return nil
}

func (c *Command) byLong(name string) *Arg {
	for _, k := range c.keys {
		if k.long != nil && *k.long == name {
			return k.arg
		}
	}
	return nil
}

func (c *Command) byShort(name rune) *Arg {
	for _, k := range c.keys {
		if k.short != nil && *k.short == name {
			return k.arg
		}
	}
	return nil
}

func (c *Command) byIndex(index uint) *Arg {
	for _, k := range c.keys {
		if k.index != nil && *k.index == index {
			return k.arg
		}
	}
	return nil
}

func (c *Command) longs() []string {
	var names []string
	for _, k := range c.keys {
		if k.long != nil {
			names = append(names, *k.long)
		}
	}
	return names
}

func (c *Command) subcommandNames() []string {
	names := make([]string, len(c.subcommands))
	for i, s := range c.subcommands {
		names[i] = s.name
	}
	return names
}

func (c *Command) positionals() []*Arg {
	return slices.DeleteFunc(slices.Clone(c.args), func(a *Arg) bool { return !a.positional() })
}

func (c *Command) options() []*Arg { return slices.DeleteFunc(slices.Clone(c.args), (*Arg).positional) }

func (c *Command) visibleSubcommands() bool {
	return slices.ContainsFunc(c.subcommands, func(s *Command) bool { return s.name != "help" })
}

func (c *Command) binNameOrName() string {
	if c.binName != nil {
		return *c.binName
	}
	return c.name
}

func (c *Command) usageNameOrName() string {
	if c.usageName != nil {
		return *c.usageName
	}
	return c.binNameOrName()
}

// build is _build_self: the arguments and the subcommand that clap adds, the global arguments, and the keys.
func (c *Command) build() {
	if c.built {
		return
	}
	c.built = true
	if len(c.subcommands) == 0 {
		c.noHelpCommand = true
	}
	c.addHelpAndVersion()
	for _, s := range c.subcommands {
		if s.name == "help" && !c.noHelpCommand {
			continue
		}
		for _, a := range c.args {
			if a.Global && s.find(a.ID) == nil {
				global := *a
				s.args = append(s.args, &global)
			}
		}
	}
	next := uint(1)
	for _, a := range c.args {
		a.build()
		if a.positional() && a.Index == nil {
			index := next
			a.Index = &index
			next++
		}
	}
	for _, a := range c.args {
		if a.Index != nil {
			c.keys = append(c.keys, key{index: a.Index, arg: a})
			continue
		}
		if a.Short != nil {
			c.keys = append(c.keys, key{short: a.Short, arg: a})
		}
		if a.Long != nil {
			c.keys = append(c.keys, key{long: a.Long, arg: a})
		}
	}
}

func option(id string, short rune, action Action, text string) *Arg {
	return &Arg{ID: id, Long: &id, Short: &short, Action: action, Help: &text}
}

// addHelpAndVersion is _check_help_and_version.
func (c *Command) addHelpAndVersion() {
	c.longHelpExists = c.longAbout != nil || slices.ContainsFunc(c.args, func(a *Arg) bool { return a.LongHelp != nil })
	if !c.noHelp {
		a := option("help", 'h', help, "Print help")
		if c.longHelpExists {
			short, long := "Print help (see more with '--help')", "Print help (see a summary with '-h')"
			a.Help, a.LongHelp = &short, &long
		}
		c.args = append(c.args, a)
	}
	if !c.noVersion {
		c.args = append(c.args, option("version", 'V', version, "Print version"))
	}
	if !c.noHelpCommand {
		sub := NewCommand("help")
		sub.About("Print this message or the help of the given subcommand(s)")
		text := "Print help for the subcommand(s)"
		sub.Arg(Arg{ID: "subcommand", Action: Append, NumArgs: &ValueRange{0, math.MaxUint}, valueName: "COMMAND", Help: &text})
		sub.noHelp, sub.noVersion = true, true
		c.subcommands = append(c.subcommands, sub)
	}
}

// buildSubcommand is _build_subcommand.
func (c *Command) buildSubcommand(name string) *Command {
	between := " "
	for _, s := range (usage{cmd: c}).requiredFrom(nil, nil) {
		between += s + " "
	}
	sub := c.findSubcommand(name)
	usageName, binName := sub.name, sub.name
	if c.binName != nil {
		usageName, binName = *c.binName+between+sub.name, *c.binName+" "+sub.name
	}
	sub.usageName, sub.binName = &usageName, &binName
	sub.build()
	return sub
}

// idSet is what is left of ChildGraph and FlatSet: each value once, in the order of the first.
type idSet []string

func (s *idSet) insert(id string) {
	if !slices.Contains(*s, id) {
		*s = append(*s, id)
	}
}

// required is required_graph.
func (c *Command) required() idSet {
	var ids idSet
	for _, a := range c.args {
		if a.Required {
			ids.insert(a.ID)
		}
	}
	return ids
}

// unrollRequires is unroll_arg_requires: what an argument requires, and what that requires.
func (c *Command) unrollRequires(relevant func(Requirement) bool, id string) []string {
	var done, ids []string
	for next := []string{id}; len(next) > 0; {
		id := next[len(next)-1]
		next = next[:len(next)-1]
		if slices.Contains(done, id) {
			continue
		}
		done = append(done, id)
		a := c.find(id)
		if a == nil {
			continue
		}
		for _, r := range a.Requires {
			if !relevant(r) {
				continue
			}
			if other := c.find(r.ID); other != nil && len(other.Requires) > 0 {
				next = append(next, r.ID)
			}
			ids = append(ids, r.ID)
		}
	}
	return ids
}
