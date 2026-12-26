package cli

import (
	"strings"
	"unicode/utf8"
)

// usage is clap's generated usage line, without the "Usage: " title.
func (c *command) usage() string {
	parts := []string{c.binName}
	var required []string
	optional := false
	for _, s := range c.specs {
		switch {
		case s.arg == nil:
			// -h/--help and -V/--version alone do not add [OPTIONS].
		case s.arg.Required:
			required = append(required, s.String())
		default:
			optional = true
		}
	}
	if optional {
		parts = append(parts, "[OPTIONS]")
	}
	parts = append(parts, required...)
	for _, s := range c.pos {
		name := s.id
		multi := s.action == actAppend || s.max < 0 || s.max > 1
		var p string
		if s.arg.Required {
			p = "<" + name + ">"
		} else {
			p = "[" + name + "]"
		}
		if multi {
			p += "..."
		}
		parts = append(parts, p)
	}
	if len(c.subs) > 0 {
		parts = append(parts, "[COMMAND]")
	}
	return strings.Join(parts, " ")
}

// childBin is the name a subcommand's usage starts with: clap puts the
// parent's required arguments between the parent and the subcommand name.
func (c *command) childBin(name string) string {
	parts := []string{c.plainName}
	for _, s := range c.specs {
		if s.arg != nil && s.arg.Required {
			parts = append(parts, s.String())
		}
	}
	for _, s := range c.pos {
		if s.arg.Required {
			parts = append(parts, positionalSpec(s))
		}
	}
	return strings.Join(append(parts, name), " ")
}

// hasLongHelp is clap's use_long_help: --help differs from -h when the
// command or an argument has long text. Upstream sets long_about from the
// description, so a described command always has long help.
func (c *command) hasLongHelp() bool {
	if c.cfg.Description != nil {
		return true
	}
	for _, s := range append(append([]*spec(nil), c.specs...), c.pos...) {
		if s.arg != nil && s.arg.LongDescription != nil {
			return true
		}
	}
	return false
}

type helpRow struct{ spec, text string }

func (c *command) argHelp(s *spec, long bool) string {
	switch s.action {
	case actHelp:
		if long {
			return "Print help (see a summary with '-h')"
		}
		if c.hasLongHelp() {
			return "Print help (see more with '--help')"
		}
		return "Print help"
	case actVersion:
		return "Print version"
	}
	text := ""
	if long && s.arg.LongDescription != nil {
		text = *s.arg.LongDescription
	} else if s.arg.Description != nil {
		text = *s.arg.Description
	}
	if len(s.arg.PossibleValues) > 0 {
		pv := "[possible values: " + strings.Join(s.arg.PossibleValues, ", ") + "]"
		if text != "" {
			if long {
				text += "\n\n" + pv
			} else {
				text += " " + pv
			}
		} else {
			text = pv
		}
	}
	return text
}

func optionSpec(s *spec) string {
	var b strings.Builder
	if s.short != 0 {
		b.WriteString("-" + string(s.short))
		if s.long != "" {
			b.WriteString(", ")
		}
	} else {
		b.WriteString("    ")
	}
	if s.long != "" {
		b.WriteString("--" + s.long)
	}
	if s.action == actCount {
		b.WriteString("...")
	}
	if s.takesValues() {
		if s.requireEquals() {
			b.WriteString("=")
		} else {
			b.WriteString(" ")
		}
		b.WriteString(s.valueName())
	}
	return b.String()
}

func positionalSpec(s *spec) string {
	p := "[" + s.id + "]"
	if s.arg.Required {
		p = "<" + s.id + ">"
	}
	if s.action == actAppend || s.max < 0 || s.max > 1 {
		p += "..."
	}
	return p
}

// writeSection writes one help section. Short help aligns descriptions per
// section; long help puts each description on its own lines, indented by
// ten spaces, with a blank line between entries.
func writeSection(b *strings.Builder, title string, rows []helpRow, long bool) {
	if len(rows) == 0 {
		return
	}
	width := 0
	for _, r := range rows {
		if n := utf8.RuneCountInString(r.spec); n > width {
			width = n
		}
	}
	b.WriteString("\n" + title + ":\n")
	for i, r := range rows {
		if long {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString("  " + r.spec + "\n")
			for _, line := range strings.Split(r.text, "\n") {
				b.WriteString("          " + line + "\n")
			}
			continue
		}
		// Continuation lines start at the description column.
		text := strings.ReplaceAll(r.text, "\n", "\n"+strings.Repeat(" ", width+4))
		b.WriteString("  " + r.spec + strings.Repeat(" ", width-utf8.RuneCountInString(r.spec)+2) + text + "\n")
	}
}

// renderHelp follows clap's default help template:
// before-help, about, usage, commands, arguments, options, after-help.
func (c *command) renderHelp(long bool) string {
	var b strings.Builder
	if c.cfg.BeforeHelp != nil {
		b.WriteString(*c.cfg.BeforeHelp + "\n\n")
	}
	// {about-with-newline}\n{usage-heading}: an absent about leaves a blank
	// first line, which clap trims below.
	if c.about != nil {
		b.WriteString(*c.about + "\n")
	}
	b.WriteString("\n")
	b.WriteString("Usage: " + c.usage() + "\n")

	var cmds, args, opts []helpRow
	for _, n := range c.subs {
		text := ""
		if sc := c.cfg.Subcommands[n]; sc != nil && sc.Description != nil {
			text = *sc.Description
		}
		cmds = append(cmds, helpRow{n, text})
	}
	if len(c.subs) > 0 {
		cmds = append(cmds, helpRow{"help", "Print this message or the help of the given subcommand(s)"})
	}
	for _, s := range c.pos {
		args = append(args, helpRow{positionalSpec(s), c.argHelp(s, long)})
	}
	for _, s := range c.specs {
		opts = append(opts, helpRow{optionSpec(s), c.argHelp(s, long)})
	}
	writeSection(&b, "Commands", cmds, false)
	writeSection(&b, "Arguments", args, long)
	writeSection(&b, "Options", opts, long)
	if c.cfg.AfterHelp != nil {
		b.WriteString("\n" + *c.cfg.AfterHelp + "\n")
	}
	// clap's trim_start_lines and trim_end, then the final newline.
	out := b.String()
	if i := strings.IndexByte(out, '\n'); i >= 0 && strings.TrimSpace(out[:i]) == "" {
		out = out[i+1:]
	}
	return strings.TrimRight(out, " \t\r\n") + "\n"
}
