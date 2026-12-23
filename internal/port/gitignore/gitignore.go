// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT
//
// Translated from ignore 0.4.33, src/gitignore.rs.

package gitignore

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

const utf8BOM = "\ufeff"

// ErrPathNotUnderRoot is returned by MatchedPathOrAnyParentsChecked when the
// stripped path is absolute (not under the matcher's root).
var ErrPathNotUnderRoot = errors.New("path is expected to be under the root")

// MatchKind identifies the outcome of matching a path against a Gitignore.
type MatchKind uint8

const (
	MatchNone MatchKind = iota
	MatchIgnore
	MatchWhitelist
)

// Match is the result of matching a path against a Gitignore.
type Match struct {
	Kind MatchKind
	Glob *Glob
}

func (m Match) IsNone() bool      { return m.Kind == MatchNone }
func (m Match) IsIgnore() bool    { return m.Kind == MatchIgnore }
func (m Match) IsWhitelist() bool { return m.Kind == MatchWhitelist }

// Glob represents a single parsed gitignore line (ignore::gitignore::Glob).
type Glob struct {
	from        string
	original    string
	actual      string
	isWhitelist bool
	isOnlyDir   bool
	compiled    *compiledGlob
}

func (g *Glob) From() string      { return g.from }
func (g *Glob) Original() string  { return g.original }
func (g *Glob) Actual() string    { return g.actual }
func (g *Glob) IsWhitelist() bool { return g.isWhitelist }
func (g *Glob) IsOnlyDir() bool   { return g.isOnlyDir }
func (g *Glob) hasDoubleStarPref() bool {
	return strings.HasPrefix(g.actual, "**/") || g.actual == "**"
}

// Gitignore matches file paths against lines parsed from one or more
// .gitignore files in the same root directory.
type Gitignore struct {
	root              string
	windowsSeparators bool
	globs             []*Glob
	numIgnores        uint64
	numWhitelists     uint64
}

// Empty returns an empty Gitignore that matches nothing.
func Empty() *Gitignore {
	return &Gitignore{}
}

// New reads gitignorePath and returns a matcher rooted at its parent directory.
// Missing files return an empty matcher and nil error, matching ignore::Gitignore::new.
func New(gitignorePath string, windowsSeparators bool) (*Gitignore, []error) {
	parent := pathDir(gitignorePath, windowsSeparators)
	if parent == "" {
		parent = "/"
	}
	b := NewBuilder(parent).WindowsSeparators(windowsSeparators)
	errs := b.AddFile(gitignorePath)
	gi, err := b.Build()
	if err != nil {
		errs = append(errs, err)
		return Empty(), errs
	}
	return gi, errs
}

func (g *Gitignore) Root() string          { return g.root }
func (g *Gitignore) IsEmpty() bool         { return g == nil || len(g.globs) == 0 }
func (g *Gitignore) Len() int              { return len(g.globs) }
func (g *Gitignore) NumIgnores() uint64    { return g.numIgnores }
func (g *Gitignore) NumWhitelists() uint64 { return g.numWhitelists }

// Matched matches path (without checking parent directories).
func (g *Gitignore) Matched(path string, isDir bool) Match {
	if g.IsEmpty() {
		return Match{Kind: MatchNone}
	}
	return g.matchedStripped(g.strip(path), isDir)
}

// MatchedPathOrAnyParents matches path itself first, then each parent directory
// up to the root (matching ignore::Gitignore::matched_path_or_any_parents).
// Panics if the stripped path still has a root (matching upstream); use
// MatchedPathOrAnyParentsChecked to receive ErrPathNotUnderRoot instead.
func (g *Gitignore) MatchedPathOrAnyParents(path string, isDir bool) Match {
	m, err := g.MatchedPathOrAnyParentsChecked(path, isDir)
	if err != nil {
		panic(err.Error())
	}
	return m
}

