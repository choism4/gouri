package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"unicode/utf8"
)

// Arg is one argument of plugins.cli (upstream config.rs Arg).
type Arg struct {
	Short                    *rune
	Name                     string
	Description              *string
	LongDescription          *string
	TakesValue               bool
	Multiple                 bool
	NumberOfValues           *int
	PossibleValues           []string
	MinValues                *int
	MaxValues                *int
	Required                 bool
	RequiredUnlessPresent    *string
	RequiredUnlessPresentAll []string
	RequiredUnlessPresentAny []string
	ConflictsWith            *string
	ConflictsWithAll         []string
	Requires                 *string
	RequiresAll              []string
	// RequiresIf is [value, arg]: when this argument has value, arg is required.
	RequiresIf *[2]string
	// RequiredIfEq is [arg, value]: this argument is required when arg has value.
	RequiredIfEq  *[2]string
	RequireEquals *bool
	Index         *int
	Global        bool
}

// Config is plugins.cli (upstream config.rs Config).
type Config struct {
	Description     *string
	LongDescription *string
	BeforeHelp      *string
	AfterHelp       *string
	Args            []Arg
	Subcommands     map[string]*Config
}

// fieldSpec maps every accepted key (camelCase and the kebab-case alias) to
// a canonical field, like serde rename_all = "camelCase" with aliases.
func canonical(aliases map[string]string, raw map[string]json.RawMessage, what string) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(raw))
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c, ok := aliases[k]
		if !ok {
			names := make([]string, 0, len(aliases))
			for n, cn := range aliases {
				if n == cn {
					names = append(names, "`"+n+"`")
				}
			}
			sort.Strings(names)
			return nil, fmt.Errorf("unknown field `%s` in %s, expected one of %s", k, what, joinComma(names))
		}
		if _, dup := out[c]; dup {
			return nil, fmt.Errorf("duplicate field `%s` in %s", c, what)
		}
		out[c] = raw[k]
	}
	return out, nil
}

func joinComma(s []string) string {
	var b bytes.Buffer
	for i, v := range s {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(v)
	}
	return b.String()
}

var argAliases = map[string]string{
	"short": "short", "name": "name", "description": "description",
	"longDescription": "longDescription", "long-description": "longDescription",
	"takesValue": "takesValue", "takes-value": "takesValue",
	"multiple":       "multiple",
	"numberOfValues": "numberOfValues", "number-of-values": "numberOfValues",
	"possibleValues": "possibleValues", "possible-values": "possibleValues",
	"minValues": "minValues", "min-values": "minValues",
	"maxValues": "maxValues", "max-values": "maxValues",
	"required":              "required",
	"requiredUnlessPresent": "requiredUnlessPresent", "required-unless-present": "requiredUnlessPresent",
	"requiredUnlessPresentAll": "requiredUnlessPresentAll", "required-unless-present-all": "requiredUnlessPresentAll",
	"requiredUnlessPresentAny": "requiredUnlessPresentAny", "required-unless-present-any": "requiredUnlessPresentAny",
	"conflictsWith": "conflictsWith", "conflicts-with": "conflictsWith",
	"conflictsWithAll": "conflictsWithAll", "conflicts-with-all": "conflictsWithAll",
	"requires":    "requires",
	"requiresAll": "requiresAll", "requires-all": "requiresAll",
	"requiresIf": "requiresIf", "requires-if": "requiresIf",
	"requiredIfEq": "requiredIfEq", "required-if-eq": "requiredIfEq",
	"requireEquals": "requireEquals", "requires-equals": "requireEquals",
	"index":  "index",
	"global": "global",
}

var configAliases = map[string]string{
	"description":     "description",
	"longDescription": "longDescription", "long-description": "longDescription",
	"beforeHelp": "beforeHelp", "before-help": "beforeHelp",
	"afterHelp": "afterHelp", "after-help": "afterHelp",
	"args":        "args",
	"subcommands": "subcommands",
}

func isNull(r json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(r), []byte("null")) }

func decode(m map[string]json.RawMessage, key string, dst any) error {
	r, ok := m[key]
	if !ok || isNull(r) {
		return nil
	}
	if err := json.Unmarshal(r, dst); err != nil {
		return fmt.Errorf("%s: %v", key, err)
	}
	return nil
}

