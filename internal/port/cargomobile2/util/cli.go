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
	"math"
	"strings"
	"unicode"
)

// VersionShort mirrors cargo_mobile2::util::cli::VERSION_SHORT.
const VersionShort = "v0.22.5"

// Command describes a single external program invocation without shell quoting.
type Command struct {
	Program      string
	Args         []string
	Dir          string            // optional working directory
	Env          map[string]string // explicit environment overrides
	Detach       bool              // run detached with null stdio
	InheritStdio bool              // inherit parent stdin/stdout/stderr (e.g. ln, git lfs install, gradlew)
}

// CommandOutput captures stdout, stderr, and exit code returned by a Runner.
type CommandOutput struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// ExitError is returned whenever a command exits with a non-zero status code.
// It carries the command, exit code, and captured output. No Runner caller sees
// a nil error paired with a non-zero ExitCode.
type ExitError struct {
	Command  Command
	ExitCode int
	Output   CommandOutput
}

func (e *ExitError) Error() string {
	if len(e.Output.Stderr) > 0 {
		return fmt.Sprintf("command %s exited with status %d: %s", e.Command.Program, e.ExitCode, strings.TrimSpace(string(e.Output.Stderr)))
	}
	return fmt.Sprintf("command %s exited with status %d", e.Command.Program, e.ExitCode)
}

// CheckExitCode enforces the Runner contract in one place: if err is nil and
// out.ExitCode != 0, it wraps the result in *ExitError.
func CheckExitCode(cmd Command, out CommandOutput, err error) (CommandOutput, error) {
	if err != nil {
		return out, err
	}
	if out.ExitCode != 0 {
		return out, &ExitError{Command: cmd, ExitCode: out.ExitCode, Output: out}
	}
	return out, nil
}

// Runner executes external commands. Production hosts supply an os/exec runner;
// tests supply a fake.
//
// Contract: a non-zero exit code MUST always be returned as a non-nil *ExitError
// (carrying Command, ExitCode, and Output). Enforce this in one place via
// CheckExitCode or RunCommand.
type Runner interface {
	Run(cmd Command) (CommandOutput, error)
}

// RunCommand executes cmd via runner and enforces CheckExitCode so callers
// never see a nil error paired with a non-zero ExitCode.
func RunCommand(runner Runner, cmd Command) (CommandOutput, error) {
	out, err := runner.Run(cmd)
	return CheckExitCode(cmd, out, err)
}

type runnerFunc struct {
	fn func(Command) (CommandOutput, error)
}

func (r runnerFunc) Run(cmd Command) (CommandOutput, error) {
	out, err := r.fn(cmd)
	return CheckExitCode(cmd, out, err)
}

// NewRunnerFunc adapts fn into a Runner that always enforces CheckExitCode.
func NewRunnerFunc(fn func(Command) (CommandOutput, error)) Runner {
	return runnerFunc{fn: fn}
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

// runeDisplayWidth matches unicode-width 0.2.0 width classification for
// textwrap 0.16.4 defaults: controls/combining marks = 0, East Asian
// Wide/Fullwidth & common emoji = 2, else 1.
func runeDisplayWidth(r rune) int {
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	if (r >= 0x1100 && r <= 0x115f) ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x2fffd) ||
		(r >= 0x30000 && r <= 0x3fffd) {
		return 2
	}
	return 1
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeDisplayWidth(r)
	}
	return w
}

// twWord mirrors textwrap::core::Word (textwrap 0.16.4).
type twWord struct {
	word       string
	whitespace string
	width      int
	wsWidth    int
}

func newTWWord(raw string) twWord {
	w := strings.TrimRight(raw, " ")
	ws := raw[len(w):]
	return twWord{
		word:       w,
		whitespace: ws,
		width:      displayWidth(w),
		wsWidth:    len(ws),
	}
}

func isTWBreakAfterCJKOrEmoji(r rune) bool {
	return (r >= 0x1100 && r <= 0x11ff) ||
		(r >= 0x2e80 && r <= 0x9fff) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xffef) ||
		(r >= 0x20000 && r <= 0x2fffd) ||
		(r >= 0x30000 && r <= 0x3fffd) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x2600 && r <= 0x27bf)
}

func isTWNoBreakBefore(r rune) bool {
	switch r {
	case ' ', '\t', ')', ']', '}', ',', '.', ';', ':', '!', '?', '%', '/', '-', '\u00ad', '\u2060':
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf)
}

func isTWNoBreakAfter(r rune) bool {
	switch r {
	case '(', '[', '{', '-', '\u00ad', '\u2060':
		return true
	}
	return false
}

// findWordsUnicodeBreakProperties mirrors
// textwrap::word_separators::find_words_unicode_break_properties (0.16.4) for
// UAX #14 break points: spaces (LB7/LB18), CJK/Hangul syllables (ID/H2/H3),
// slash '/' (SY break-after except before digits/SY/closing punct), and emoji,
// while suppressing breaks after '-' and U+00AD (handled by HyphenSplitter).
func findWordsUnicodeBreakProperties(line string) []twWord {
	if line == "" {
		return nil
	}
	runes := []rune(line)
	var words []twWord
	start := 0
	for i := 0; i < len(runes)-1; i++ {
		cur := runes[i]
		next := runes[i+1]
		canBreak := false
		if next == '\u2060' || unicode.In(next, unicode.Mn, unicode.Me, unicode.Cf) {
			canBreak = false
		} else if cur == '-' || cur == '\u00ad' || isTWNoBreakAfter(cur) {
			canBreak = false
		} else if cur == ' ' && next != ' ' {
			canBreak = true
		} else if cur == '/' && !isTWNoBreakBefore(next) && !unicode.IsDigit(next) {
			canBreak = true
		} else if isTWBreakAfterCJKOrEmoji(cur) && !isTWNoBreakBefore(next) {
			canBreak = true
		}
		if canBreak {
			words = append(words, newTWWord(string(runes[start:i+1])))
			start = i + 1
		}
	}
	if start < len(runes) {
		words = append(words, newTWWord(string(runes[start:])))
	}
	return words
}