// MatchedPathOrAnyParentsChecked is MatchedPathOrAnyParents returning
// ErrPathNotUnderRoot instead of panicking when the stripped path is absolute.
func (g *Gitignore) MatchedPathOrAnyParentsChecked(path string, isDir bool) (Match, error) {
	if g.IsEmpty() {
		return Match{Kind: MatchNone}, nil
	}
	p := g.strip(path)
	if hasRoot(p, g.windowsSeparators) {
		return Match{Kind: MatchNone}, ErrPathNotUnderRoot
	}
	if m := g.matchedStripped(p, isDir); !m.IsNone() {
		return m, nil
	}
	for {
		parent, ok := parentDir(p)
		if !ok {
			break
		}
		if m := g.matchedStripped(parent, true); !m.IsNone() {
			return m, nil
		}
		p = parent
	}
	return Match{Kind: MatchNone}, nil
}

func (g *Gitignore) matchedStripped(path string, isDir bool) Match {
	for i := len(g.globs) - 1; i >= 0; i-- {
		glob := g.globs[i]
		if glob.isOnlyDir && !isDir {
			continue
		}
		if glob.compiled.match(path) {
			if glob.isWhitelist {
				return Match{Kind: MatchWhitelist, Glob: glob}
			}
			return Match{Kind: MatchIgnore, Glob: glob}
		}
	}
	return Match{Kind: MatchNone}
}

