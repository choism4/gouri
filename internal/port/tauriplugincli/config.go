// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-cli 2.5.0, src/config.rs.

package tauriplugincli

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// config describes a command, `plugins.cli` in the configuration.
type config struct {
	Description *string
	BeforeHelp  *string
	AfterHelp   *string
	Args        *[]arg
	Subcommands *map[string]config
}

func (c *config) UnmarshalJSON(data []byte) error {
	var unused *string // Upstream never reads the long description: it shows the short one in its place.
	return plugincommand.DecodeStrictStruct(data, "Config",
		plugincommand.Option("description", &c.Description),
		plugincommand.Option("longDescription", &unused).Alias("long-description"),
		plugincommand.Option("beforeHelp", &c.BeforeHelp).Alias("before-help"),
		plugincommand.Option("afterHelp", &c.AfterHelp).Alias("after-help"),
		plugincommand.Option("args", &c.Args),
		plugincommand.Option("subcommands", &c.Subcommands))
}

// arg describes an argument.
type arg struct {
	Short                    *char
	Name                     string
	Description              *string
	LongDescription          *string
	TakesValue               bool
	Multiple                 bool
	NumberOfValues           *uint
	PossibleValues           *[]string
	MinValues                *uint
	MaxValues                *uint
	Required                 bool
	RequiredUnlessPresent    *string
	RequiredUnlessPresentAll *[]string
	RequiredUnlessPresentAny *[]string
	ConflictsWith            *string
	ConflictsWithAll         *[]string
	Requires                 *string
	RequiresAll              *[]string
	RequiresIf               *pair
	RequiredIfEq             *pair
	RequireEquals            *bool
	Index                    *uint
	Global                   bool
}

func (a *arg) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStrictStruct(data, "Arg",
		plugincommand.Option("short", &a.Short),
		plugincommand.Required("name", &a.Name),
		plugincommand.Option("description", &a.Description),
		plugincommand.Option("longDescription", &a.LongDescription).Alias("long-description"),
		plugincommand.Default("takesValue", &a.TakesValue).Alias("takes-value"),
		plugincommand.Default("multiple", &a.Multiple),
		plugincommand.Option("numberOfValues", &a.NumberOfValues).Alias("number-of-values"),
		plugincommand.Option("possibleValues", &a.PossibleValues).Alias("possible-values"),
		plugincommand.Option("minValues", &a.MinValues).Alias("min-values"),
		plugincommand.Option("maxValues", &a.MaxValues).Alias("max-values"),
		plugincommand.Default("required", &a.Required),
		plugincommand.Option("requiredUnlessPresent", &a.RequiredUnlessPresent).Alias("required-unless-present"),
		plugincommand.Option("requiredUnlessPresentAll", &a.RequiredUnlessPresentAll).Alias("required-unless-present-all"),
		plugincommand.Option("requiredUnlessPresentAny", &a.RequiredUnlessPresentAny).Alias("required-unless-present-any"),
		plugincommand.Option("conflictsWith", &a.ConflictsWith).Alias("conflicts-with"),
		plugincommand.Option("conflictsWithAll", &a.ConflictsWithAll).Alias("conflicts-with-all"),
		plugincommand.Option("requires", &a.Requires),
		plugincommand.Option("requiresAll", &a.RequiresAll).Alias("requires-all"),
		plugincommand.Option("requiresIf", &a.RequiresIf).Alias("requires-if"),
		plugincommand.Option("requiredIfEq", &a.RequiredIfEq).Alias("required-if-eq"),
		plugincommand.Option("requireEquals", &a.RequireEquals).Alias("requires-equals"),
		plugincommand.Option("index", &a.Index),
		plugincommand.Default("global", &a.Global))
}

// char is one character.
type char rune

func (c *char) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	s, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "a character")
	}
	r, size := utf8.DecodeRuneInString(s)
	if s == "" || size != len(s) {
		return errors.New("invalid value: string " + ipc.DebugString(s) + ", expected a character")
	}
	*c = char(r)
	return nil
}

// pair is a tuple of two texts.
type pair [2]string

func (p *pair) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	list, ok := v.([]any)
	if !ok {
		return ipc.InvalidType(v, "a tuple of size 2")
	}
	for i := range p {
		if i == len(list) {
			return fmt.Errorf("invalid length %d, expected a tuple of size 2", i)
		}
		if err := ipc.DecodeValue(list[i], &p[i]); err != nil {
			return err
		}
	}
	if len(list) > 2 {
		return fmt.Errorf("invalid length %d, expected fewer elements in array", len(list))
	}
	return nil
}
