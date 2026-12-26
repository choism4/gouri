// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10, src/parser/validator.rs.

package clap

import "slices"

// validate looks at the arguments that exclude or require others.
func (p *parser) validate() error {
	used := p.m.used()
	for _, id := range used {
		if others := p.conflicts(id, used); len(others) > 0 {
			return p.conflictError(id, others)
		}
	}
	return p.validateRequired(used)
}

// conflicts is gather_conflicts: what is used and cannot be with id.
func (p *parser) conflicts(id string, used []string) []string {
	var others idSet
	for _, other := range used {
		if other != id && (slices.Contains(p.cmd.find(id).Conflicts, other) || slices.Contains(p.cmd.find(other).Conflicts, id)) {
			others.insert(other)
		}
	}
	return others
}

func (p *parser) conflictError(id string, others []string) error {
	var args []*Arg
	for _, other := range others {
		args = append(args, p.cmd.find(other))
	}
	rest := slices.DeleteFunc(p.m.used(), func(id string) bool { return slices.Contains(others, id) })
	var shown []string
	for _, id := range rest {
		for _, r := range p.cmd.find(id).Requires {
			if !slices.Contains(rest, r.ID) && !slices.Contains(others, r.ID) {
				shown = append(shown, r.ID)
			}
		}
	}
	return p.cmd.conflict(p.cmd.find(id), args, usage{cmd: p.cmd}.withTitle(append(shown, rest...)))
}

func (p *parser) validateRequired(used []string) error {
	required := p.cmd.required()
	for _, id := range used {
		m := p.m.get(id)
		for _, other := range p.cmd.unrollRequires(func(r Requirement) bool { return m.explicit(r.Equals) }, id) {
			required.insert(other)
		}
	}
	var missing []string
	highest := uint(0)
	miss := func(a *Arg) {
		missing = append(missing, a.ID)
		if a.Index != nil {
			highest = max(highest, *a.Index)
		}
	}
	for _, id := range required {
		if a := p.cmd.find(id); a != nil && !p.m.explicit(id, nil) && len(p.conflicts(id, used)) == 0 {
			miss(a)
		}
	}
	present := func(id string) bool { return p.m.explicit(id, nil) }
	for _, a := range p.cmd.args {
		if present(a.ID) {
			continue
		}
		unless := len(a.RequiredUnless)+len(a.RequiredUnlessAll) > 0 && !slices.ContainsFunc(a.RequiredUnless, present) &&
			(len(a.RequiredUnlessAll) == 0 || slices.ContainsFunc(a.RequiredUnlessAll, func(id string) bool { return !present(id) }))
		if unless || slices.ContainsFunc(a.RequiredIfEq, func(r [2]string) bool { return p.m.explicit(r[0], &r[1]) }) {
			miss(a)
		}
	}
	for _, a := range p.cmd.positionals() {
		if !present(a.ID) && *a.Index < highest {
			missing = append(missing, a.ID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	u := usage{cmd: p.cmd, required: required}
	text := "the following required arguments were not provided:"
	for _, a := range u.requiredFrom(missing, p.m) {
		text += "\n  " + valid(a)
	}
	return p.cmd.failure(missingRequiredArgument, text, nil, nil, u.withTitle(append(used, missing...)))
}
