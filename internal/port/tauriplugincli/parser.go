// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-cli 2.5.0, src/parser.rs and src/error.rs.

package tauriplugincli

import (
	"errors"
	"maps"
	"math"
	"slices"

	"github.com/choism4/gouri/internal/port/clap"
)

// ArgData is what was found for an argument: a bool for a flag, an array if it is multiple, a string if it has a
// value, and nil otherwise.
type ArgData struct {
	Value       any   `json:"value"`
	Occurrences uint8 `json:"occurrences"`
}

// SubcommandMatches is the subcommand that was used.
type SubcommandMatches struct {
	Name    string  `json:"name"`
	Matches Matches `json:"matches"`
}

// Matches are the arguments of a command.
type Matches struct {
	Args       map[string]ArgData `json:"args"`
	Subcommand *SubcommandMatches `json:"subcommand"`
}

// packageInfo is what the plugin needs from tauri::PackageInfo.
type packageInfo struct{ name, description string }

// getMatches reads args, which begins with the program.
func getMatches(c *config, info packageInfo, args []string) (Matches, error) {
	about := info.description
	if c.Description != nil {
		about = *c.Description
	}
	matches, err := newCommand(info.name, &about, c).Parse(args)
	var ended *clap.Error
	if errors.As(err, &ended) {
		switch ended.Kind {
		case clap.DisplayHelp:
			return Matches{Args: map[string]ArgData{"help": {Value: ended.Error()}}}, nil
		case clap.DisplayVersion:
			return Matches{Args: map[string]ArgData{"version": {}}}, nil
		}
	}
	if err == nil {
		var found Matches
		if found, err = convert(c, matches); err == nil {
			return found, nil
		}
	}
	return Matches{}, errors.New("failed to parse arguments: " + err.Error())
}

// convert is get_matches_internal.
func convert(c *config, matches *clap.Matches) (Matches, error) {
	found := Matches{Args: map[string]ArgData{}}
	if c.Args != nil {
		for _, a := range *c.Args {
			data, err := argData(a, matches)
			if err != nil {
				return found, err
			}
			found.Args[a.Name] = data
		}
	}
	name, below, ok := matches.Subcommand()
	if !ok || c.Subcommands == nil {
		return found, nil
	}
	sub, ok := (*c.Subcommands)[name]
	if !ok {
		return found, nil
	}
	m, err := convert(&sub, &below)
	found.Subcommand = &SubcommandMatches{name, m}
	return found, err
}

func argData(a arg, matches *clap.Matches) (ArgData, error) {
	if !a.TakesValue {
		n, err := matches.Count(a.Name)
		return ArgData{n > 0, n}, err
	}
	values, ok, err := matches.Values(a.Name)
	switch {
	case err != nil || !ok:
		return ArgData{}, err
	case a.Multiple:
		return ArgData{append([]string{}, values...), uint8(len(values))}, nil
	case len(values) == 0:
		return ArgData{}, nil
	}
	return ArgData{values[0], 1}, nil
}

// newCommand is get_app.
func newCommand(name string, about *string, c *config) *clap.Command {
	cmd := clap.NewCommand(name)
	if about != nil {
		cmd.About(*about)
	}
	if c.Description != nil {
		cmd.LongAbout(*c.Description)
	}
	if c.BeforeHelp != nil {
		cmd.BeforeHelp(*c.BeforeHelp)
	}
	if c.AfterHelp != nil {
		cmd.AfterHelp(*c.AfterHelp)
	}
	if c.Args != nil {
		for _, a := range *c.Args {
			cmd.Arg(newArg(a))
		}
	}
	if c.Subcommands != nil {
		// The order of upstream is that of a HashMap: another one in each start of the program.
		for _, name := range slices.Sorted(maps.Keys(*c.Subcommands)) {
			sub := (*c.Subcommands)[name]
			cmd.Subcommand(newCommand(name, sub.Description, &sub))
		}
	}
	return cmd
}

// newArg is get_arg.
func newArg(a arg) clap.Arg {
	made := clap.Arg{ID: a.Name, Help: a.Description, LongHelp: a.LongDescription, PossibleValues: a.PossibleValues,
		Required: a.Required, Global: a.Global, RequireEquals: a.RequireEquals != nil && *a.RequireEquals, Index: a.Index}
	if a.Index == nil {
		made.Long, made.Short = &a.Name, (*rune)(a.Short)
	}
	switch {
	case a.Multiple:
		made.Action = clap.Append
	case !a.TakesValue:
		made.Action = clap.Count
	}
	if a.NumberOfValues != nil {
		made.NumArgs = &clap.ValueRange{Min: *a.NumberOfValues, Max: *a.NumberOfValues}
	}
	switch {
	case a.MinValues != nil && a.MaxValues != nil:
		made.NumArgs = &clap.ValueRange{Min: *a.MinValues, Max: *a.MaxValues}
	case a.MinValues != nil:
		made.NumArgs = &clap.ValueRange{Min: *a.MinValues, Max: math.MaxUint}
	case a.MaxValues != nil: // upstream has 0..max, which leaves out the last
		made.NumArgs = &clap.ValueRange{Max: max(*a.MaxValues, 1) - 1}
	}
	made.RequiredUnless = append(optional(a.RequiredUnlessPresent), all(a.RequiredUnlessPresentAny)...)
	made.RequiredUnlessAll = all(a.RequiredUnlessPresentAll)
	made.Conflicts = append(optional(a.ConflictsWith), all(a.ConflictsWithAll)...)
	for _, id := range append(optional(a.Requires), all(a.RequiresAll)...) {
		made.Requires = append(made.Requires, clap.Requirement{ID: id})
	}
	if a.RequiresIf != nil {
		made.Requires = append(made.Requires, clap.Requirement{Equals: &a.RequiresIf[0], ID: a.RequiresIf[1]})
	}
	if a.RequiredIfEq != nil {
		made.RequiredIfEq = [][2]string{*a.RequiredIfEq}
	}
	return made
}

func optional(s *string) []string {
	if s == nil {
		return nil
	}
	return []string{*s}
}

func all(list *[]string) []string {
	if list == nil {
		return nil
	}
	return *list
}
