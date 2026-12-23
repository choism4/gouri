// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/cli.rs.
// Not translated: feature = "cli" structopt/clap CLI wrapper (GlobalFlags,
// SkipDevTools, SkipTargetsInstall, ReinstallDeps, Profile, Filter, Exec,
// get_args, init_logging, Exit, exec) — Gouri exposes commands through cmd/gouri
// in later slices (C2–C7).
//
// Defines the single external-program Runner interface used across M1 (and M2/M3)
// so tests can inject a fake and verify exact argv, env, dir, and error handling
// without executing host tools or passing arguments through a shell.

package util

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// VersionShort mirrors cargo_mobile2::util::cli::VERSION_SHORT.
const VersionShort = "v0.22.5"

// Command describes a single external program invocation without shell quoting.
type Command struct {
	Program string
	Args    []string
	Dir     string            // optional working directory
	Env     map[string]string // explicit environment overrides
	Detach  bool              // run detached with null stdio
}

// CommandOutput captures stdout, stderr, and exit code returned by a Runner.
type CommandOutput struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Runner executes external commands. Production hosts supply an os/exec runner;
// tests supply a fake.
type Runner interface {
	Run(cmd Command) (CommandOutput, error)
}

// TextWrapper mirrors cargo_mobile2::util::cli::TextWrapper.
type TextWrapper struct {
	Width            int
	InitialIndent    string
	SubsequentIndent string
}

// DefaultTextWrapper returns a TextWrapper matching textwrap::Options defaults.
func DefaultTextWrapper() TextWrapper {
	return TextWrapper{Width: 80}
}

// Fill wraps text to w.Width without hyphenation, matching TextWrapper::fill.
func (w TextWrapper) Fill(text string) string {
	width := w.Width
	if width <= 0 {
		width = 80
	}
	lines := strings.Split(text, "\n")
	var out []string
	for _, line := range lines {
		indent := w.InitialIndent
		if len(out) > 0 {
			indent = w.SubsequentIndent
		}
		if line == "" {
			out = append(out, strings.TrimRight(indent, " "))
			continue
		}
		words := strings.Fields(line)
		if len(words) == 0 {
			out = append(out, strings.TrimRight(indent, " "))
			continue
		}
		cur := indent + words[0]
		curLen := utf8.RuneCountInString(cur)
		for _, word := range words[1:] {
			wl := utf8.RuneCountInString(word)
			if curLen+1+wl > width {
				out = append(out, cur)
				cur = w.SubsequentIndent + word
				curLen = utf8.RuneCountInString(cur)
			} else {
				cur += " " + word
				curLen += 1 + wl
			}
		}
		out = append(out, cur)
	}
	return strings.Join(out, "\n")
}

// Label mirrors cargo_mobile2::util::cli::Label.
type Label int

const (
	LabelError Label = iota
	LabelActionRequest
	LabelVictory
)

// ExitCode mirrors Label::exit_code.
func (l Label) ExitCode() int {
	if l == LabelVictory {
		return 0
	}
	return 1
}

// String mirrors Label::as_str.
func (l Label) String() string {
	switch l {
	case LabelError:
		return "error"
	case LabelActionRequest:
		return "action request"
	case LabelVictory:
		return "victory"
	default:
		return "error"
	}
}

// Report mirrors cargo_mobile2::util::cli::Report.
type Report struct {
	Label   Label
	Msg     string
	Details string
}

// NewReport mirrors Report::new.
func NewReport(label Label, msg, details string) Report {
	return Report{Label: label, Msg: msg, Details: details}
}

// ReportError mirrors Report::error.
func ReportError(msg string, details any) Report {
	return NewReport(LabelError, msg, fmt.Sprint(details))
}

// ReportActionRequest mirrors Report::action_request.
func ReportActionRequest(msg string, details any) Report {
	return NewReport(LabelActionRequest, msg, fmt.Sprint(details))
}

// ReportVictory mirrors Report::victory.
func ReportVictory(msg string, details any) Report {
	return NewReport(LabelVictory, msg, fmt.Sprint(details))
}

// ExitCode mirrors Report::exit_code.
func (r Report) ExitCode() int {
	return r.Label.ExitCode()
}

// Format mirrors Report::format (without ANSI color sequences).
func (r Report) Format(wrapper TextWrapper) string {
	const indent = "    "
	head := wrapper.Fill(fmt.Sprintf("%s: %s", r.Label.String(), r.Msg))
	bodyWrapper := TextWrapper{
		Width:            wrapper.Width,
		InitialIndent:    indent,
		SubsequentIndent: indent,
	}
	return fmt.Sprintf("%s\n%s\n", head, bodyWrapper.Fill(r.Details))
}

// WriteTo writes the formatted report to w (stdout for victory/action request,
// stderr for error when callers choose streams via PrintTo).
func (r Report) WriteTo(wrapper TextWrapper, w io.Writer) error {
	_, err := io.WriteString(w, r.Format(wrapper))
	return err
}

// PrintTo mirrors Report::print with injectable stdout/stderr writers.
func (r Report) PrintTo(wrapper TextWrapper, stdout, stderr io.Writer) error {
	if r.Label == LabelError {
		return r.WriteTo(wrapper, stderr)
	}
	return r.WriteTo(wrapper, stdout)
}

// Reportable mirrors cargo_mobile2::util::cli::Reportable.
type Reportable interface {
	error
	Report() Report
}
