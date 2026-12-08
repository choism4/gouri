package cli

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// The parser follows the clap 4 rules that tauri-plugin-cli builds from the
// configuration (parser.rs get_app/get_arg): flags count, takesValue sets one
// value, multiple appends, index makes a positional, and -h/--help and
// -V/--version are added to every command.

type action int

const (
	actCount action = iota
	actSet
	actAppend
	actHelp
	actVersion
)

type spec struct {
	arg        *Arg
	id         string
	long       string
	short      rune
	action     action
	min, max   int // max < 0 means unbounded
	positional bool
	index      int
	global     bool
}

func (s *spec) takesValues() bool { return s.action == actSet || s.action == actAppend }

func (s *spec) requireEquals() bool {
	return s.arg != nil && s.arg.RequireEquals != nil && *s.arg.RequireEquals
}

// valueName is clap's value placeholder for s.
func (s *spec) valueName() string {
	v := "<" + s.id + ">"
	if s.min == s.max && s.max > 1 {
		return strings.TrimSpace(strings.Repeat(v+" ", s.max))
	}
	if s.min == 0 && s.max != 0 {
		v = "[" + v + "]"
	}
	if s.max < 0 || s.max > 1 {
		v += "..."
	}
	return v
}

// String is clap's Display for an argument, used in error messages.
func (s *spec) String() string {
	if s.positional {
		return positionalSpec(s)
	}
	name := "--" + s.long
	if s.long == "" {
		name = "-" + string(s.short)
	}
	if s.action == actCount {
		return name + "..."
	}
	if !s.takesValues() {
		return name
	}
	if s.requireEquals() {
		return name + "=" + s.valueName()
	}
	return name + " " + s.valueName()
}

func newSpec(a *Arg) *spec {
	s := &spec{arg: a, id: a.Name, global: a.Global}
	switch {
	case a.Multiple:
		s.action = actAppend
	case a.TakesValue:
		s.action = actSet
	default:
		s.action = actCount
	}
	if a.Index != nil {
		s.positional = true
		s.index = *a.Index
		if s.action == actCount {
			// A positional always takes a value.
			s.action = actSet
		}
	} else {
		s.long = a.Name
		if a.Short != nil {
			s.short = *a.Short
		}
	}
	if s.takesValues() {
		s.min, s.max = 1, 1
		if a.NumberOfValues != nil {
			s.min, s.max = *a.NumberOfValues, *a.NumberOfValues
		}
		switch {
		case a.MinValues != nil && a.MaxValues != nil:
			s.min, s.max = *a.MinValues, *a.MaxValues
		case a.MinValues != nil:
			s.min, s.max = *a.MinValues, -1
		case a.MaxValues != nil:
			// Upstream passes num_args(0..max): an exclusive upper bound.
			s.min, s.max = 0, *a.MaxValues-1
			if s.max < 0 {
				s.max = 0
			}
		}
	}
	return s
}

type command struct {
	name      string
	binName   string // usage name: parent, its required args, then name
	plainName string // parent names only, e.g. "app a b"
	about     *string
	cfg       *Config
	specs     []*spec // options and flags, builtins last
	pos       []*spec // positionals in index order
	globals   []*spec // global args defined here or inherited
	subs      []string
	version   string
}

func buildCommand(name, binName, plainName string, about *string, cfg *Config, inherited []*spec, version string) *command {
	c := &command{name: name, binName: binName, plainName: plainName, about: about, cfg: cfg, version: version}
	used := map[string]bool{}
	shorts := map[rune]bool{}
	for i := range cfg.Args {
		s := newSpec(&cfg.Args[i])
		if s.positional {
			c.pos = append(c.pos, s)
		} else {
			c.specs = append(c.specs, s)
			used[s.long] = true
			if s.short != 0 {
				shorts[s.short] = true
			}
		}
		if s.global {
			c.globals = append(c.globals, s)
		}
	}
	for _, g := range inherited {
		if g.positional {
			continue
		}
		if !used[g.long] {
			c.specs = append(c.specs, g)
			used[g.long] = true
			if g.short != 0 {
				shorts[g.short] = true
			}
		}
		c.globals = append(c.globals, g)
	}
	sort.SliceStable(c.pos, func(i, j int) bool { return c.pos[i].index < c.pos[j].index })
	if !used["help"] {
		h := &spec{id: "help", long: "help", action: actHelp}
		if !shorts['h'] {
			h.short = 'h'
		}
		c.specs = append(c.specs, h)
	}
	if !used["version"] {
		v := &spec{id: "version", long: "version", action: actVersion}
		if !shorts['V'] {
			v.short = 'V'
		}
		c.specs = append(c.specs, v)
	}
	for n := range cfg.Subcommands {
		c.subs = append(c.subs, n)
	}
	sort.Strings(c.subs)
	return c
}

