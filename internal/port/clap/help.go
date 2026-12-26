// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10, src/output/{help,help_template}.rs.

package clap

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	tab       = "  "
	shortSize = 4   // of "-x, "
	termWidth = 100 // clap asks the terminal only with a feature that the plugin has not
)

// helpError is help_err.
func (c *Command) helpError(long bool) *Error {
	return &Error{DisplayHelp, strip(c.help(long && c.longHelpExists))}
}

// help is write_help with the default template.
func (c *Command) help(long bool) string {
	h := helpText{c, long}
	s := ""
	if c.beforeHelp != nil {
		s += lines(*c.beforeHelp) + "\n\n"
	}
	about := c.about
	if long && c.longAbout != nil {
		about = c.longAbout
	}
	if about != nil {
		s += lines(*about) + "\n"
	}
	s += "\n" + heading("Usage:") + " " + usage{cmd: c}.withoutTitle()
	if c.visibleSubcommands() || len(c.args) > 0 {
		s += "\n\n" + h.arguments()
	}
	if c.afterHelp != nil {
		s += "\n\n" + lines(*c.afterHelp)
	}
	if first, rest, ok := strings.Cut(s, "\n"); ok && strings.TrimSpace(first) == "" {
		s = rest
	}
	return trimEnd(s) + "\n"
}

func lines(s string) string { return strings.ReplaceAll(s, "{n}", "\n") }

type helpText struct {
	cmd  *Command
	long bool
}

// arguments is write_all_args.
func (h helpText) arguments() string {
	var parts []string
	if h.cmd.visibleSubcommands() {
		parts = append(parts, heading("Commands:")+"\n"+h.subcommands())
	}
	if all := h.cmd.positionals(); len(all) > 0 {
		parts = append(parts, heading("Arguments:")+"\n"+h.args(all, func(a *Arg) sortKey { return sortKey{uint64(*a.Index), ""} }))
	}
	if all := h.cmd.options(); len(all) > 0 {
		parts = append(parts, heading("Options:")+"\n"+h.args(all, optionKey))
	}
	return strings.Join(parts, "\n\n")
}

type sortKey struct {
	order uint64
	name  string
}

func optionKey(a *Arg) sortKey {
	name := ""
	if a.Short == nil {
		name = *a.Long
	} else if r := *a.Short; 'a' <= r && r <= 'z' {
		name = string(r) + "0"
	} else if 'A' <= r && r <= 'Z' {
		name = string(r+'a'-'A') + "1"
	} else {
		name = string(r) + "1"
	}
	return sortKey{uint64(displayOrder(a.order)), name}
}

// sorted is a BTreeMap: of two values with one key it has the last.
func sorted[K comparable, T any](all []T, key func(T) K, compare func(a, b K) int) []T {
	byKey := map[K]T{}
	var keys []K
	for _, v := range all {
		k := key(v)
		if _, ok := byKey[k]; !ok {
			keys = append(keys, k)
		}
		byKey[k] = v
	}
	slices.SortFunc(keys, compare)
	values := make([]T, len(keys))
	for i, k := range keys {
		values[i] = byKey[k]
	}
	return values
}

func compareKeys(a, b sortKey) int {
	return cmp.Or(cmp.Compare(a.order, b.order), cmp.Compare(a.name, b.name))
}

// args is write_args.
func (h helpText) args(all []*Arg, key func(*Arg) sortKey) string {
	longest := 2
	for _, a := range all {
		width := displayWidth(a.String())
		if a.Long != nil {
			width += shortSize
		}
		longest = max(longest, width)
	}
	nextLine := slices.ContainsFunc(all, func(a *Arg) bool {
		about := a.Help
		if about == nil {
			about = a.LongHelp
		}
		return h.long || wraps(about, h.values(a), longest)
	})
	between := "\n"
	if nextLine && h.long {
		between = "\n\n"
	}
	var parts []string
	for _, a := range sorted(all, key, compareKeys) {
		parts = append(parts, h.arg(a, nextLine, longest))
	}
	return strings.Join(parts, between)
}

// wraps is the last part of arg_next_line_help: whether the description has no room beside the names.
func wraps(about *string, values string, longest int) bool {
	width := displayWidth(values)
	if about != nil {
		width += displayWidth(strip(*about))
	}
	taken := longest + 2*len(tab)
	return termWidth >= taken && float32(taken)/termWidth > 0.40 && width > termWidth-taken
}

// arg is write_arg.
func (h helpText) arg(a *Arg, nextLine bool, longest int) string {
	s := tab
	if a.Long != nil {
		if a.Short != nil {
			s += literal("-"+string(*a.Short)) + ", "
		} else {
			s += "    "
		}
		s += literal("--" + *a.Long)
	}
	s += a.suffix(nil)
	if !h.long && !nextLine {
		padding := longest + len(tab) - displayWidth(a.String())
		if !a.positional() {
			padding -= shortSize
		}
		s += strings.Repeat(" ", padding)
	}
	about := a.Help
	if h.long && a.LongHelp != nil || about == nil {
		about = a.LongHelp
	}
	return s + h.description(about, h.values(a), nextLine, longest, true)
}

// description is help.
func (h helpText) description(about *string, values string, nextLine bool, longest int, arg bool) string {
	s, indent := "", longest+2*len(tab)
	if nextLine {
		s, indent = "\n          ", 10
	}
	text := ""
	if about != nil {
		text = lines(*about)
	}
	if values != "" {
		if h.long && arg {
			if text != "" {
				text += "\n\n"
			}
		} else if text != "" {
			text += " "
		}
		text += values
	}
	return s + strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", indent))
}

// values is spec_vals: the default and the possible values.
func (h helpText) values(a *Arg) string {
	var parts []string
	if value, ok := a.defaultValue(); ok && a.takesValue() {
		parts = append(parts, "[default: "+value+"]")
	}
	if possible := a.possibleCLI(); len(possible) > 0 {
		names := make([]string, len(possible))
		for i, name := range possible {
			names[i] = escape(name)
		}
		parts = append(parts, "[possible values: "+strings.Join(names, ", ")+"]")
	}
	if h.long {
		return strings.Join(parts, "\n")
	}
	return strings.Join(parts, " ")
}

// subcommands is write_subcommands.
func (h helpText) subcommands() string {
	longest := 2
	for _, c := range h.cmd.subcommands {
		longest = max(longest, displayWidth(strip(literal(c.name))))
	}
	nextLine := slices.ContainsFunc(h.cmd.subcommands, func(c *Command) bool { return wraps(c.firstAbout(), "", longest) })
	var parts []string
	for _, c := range sorted(h.cmd.subcommands,
		func(c *Command) sortKey { return sortKey{uint64(displayOrder(c.order)), literal(c.name)} }, compareKeys) {
		name := tab + literal(c.name)
		if !nextLine {
			name += fmt.Sprintf("%*s", longest+len(tab)-displayWidth(strip(literal(c.name))), "")
		}
		parts = append(parts, name+h.description(c.firstAbout(), "", nextLine, longest, false))
	}
	return strings.Join(parts, "\n")
}

func (c *Command) firstAbout() *string {
	if c.about == nil {
		return c.longAbout
	}
	return c.about
}
