// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10, src/output/usage.rs.

package clap

import (
	"maps"
	"slices"
	"strings"
)

// usage writes the line "Usage: ...". required is nil for the arguments that are always required.
type usage struct {
	cmd      *Command
	required idSet
}

func (u usage) requirements() idSet {
	if u.required == nil {
		return u.cmd.required()
	}
	return u.required
}

// withTitle is create_usage_with_title.
func (u usage) withTitle(used []string) *string {
	s := trimEnd(heading("Usage:") + " " + u.text(used))
	return &s
}

// withoutTitle is create_usage_no_title.
func (u usage) withoutTitle() string { return trimEnd(u.text(nil)) }

func (u usage) text(used []string) string {
	s := ""
	if name := u.cmd.usageNameOrName(); name != "" {
		s = literal(name) + " "
	}
	if len(used) == 0 && u.needsOptions() {
		s += "[OPTIONS] "
	}
	s += u.args(used)
	if len(used) == 0 && u.cmd.visibleSubcommands() {
		s += "[COMMAND]"
	}
	return s
}

func (u usage) needsOptions() bool {
	return slices.ContainsFunc(u.cmd.options(), func(a *Arg) bool {
		return !(a.Long != nil && (*a.Long == "help" || *a.Long == "version")) && !a.isBuiltin() && !a.Required
	})
}

// args is write_args.
func (u usage) args(incl []string) string {
	var ids []string
	for _, id := range u.requirements() {
		ids = append(append(ids, u.cmd.unrollRequires(func(r Requirement) bool { return r.Equals == nil }, id)...), id)
	}
	yes, no := true, false
	var options idSet
	positionals := map[uint]string{}
	for _, id := range append(ids, incl...) {
		if a := u.cmd.find(id); a == nil {
			continue
		} else if a.Index != nil {
			positionals[*a.Index] = a.stylized(&yes)
		} else {
			options.insert(a.stylized(&yes))
		}
	}
	for _, a := range u.cmd.positionals() {
		if _, ok := positionals[*a.Index]; !ok {
			positionals[*a.Index] = a.stylized(&no)
		}
	}
	var s strings.Builder
	for _, a := range append(options, inOrder(positionals)...) {
		s.WriteString(a + " ")
	}
	return s.String()
}

func inOrder(positionals map[uint]string) []string {
	var all []string
	for _, i := range slices.Sorted(maps.Keys(positionals)) {
		all = append(all, positionals[i])
	}
	return all
}

// requiredFrom is get_required_usage_from: the arguments that are required and not there.
func (u usage) requiredFrom(incl []string, m *matcher) []string {
	var ids []string
	for _, id := range u.requirements() {
		relevant := func(r Requirement) bool { return r.Equals == nil || m != nil && m.explicit(id, r.Equals) }
		ids = append(append(ids, u.cmd.unrollRequires(relevant, id)...), id)
	}
	yes := true
	var options idSet
	positionals := map[uint]string{}
	for _, id := range append(ids, incl...) {
		if a := u.cmd.find(id); a == nil || m != nil && m.explicit(id, nil) {
			continue
		} else if a.Index != nil {
			positionals[*a.Index] = a.stylized(&yes)
		} else {
			options.insert(a.stylized(&yes))
		}
	}
	all := append([]string(options), inOrder(positionals)...)
	for i := range all {
		all[i] = strip(all[i])
	}
	return all
}