func (c *command) findLong(name string) *spec {
	for _, s := range c.specs {
		if s.long == name {
			return s
		}
	}
	return nil
}

func (c *command) findShort(r rune) *spec {
	for _, s := range c.specs {
		if s.short == r {
			return s
		}
	}
	return nil
}

func (c *command) hasSubcommand(name string) bool {
	_, ok := c.cfg.Subcommands[name]
	return ok
}

type argState struct {
	present bool
	count   int
	vals    []string
	order   int // first appearance on the command line
}

type parsed struct {
	cmd   *command
	state map[*spec]*argState
	sub   *parsed
}

func (p *parsed) get(s *spec) *argState {
	st := p.state[s]
	if st == nil {
		st = &argState{order: len(p.state)}
		p.state[s] = st
	}
	return st
}

func (p *parsed) present(id string) (*spec, *argState) {
	for s, st := range p.state {
		if s.id == id && st.present {
			return s, st
		}
	}
	return nil, nil
}

// parseError is a clap error. help and version are the DisplayHelp and
// DisplayVersion outcomes, which upstream turns into matches.
type parseError struct {
	msg     string
	usage   string
	help    bool
	version bool
	text    string
}

func (e *parseError) Error() string {
	var b strings.Builder
	b.WriteString("error: ")
	b.WriteString(e.msg)
	if e.usage != "" {
		b.WriteString("\n\n")
		b.WriteString(e.usage)
	}
	b.WriteString("\n\nFor more information, try '--help'.\n")
	return b.String()
}

func (c *command) fail(format string, a ...any) error {
	return &parseError{msg: fmt.Sprintf(format, a...), usage: "Usage: " + c.usage()}
}