// splitWordsHyphen mirrors textwrap::WordSplitter::HyphenSplitter (0.16.4).
func splitWordsHyphen(words []twWord) []twWord {
	out := make([]twWord, 0, len(words))
	for _, w := range words {
		if !strings.ContainsRune(w.word, '-') {
			out = append(out, w)
			continue
		}
		runes := []rune(w.word)
		start := 0
		for i := 1; i < len(runes)-1; i++ {
			if runes[i] == '-' &&
				(unicode.IsLetter(runes[i-1]) || unicode.IsNumber(runes[i-1])) &&
				(unicode.IsLetter(runes[i+1]) || unicode.IsNumber(runes[i+1])) {
				out = append(out, newTWWord(string(runes[start:i+1])))
				start = i + 1
			}
		}
		tail := string(runes[start:]) + w.whitespace
		out = append(out, newTWWord(tail))
	}
	return out
}

// breakWords mirrors textwrap::core::break_words (0.16.4).
func breakWords(words []twWord, lineWidth int) []twWord {
	out := make([]twWord, 0, len(words))
	for _, w := range words {
		if w.width <= lineWidth || w.word == "" {
			out = append(out, w)
			continue
		}
		runes := []rune(w.word)
		start := 0
		curW := 0
		for i, r := range runes {
			rw := runeDisplayWidth(r)
			if i > start && curW+rw > lineWidth {
				out = append(out, newTWWord(string(runes[start:i])))
				start = i
				curW = 0
			}
			curW += rw
		}
		out = append(out, newTWWord(string(runes[start:])+w.whitespace))
	}
	return out
}

// wrapOptimalFit mirrors textwrap::wrap_algorithms::wrap_optimal_fit (0.16.4)
// with Penalties::new() defaults (exact quadratic DP over the same cost matrix).
func wrapOptimalFit(words []twWord, initialWidth, subsequentWidth int) [][]twWord {
	n := len(words)
	if n == 0 {
		return nil
	}
	const (
		nlinePenalty          = 1000.0
		overflowPenalty       = 2500.0
		shortLastLineFraction = 4.0
		shortLastLinePenalty  = 25.0
	)
	prefix := make([]float64, n+1)
	for i, w := range words {
		prefix[i+1] = prefix[i] + float64(w.width+w.wsWidth)
	}
	prev := make([]int, n+1)
	cost := make([]float64, n+1)
	lineNo := make([]int, n+1)
	for j := 1; j <= n; j++ {
		best := math.Inf(1)
		bestI := 0
		for i := 0; i < j; i++ {
			lw := subsequentWidth
			if lineNo[i] == 0 {
				lw = initialWidth
			}
			target := float64(lw)
			if target < 1 {
				target = 1
			}
			w := prefix[j] - prefix[i] - float64(words[j-1].wsWidth)
			c := cost[i] + nlinePenalty
			if w > target {
				c += (w - target) * overflowPenalty
			} else if j < n {
				gap := target - w
				c += gap * gap
			} else if i+1 == j && w < target/shortLastLineFraction {
				c += shortLastLinePenalty
			}
			if c < best {
				best = c
				bestI = i
			}
		}
		prev[j] = bestI
		cost[j] = best
		lineNo[j] = lineNo[bestI] + 1
	}
	var lines [][]twWord
	for pos := n; pos > 0; pos = prev[pos] {
		lines = append(lines, words[prev[pos]:pos])
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return lines
}

// Fill wraps text to w.Width following textwrap 0.16.4 defaults
// (UnicodeBreakProperties, HyphenSplitter, break_words, OptimalFit).
func (w TextWrapper) Fill(text string) string {
	width := w.Width
	if width <= 0 {
		width = 80
	}
	rawLines := strings.Split(text, "\n")
	var out []string
	for _, line := range rawLines {
		indent := w.InitialIndent
		if len(out) > 0 {
			indent = w.SubsequentIndent
		}
		if len(line) < width && indent == "" {
			out = append(out, strings.TrimRight(line, " "))
			continue
		}
		if line == "" {
			out = append(out, indent)
			continue
		}
		initialW := width - displayWidth(w.InitialIndent)
		if initialW < 0 {
			initialW = 0
		}
		subsequentW := width - displayWidth(w.SubsequentIndent)
		if subsequentW < 0 {
			subsequentW = 0
		}
		words := findWordsUnicodeBreakProperties(line)
		words = splitWordsHyphen(words)
		words = breakWords(words, subsequentW)
		if w.InitialIndent != "" {
			words = append([]twWord{{}}, words...)
		}
		wrapped := wrapOptimalFit(words, initialW, subsequentW)
		idx := 0
		for _, ws := range wrapped {
			if len(ws) == 0 {
				out = append(out, "")
				continue
			}
			lineBytes := 0
			for _, wd := range ws {
				lineBytes += len(wd.word) + len(wd.whitespace)
			}
			lastWS := len(ws[len(ws)-1].whitespace)
			curIndent := w.InitialIndent
			if len(out) > 0 {
				curIndent = w.SubsequentIndent
			}
			out = append(out, curIndent+line[idx:idx+lineBytes-lastWS])
			idx += lineBytes
		}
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