func normalizeSeps(p string, win bool) string {
	if !win {
		return p
	}
	return strings.ReplaceAll(p, `\`, "/")
}

func hasRoot(p string, win bool) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	// Mirror Rust std::path::Path::has_root on Windows: C:/ and C:\ are rooted,
	// while drive-relative C:gen (no slash after ':') is NOT rooted.
	if win && len(p) >= 3 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' && p[2] == '/' {
		return true
	}
	return false
}

func isFileName(p string) bool {
	return p != "" && !strings.ContainsRune(p, '/')
}

func stripComponentPrefix(prefix, path string) (string, bool) {
	if prefix == "" {
		return path, true
	}
	prefix = strings.TrimSuffix(prefix, "/")
	if prefix == "" {
		if strings.HasPrefix(path, "/") {
			return path[1:], true
		}
		return "", false
	}
	if path == prefix {
		return "", true
	}
	if strings.HasPrefix(path, prefix) && len(path) > len(prefix) && path[len(prefix)] == '/' {
		return path[len(prefix)+1:], true
	}
	return "", false
}

func stripDotSlash(p string) string {
	if strings.HasPrefix(p, "./") {
		return strings.TrimLeft(p[2:], "/")
	}
	return p
}

func pathDir(p string, win bool) string {
	n := normalizeSeps(p, win)
	i := strings.LastIndexByte(n, '/')
	if i < 0 {
		return ""
	}
	if i == 0 {
		return "/"
	}
	return n[:i]
}

func parentDir(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	// Match Rust std::path::Path::parent() on relative normalized paths:
	// strip trailing '/' and '/.' segments BEFORE removing the last component,
	// so "a/b/." -> ("a", true), "gen/." -> ("", true), "gen/./keep.txt" -> ("gen", true),
	// "gen//keep.txt" -> ("gen", true), "a/b" -> ("a", true), "a" -> ("", true).
	cur := strings.TrimRight(p, "/")
	for cur == "." || strings.HasSuffix(cur, "/.") {
		if cur == "." {
			return "", true
		}
		cur = strings.TrimRight(cur[:len(cur)-2], "/")
	}
	if cur == "" {
		return "", false
	}
	i := strings.LastIndexByte(cur, '/')
	if i < 0 {
		return "", true
	}
	parent := strings.TrimRight(cur[:i], "/")
	for parent == "." || strings.HasSuffix(parent, "/.") {
		if parent == "." {
			return "", true
		}
		parent = strings.TrimRight(parent[:len(parent)-2], "/")
	}
	return parent, true
}

func (g *Gitignore) strip(path string) string {
	p := normalizeSeps(path, g.windowsSeparators)
	// Strip leading "./"
	if rest, ok := stripDotSlashOnce(p); ok {
		p = rest
	}
	// Strip root prefix when root != "." and path is not a bare file name.
	if g.root != "." && !isFileName(p) {
		if g.windowsSeparators {
			if rest, ok := stripComponentPrefix(g.root, p); ok {
				p = strings.TrimPrefix(rest, "/")
			}
		} else if strings.HasPrefix(p, g.root) {
			// Match ignore 0.4.33 pathutil::strip_prefix on Unix
			// (src/pathutil.rs:99-111): raw byte prefix without trimming
			// a trailing slash from root.
			p = strings.TrimPrefix(p[len(g.root):], "/")
		}
	}
	return p
}

func stripDotSlashOnce(p string) (string, bool) {
	if strings.HasPrefix(p, "./") {
		return p[2:], true
	}
	return p, false
}

// Builder constructs a Gitignore from lines, strings, or files.
type Builder struct {
	root               string
	windowsSeparators  bool
	globs              []*Glob
	buildErr           error
	totalNFABytes      int64
	caseInsensitive    bool
	allowUnclosedClass bool
}

// NewBuilder creates a Builder rooted at root (matching ignore::GitignoreBuilder::new).
func NewBuilder(root string) *Builder {
	return &Builder{
		root:               root,
		allowUnclosedClass: true,
	}
}

// WindowsSeparators configures whether `\` is treated as a path separator in
// root and candidate paths (not in patterns, where `\` escapes characters).
func (b *Builder) WindowsSeparators(yes bool) *Builder {
	b.windowsSeparators = yes
	return b
}

// CaseInsensitive toggles case-insensitive matching for subsequently added globs.
func (b *Builder) CaseInsensitive(yes bool) *Builder {
	b.caseInsensitive = yes
	return b
}

// AllowUnclosedClass toggles whether an unclosed `[` is treated literally
// (default true, matching gitignore semantics).
func (b *Builder) AllowUnclosedClass(yes bool) *Builder {
	b.allowUnclosedClass = yes
	return b
}

// AddFile reads lines from path, stripping a leading UTF-8 BOM from line 0.
// Non-existent files are ignored (matching ignore::Gitignore::new).
func (b *Builder) AddFile(path string) []error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []error{err}
	}
	defer f.Close()
	return b.AddReader(path, f)
}

// AddReader reads gitignore lines from r matching ignore::GitignoreBuilder::add
// (src/gitignore.rs:403-423):
//   - no artificial line length cap (unlike bufio.Scanner)
//   - strips trailing `\n` or `\r\n` (matching BufRead::lines)
//   - validates UTF-8 per line; on the first invalid UTF-8 line or read error,
//     records the error and stops reading (keeping prior valid rules)
//   - strips leading UTF-8 BOM (`\ufeff`) characters from line 0
func (b *Builder) AddReader(from string, r io.Reader) []error {
	var errs []error
	br := bufio.NewReader(r)
	lineNo := 0
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) == 0 && err == io.EOF {
			break
		}
		if err != nil && err != io.EOF {
			errs = append(errs, fmt.Errorf("%s:%d: %w", from, lineNo+1, err))
			break
		}
		raw = bytes.TrimSuffix(raw, []byte{'\n'})
		raw = bytes.TrimSuffix(raw, []byte{'\r'})
		if !utf8.Valid(raw) {
			errs = append(errs, fmt.Errorf("%s:%d: stream did not contain valid UTF-8", from, lineNo+1))
			break
		}
		line := string(raw)
		if lineNo == 0 {
			line = strings.TrimLeft(line, utf8BOM)
		}
		lineNo++
		if lerr := b.AddLine(from, line); lerr != nil {
			errs = append(errs, fmt.Errorf("%s:%d: %w", from, lineNo, lerr))
		}
		if err == io.EOF {
			break
		}
	}
	return errs
}

// AddString parses gitignore content from a string, stripping a leading UTF-8 BOM
// from the first line.
func (b *Builder) AddString(from, content string) error {
	return firstErr(b.AddReader(from, strings.NewReader(content)))
}

func firstErr(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	return errs[0]
}

// AddLine parses and adds a single gitignore line (matching
// ignore::GitignoreBuilder::add_line, src/gitignore.rs:455-530).
// Once a regex-build limit has been hit, AddLine stops compiling further rules
// immediately and Builder.Build() returns an empty matcher with that error.
func (b *Builder) AddLine(from, line string) error {
	if b.buildErr != nil {
		return nil
	}
	if strings.HasPrefix(line, "#") {
		return nil
	}
	if !strings.HasSuffix(line, `\ `) {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
	}
	if line == "" {
		return nil
	}

	g := &Glob{
		from:     from,
		original: line,
	}
	isAbsolute := false
	if strings.HasPrefix(line, `\!`) || strings.HasPrefix(line, `\#`) {
		line = line[1:]
		isAbsolute = strings.HasPrefix(line, "/")
	} else {
		if strings.HasPrefix(line, "!") {
			g.isWhitelist = true
			line = line[1:]
		}
		if strings.HasPrefix(line, "/") {
			line = line[1:]
			isAbsolute = true
		}
	}
	if strings.HasSuffix(line, "/") {
		g.isOnlyDir = true
		line = line[:len(line)-1]
		// If the slash was escaped, remove the escape (ripgrep #2236).
		if strings.HasSuffix(line, `\`) {
			line = line[:len(line)-1]
		}
	}
	g.actual = line
	if !isAbsolute && !strings.ContainsRune(line, '/') {
		if !g.hasDoubleStarPref() {
			g.actual = "**/" + g.actual
		}
	}
	if strings.HasSuffix(g.actual, "/**") {
		g.actual = g.actual + "/*"
	}
	remaining := maxCombinedNFABytes - b.totalNFABytes
	compiled, err := parseGlobWithBudget(g.actual, globOptions{
		caseInsensitive:    b.caseInsensitive,
		literalSeparator:   true,
		backslashEscape:    true,
		emptyAlternates:    false,
		allowUnclosedClass: b.allowUnclosedClass,
	}, remaining)
	if err != nil {
		// Regex-build failures (nesting limit, NFA size limit) fail the WHOLE
		// matcher in Builder.Build() and stop compiling immediately, matching
		// ignore 0.4.33 / globset 0.4.20 (fail-closed).
		if isBuildError(err) {
			b.buildErr = fmt.Errorf("error parsing pattern %d: %w", len(b.globs), err)
			b.globs = nil
			return nil
		}
		return err
	}
	b.totalNFABytes += compiled.nfaBytes
	g.compiled = compiled
	b.globs = append(b.globs, g)
	return nil
}

// Build finalizes the Gitignore matcher. If any pattern triggered a regex-set
// build failure (nesting depth > 100 or combined pre-compile cost > 10 MiB),
// Build returns an empty matcher and that error (fail-closed, matching ignore 0.4.33).
func (b *Builder) Build() (*Gitignore, error) {
	if b.buildErr != nil {
		return Empty(), b.buildErr
	}
	root := normalizeSeps(b.root, b.windowsSeparators)
	if rest, ok := stripDotSlashOnce(root); ok {
		root = rest
	}
	var ni, nw uint64
	for _, g := range b.globs {
		if g.isWhitelist {
			nw++
		} else {
			ni++
		}
	}
	globs := make([]*Glob, len(b.globs))
	copy(globs, b.globs)
	return &Gitignore{
		root:              root,
		windowsSeparators: b.windowsSeparators,
		globs:             globs,
		numIgnores:        ni,
		numWhitelists:     nw,
	}, nil
}