func plural(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

type parser struct {
	cmd         *command
	out         *parsed
	pending     *spec
	pendingVals int
}

func (p *parser) push(s *spec, v string) error {
	if s.arg != nil && s.arg.PossibleValues != nil {
		ok := false
		for _, pv := range s.arg.PossibleValues {
			if pv == v {
				ok = true
				break
			}
		}
		if !ok {
			return p.cmd.failValue(s, v)
		}
	}
	st := p.out.get(s)
	st.vals = append(st.vals, v)
	return nil
}

func (c *command) failValue(s *spec, v string) error {
	msg := fmt.Sprintf("invalid value '%s' for '%s'\n  [possible values: %s]", v, s, strings.Join(s.arg.PossibleValues, ", "))
	return &parseError{msg: msg}
}

// finish closes the pending option and checks it received enough values.
func (p *parser) finish() error {
	s := p.pending
	if s == nil {
		return nil
	}
	n := p.pendingVals
	p.pending, p.pendingVals = nil, 0
	return p.checkCount(s, n)
}

func (p *parser) checkCount(s *spec, n int) error {
	if n >= s.min {
		return nil
	}
	if n == 0 {
		return p.cmd.fail("a value is required for '%s' but none was supplied", s)
	}
	if s.min == s.max {
		return p.cmd.fail("%d values required for '%s' but %d %s provided", s.min, s, n, plural(n))
	}
	return p.cmd.fail("%d values required by '%s'; only %d %s provided", s.min, s, n, plural(n))
}

// react applies one occurrence of an option or flag. attached is the value
// given with = (long) or glued to a short; hasEq reports an explicit '='.
func (p *parser) react(s *spec, attached *string, hasEq bool, longHelp bool) error {
	switch s.action {
	case actHelp:
		return &parseError{help: true, text: p.cmd.renderHelp(longHelp && p.cmd.hasLongHelp())}
	case actVersion:
		return &parseError{version: true}
	case actCount:
		if attached != nil {
			return p.cmd.fail("unexpected value '%s' for '%s' found; no more were expected", *attached, s)
		}
		st := p.out.get(s)
		st.present = true
		if st.count < 255 {
			st.count++
		}
		return nil
	}
	st := p.out.get(s)
	if s.action == actSet && st.present {
		return p.cmd.fail("the argument '%s' cannot be used multiple times", s)
	}
	if s.requireEquals() && !hasEq {
		if s.min == 0 {
			st.present = true
			return nil
		}
		return p.cmd.fail("equal sign is needed when assigning values to '%s'", s)
	}
	st.present = true
	if attached != nil {
		if err := p.push(s, *attached); err != nil {
			return err
		}
		return p.checkCount(s, 1)
	}
	if s.max == 0 {
		return nil
	}
	p.pending, p.pendingVals = s, 0
	return nil
}

func (c *command) unknownArg(arg string) error {
	msg := fmt.Sprintf("unexpected argument '%s' found", arg)
	if len(c.pos) > 0 && strings.HasPrefix(arg, "-") {
		msg += fmt.Sprintf("\n\n  tip: to pass '%s' as a value, use '-- %s'", arg, arg)
	}
	return &parseError{msg: msg, usage: "Usage: " + c.usage()}
}

func parseCommand(c *command, args []string) (*parsed, error) {
	p := &parser{cmd: c, out: &parsed{cmd: c, state: map[*spec]*argState{}}}
	trailing := false
	posIdx := 0
	inPos := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !trailing {
			if p.pending == nil && !inPos {
				if c.hasSubcommand(a) {
					sub, err := p.subcommand(a, args[i+1:])
					if err != nil {
						return nil, err
					}
					p.out.sub = sub
					return p.out, p.validate()
				}
				if a == "help" && len(c.subs) > 0 {
					return nil, c.helpSubcommand(args[i+1:])
				}
			}
			if a == "--" {
				if err := p.finish(); err != nil {
					return nil, err
				}
				trailing = true
				inPos = false
				continue
			}
			if strings.HasPrefix(a, "--") {
				name, val, hasEq := strings.Cut(a[2:], "=")
				s := c.findLong(name)
				if s == nil {
					return nil, c.unknownArg("--" + name)
				}
				if err := p.finish(); err != nil {
					return nil, err
				}
				inPos = false
				var attached *string
				if hasEq {
					attached = &val
				}
				if err := p.react(s, attached, hasEq, true); err != nil {
					return nil, err
				}
				continue
			}
			if len(a) > 1 && a[0] == '-' {
				rs := []rune(a[1:])
				first := true
				for j := 0; j < len(rs); j++ {
					s := c.findShort(rs[j])
					if s == nil {
						return nil, c.unknownArg("-" + string(rs[j]))
					}
					if first {
						if err := p.finish(); err != nil {
							return nil, err
						}
						inPos = false
						first = false
					}
					if s.takesValues() {
						rest := string(rs[j+1:])
						hasEq := strings.HasPrefix(rest, "=")
						rest = strings.TrimPrefix(rest, "=")
						var attached *string
						if rest != "" || hasEq {
							attached = &rest
						}
						if err := p.react(s, attached, hasEq, false); err != nil {
							return nil, err
						}
						break
					}
					if err := p.react(s, nil, false, false); err != nil {
						return nil, err
					}
				}
				continue
			}
			if p.pending != nil {
				s := p.pending
				if err := p.push(s, a); err != nil {
					return nil, err
				}
				p.pendingVals++
				if s.max >= 0 && p.pendingVals >= s.max {
					if err := p.finish(); err != nil {
						return nil, err
					}
				}
				continue
			}
		}
		if posIdx >= len(c.pos) {
			if len(c.subs) > 0 && !trailing {
				return nil, c.fail("unrecognized subcommand '%s'", a)
			}
			return nil, c.unknownArg(a)
		}
		s := c.pos[posIdx]
		if err := p.push(s, a); err != nil {
			return nil, err
		}
		st := p.out.get(s)
		st.present = true
		if s.action == actAppend || s.max < 0 || s.max > 1 {
			inPos = true
		} else {
			posIdx++
			inPos = false
		}
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return p.out, p.validate()
}

func (p *parser) subcommand(name string, rest []string) (*parsed, error) {
	c := p.cmd
	sc := c.cfg.Subcommands[name]
	if sc == nil {
		sc = &Config{}
	}
	child := buildCommand(name, c.childBin(name), c.plainName+" "+name, sc.Description, sc, c.globals, c.version)
	sub, err := parseCommand(child, rest)
	if err != nil {
		return nil, err
	}
	// Global argument values reach the parent, as clap propagates them.
	for _, g := range c.globals {
		if st := sub.state[g]; st != nil && st.present {
			if mine := p.out.state[g]; mine == nil || !mine.present {
				cp := *st
				cp.vals = append([]string(nil), st.vals...)
				p.out.state[g] = &cp
			}
		}
	}
	return sub, nil
}

// helpSubcommand is clap's generated `help [COMMAND]...`.
func (c *command) helpSubcommand(rest []string) error {
	cur := c
	for _, name := range rest {
		sc, ok := cur.cfg.Subcommands[name]
		if !ok {
			return cur.fail("unrecognized subcommand '%s'", name)
		}
		if sc == nil {
			sc = &Config{}
		}
		cur = buildCommand(name, cur.childBin(name), cur.plainName+" "+name, sc.Description, sc, cur.globals, cur.version)
	}
	return &parseError{help: true, text: cur.renderHelp(cur.hasLongHelp())}
}

func (p *parser) validate() error {
	c, out := p.cmd, p.out
	isPresent := func(id string) bool { s, _ := out.present(id); return s != nil }
	valueIs := func(id, v string) bool {
		_, st := out.present(id)
		if st == nil {
			return false
		}
		for _, x := range st.vals {
			if x == v {
				return true
			}
		}
		return false
	}
	all := append(append([]*spec(nil), c.specs...), c.pos...)
	byID := map[string]*spec{}
	for _, s := range all {
		if _, ok := byID[s.id]; !ok {
			byID[s.id] = s
		}
	}
	display := func(id string) string {
		if s := byID[id]; s != nil {
			return s.String()
		}
		return id
	}
	conflicts := func(s *spec) []string {
		if s.arg == nil {
			return nil
		}
		var out []string
		if s.arg.ConflictsWith != nil {
			out = append(out, *s.arg.ConflictsWith)
		}
		return append(out, s.arg.ConflictsWithAll...)
	}
	// Conflicts, in both directions, reported for the argument that came
	// first on the command line, as clap's validator does.
	present := []*spec{}
	for _, sp := range all {
		if isPresent(sp.id) {
			present = append(present, sp)
		}
	}
	sort.SliceStable(present, func(i, j int) bool { return out.state[present[i]].order < out.state[present[j]].order })
	for _, sp := range present {
		var with []string
		for _, o := range all {
			if o.id == sp.id || !isPresent(o.id) {
				continue
			}
			hit := false
			for _, x := range conflicts(sp) {
				hit = hit || x == o.id
			}
			for _, x := range conflicts(o) {
				hit = hit || x == sp.id
			}
			if hit {
				with = append(with, o.String())
			}
		}
		switch len(with) {
		case 0:
		case 1:
			return c.fail("the argument '%s' cannot be used with '%s'", sp, with[0])
		default:
			return c.fail("the argument '%s' cannot be used with:\n  %s", sp, strings.Join(with, "\n  "))
		}
	}
	conflictsWithPresent := func(s *spec) bool {
		for _, other := range conflicts(s) {
			if isPresent(other) {
				return true
			}
		}
		for _, o := range all {
			if isPresent(o.id) {
				for _, x := range conflicts(o) {
					if x == s.id {
						return true
					}
				}
			}
		}
		return false
	}

	seen := map[string]bool{}
	var unknown []string
	need := func(id string) {
		if !isPresent(id) && !seen[id] {
			seen[id] = true
			if byID[id] == nil {
				unknown = append(unknown, id)
			}
		}
	}
	for _, s := range all {
		a := s.arg
		if a == nil {
			continue
		}
		unless := []string{}
		if a.RequiredUnlessPresent != nil {
			unless = append(unless, *a.RequiredUnlessPresent)
		}
		unless = append(unless, a.RequiredUnlessPresentAny...)
		required := a.Required || len(unless) > 0 || len(a.RequiredUnlessPresentAll) > 0
		if a.RequiredIfEq != nil && valueIs(a.RequiredIfEq[0], a.RequiredIfEq[1]) {
			required = true
		}
		if required {
			ok := false
			for _, u := range unless {
				if isPresent(u) {
					ok = true
				}
			}
			if len(a.RequiredUnlessPresentAll) > 0 {
				allOK := true
				for _, u := range a.RequiredUnlessPresentAll {
					if !isPresent(u) {
						allOK = false
					}
				}
				ok = ok || allOK
			}
			if !ok && !conflictsWithPresent(s) {
				need(s.id)
			}
		}
		if isPresent(s.id) {
			if a.Requires != nil {
				need(*a.Requires)
			}
			for _, r := range a.RequiresAll {
				need(r)
			}
			if a.RequiresIf != nil && valueIs(s.id, a.RequiresIf[0]) {
				need(a.RequiresIf[1])
			}
		}
	}
	// Listed in definition order: options and flags, then positionals.
	var missing []string
	for _, sp := range all {
		if seen[sp.id] {
			missing = append(missing, display(sp.id))
			delete(seen, sp.id)
		}
	}
	missing = append(missing, unknown...)
	if len(missing) > 0 {
		return &parseError{msg: "the following required arguments were not provided:\n  " + strings.Join(missing, "\n  "), usage: "Usage: " + c.usage()}
	}
	return nil
}

func binName(argv0, fallback string) string {
	if argv0 == "" {
		return fallback
	}
	return filepath.Base(argv0)
}
