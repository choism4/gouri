// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ios

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// cliOption describes one clap attribute of dev::Options or run::Options.
// Without set it is a flag.
type cliOption struct {
	long   string
	short  rune
	env    string
	flag   *bool
	set    func(value string) error
	most   int  // values per use, -1 for any number
	least  int  // 0 also accepts the option without a value
	repeat bool // ArgAction::Append

	seen bool
}

func (o *cliOption) use(values []string) error {
	if o.seen && !o.repeat {
		return fmt.Errorf("the argument '--%s' cannot be used multiple times", o.long)
	}
	o.seen = true
	if o.set == nil {
		*o.flag = true
		return nil
	}
	if len(values) < o.least {
		return fmt.Errorf("a value is required for '--%s' but none was supplied", o.long)
	}
	if len(values) == 0 && !o.repeat {
		values = []string{""} // default_missing_value
	}
	for _, v := range values {
		if err := o.set(v); err != nil {
			return fmt.Errorf("invalid value %q for '--%s': %w", v, o.long, err)
		}
	}
	return nil
}

// parseOptions follows clap_builder 4.5: a word that starts with a hyphen is
// never the value of the option before it, short flags can be joined, and an
// environment variable counts only when its option was not given.
func parseOptions(args []string, lookup func(string) (string, bool), options []*cliOption, positional **string, last *[]string) error {
	find := func(match func(*cliOption) bool) *cliOption {
		for _, o := range options {
			if match(o) {
				return o
			}
		}
		return nil
	}
	isOption := func(s string) bool { return len(s) > 1 && s[0] == '-' }
	unexpected := func(arg string) error { return fmt.Errorf("unexpected argument '%s' found", arg) }

	for i := 0; i < len(args); i++ {
		arg := args[i]
		// The values in the words after the option at i.
		following := func(o *cliOption) error {
			start := i + 1
			for i+1 < len(args) && !isOption(args[i+1]) && (o.most < 0 || i+1-start < o.most) {
				i++
			}
			return o.use(args[start : i+1])
		}
		switch {
		case arg == "--":
			*last = append(*last, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(arg, "--"):
			name, value, attached := strings.Cut(arg[2:], "=")
			o := find(func(o *cliOption) bool { return o.long == name })
			var err error
			switch {
			case o == nil:
				return unexpected("--" + name)
			case o.set == nil && attached:
				return fmt.Errorf("unexpected value '%s' for '--%s' found; no more were expected", value, name)
			case attached:
				err = o.use([]string{value})
			case o.set == nil:
				err = o.use(nil)
			default:
				err = following(o)
			}
			if err != nil {
				return err
			}
		case isOption(arg):
			for rest := arg[1:]; rest != ""; {
				short, size := utf8.DecodeRuneInString(rest)
				rest = rest[size:]
				o := find(func(o *cliOption) bool { return o.short == short })
				var err error
				switch {
				case o == nil:
					return unexpected("-" + string(short))
				case o.set == nil:
					err = o.use(nil)
				case rest != "":
					err = o.use([]string{strings.TrimPrefix(rest, "=")})
					rest = ""
				default:
					err = following(o)
				}
				if err != nil {
					return err
				}
			}
		case *positional != nil:
			return unexpected(arg)
		default:
			*positional = &arg
		}
	}
	for _, o := range options {
		if o.seen || o.env == "" || lookup == nil {
			continue
		}
		value, ok := lookup(o.env)
		if !ok {
			continue
		}
		if o.set != nil {
			if err := o.use([]string{value}); err != nil {
				return fmt.Errorf("%s: %w", o.env, err)
			}
			continue
		}
		// The bool parser of clap knows exactly these two words.
		if value != "true" && value != "false" {
			return fmt.Errorf("%s: invalid value %q for '--%s' [possible values: true, false]", o.env, value, o.long)
		}
		*o.flag = value == "true"
	}
	return nil
}

func appendTo(list *[]string) func(string) error {
	return func(v string) error { *list = append(*list, v); return nil }
}

func appendSplit(list *[]string) func(string) error {
	return func(v string) error { *list = append(*list, splitCommaNonEmpty(v)...); return nil }
}

func setPort(port **uint16) func(string) error {
	return func(v string) error {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return errors.New("not a port number")
		}
		p := uint16(n)
		*port = &p
		return nil
	}
}