// optional decodes an Option<T>: absent or null stays nil.
func optional[T any](m map[string]json.RawMessage, key string) (*T, error) {
	r, ok := m[key]
	if !ok || isNull(r) {
		return nil, nil
	}
	v := new(T)
	if err := json.Unmarshal(r, v); err != nil {
		return nil, fmt.Errorf("%s: %v", key, err)
	}
	return v, nil
}

// UnmarshalJSON decodes an argument strictly (deny_unknown_fields).
func (a *Arg) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	m, err := canonical(argAliases, raw, "arg")
	if err != nil {
		return err
	}
	*a = Arg{}
	if r, ok := m["name"]; !ok || isNull(r) {
		return fmt.Errorf("missing field `name`")
	}
	if err := decode(m, "name", &a.Name); err != nil {
		return err
	}
	if s, err := optional[string](m, "short"); err != nil {
		return err
	} else if s != nil {
		if utf8.RuneCountInString(*s) != 1 {
			return fmt.Errorf("short: invalid value: string %q, expected a character", *s)
		}
		r, _ := utf8.DecodeRuneInString(*s)
		a.Short = &r
	}
	steps := []error{}
	var e error
	a.Description, e = optional[string](m, "description")
	steps = append(steps, e)
	a.LongDescription, e = optional[string](m, "longDescription")
	steps = append(steps, e)
	steps = append(steps, decode(m, "takesValue", &a.TakesValue), decode(m, "multiple", &a.Multiple))
	a.NumberOfValues, e = optional[int](m, "numberOfValues")
	steps = append(steps, e)
	steps = append(steps, decode(m, "possibleValues", &a.PossibleValues))
	a.MinValues, e = optional[int](m, "minValues")
	steps = append(steps, e)
	a.MaxValues, e = optional[int](m, "maxValues")
	steps = append(steps, e)
	steps = append(steps, decode(m, "required", &a.Required))
	a.RequiredUnlessPresent, e = optional[string](m, "requiredUnlessPresent")
	steps = append(steps, e)
	steps = append(steps, decode(m, "requiredUnlessPresentAll", &a.RequiredUnlessPresentAll), decode(m, "requiredUnlessPresentAny", &a.RequiredUnlessPresentAny))
	a.ConflictsWith, e = optional[string](m, "conflictsWith")
	steps = append(steps, e)
	steps = append(steps, decode(m, "conflictsWithAll", &a.ConflictsWithAll))
	a.Requires, e = optional[string](m, "requires")
	steps = append(steps, e)
	steps = append(steps, decode(m, "requiresAll", &a.RequiresAll))
	a.RequiresIf, e = optional[[2]string](m, "requiresIf")
	steps = append(steps, e)
	a.RequiredIfEq, e = optional[[2]string](m, "requiredIfEq")
	steps = append(steps, e)
	a.RequireEquals, e = optional[bool](m, "requireEquals")
	steps = append(steps, e)
	a.Index, e = optional[int](m, "index")
	steps = append(steps, e)
	steps = append(steps, decode(m, "global", &a.Global))
	for _, s := range steps {
		if s != nil {
			return s
		}
	}
	for _, p := range []*int{a.NumberOfValues, a.MinValues, a.MaxValues, a.Index} {
		if p != nil && *p < 0 {
			return fmt.Errorf("invalid value: integer `%d`, expected usize", *p)
		}
	}
	return nil
}

// UnmarshalJSON decodes plugins.cli strictly (deny_unknown_fields).
func (c *Config) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	m, err := canonical(configAliases, raw, "cli config")
	if err != nil {
		return err
	}
	*c = Config{}
	var e error
	if c.Description, e = optional[string](m, "description"); e != nil {
		return e
	}
	if c.LongDescription, e = optional[string](m, "longDescription"); e != nil {
		return e
	}
	if c.BeforeHelp, e = optional[string](m, "beforeHelp"); e != nil {
		return e
	}
	if c.AfterHelp, e = optional[string](m, "afterHelp"); e != nil {
		return e
	}
	if e = decode(m, "args", &c.Args); e != nil {
		return e
	}
	return decode(m, "subcommands", &c.Subcommands)
}

// ParseConfig decodes the plugins.cli object of tauri.conf.json.
func ParseConfig(raw json.RawMessage) (*Config, error) {
	if len(bytes.TrimSpace(raw)) == 0 || isNull(raw) {
		return nil, fmt.Errorf("plugins.cli: missing configuration")
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("plugins.cli: %v", err)
	}
	return &c, nil
}
