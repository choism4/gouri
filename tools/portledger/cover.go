package main

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// coverage holds the statement blocks of a "go test -coverprofile" file by source file.
type coverage map[string][]coverBlock

type coverBlock struct {
	from, to coverPos
	ran      bool
}

type coverPos struct{ line, col int }

func (p coverPos) before(q coverPos) bool {
	return p.line < q.line || p.line == q.line && p.col < q.col
}

var coverLine = regexp.MustCompile(`^(.+):(\d+)\.(\d+),(\d+)\.(\d+) \d+ (\d+)$`)

// readCoverage reads a profile. module is cut from the file names.
func readCoverage(r io.Reader, module string) (coverage, error) {
	c := coverage{}
	index := map[string]int{} // blocks repeat, once per test binary
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "mode: ") {
			continue
		}
		m := coverLine.FindStringSubmatch(sc.Text())
		if m == nil {
			return nil, fmt.Errorf("coverage profile: cannot read %q", sc.Text())
		}
		var n [5]int
		for i := range n {
			n[i], _ = strconv.Atoi(m[i+2])
		}
		file := strings.TrimPrefix(m[1], module+"/")
		b := coverBlock{coverPos{n[0], n[1]}, coverPos{n[2], n[3]}, n[4] > 0}
		key := fmt.Sprint(file, b.from, b.to)
		if i, ok := index[key]; ok {
			c[file][i].ran = c[file][i].ran || b.ran
			continue
		}
		index[key] = len(c[file])
		c[file] = append(c[file], b)
	}
	return c, sc.Err()
}

// ran reports whether a test ran the code of s. With a token only the statements that
// contain it or that it introduces, as a case label does, count.
func (c coverage) ran(file string, s symbol, token string) bool {
	at, ok := s.tokens[token]
	for _, b := range c[file] {
		if !b.ran || b.from.before(s.from) || s.to.before(b.to) {
			continue
		}
		if !ok || b.from.line <= at.line && at.line <= b.to.line {
			return true
		}
	}
	return false
}

// ranFuncLit reports whether a test ran a function literal inside the value of
// the KeyValueExpr keyed by token (such as a command map entry).
func (c coverage) ranFuncLit(file string, s symbol, token string) bool {
	spans := s.tokenFuncs[token]
	if len(spans) == 0 {
		return false
	}
	for _, b := range c[file] {
		if !b.ran {
			continue
		}
		for _, sp := range spans {
			if !b.from.before(sp.from) && !sp.to.before(b.to) {
				return true
			}
		}
	}
	return false
}

// checkCoverage reports the rows with unit evidence for code that no test in the
// profile runs. Every function under internal/port that such a row names must run.
// What it names elsewhere only says who uses the translation: that needs a real system.
func (l *ledger) checkCoverage(c coverage) []string {
	var out []string
	syms := newGoSymbols(l.root)
	for _, k := range l.keys() {
		for _, r := range l.rows[k] {
			if level, _, _ := strings.Cut(r.Evidence, ":"); level != "unit" {
				continue
			}
			tested := false
			for _, ref := range splitRefs(r.Go) {
				file, s, token, err := syms.lookup(ref)
				if err != nil || !strings.HasPrefix(file, portDir) {
					continue // checkRows reports errors
				}
				switch {
				case strings.HasSuffix(file, "_test.go"):
					tested = tested || s.isTest
				case s.isFunc && c.ran(file, s, token):
					tested = true
				case token != "" && c.ranFuncLit(file, s, token):
					tested = true
				default:
					out = append(out, fmt.Sprintf("%s: %s: unit evidence, but no test runs %s", k, r.ID, ref))
					tested = true // reported
				}
			}
			if !tested {
				out = append(out, fmt.Sprintf("%s: %s: unit evidence needs a function under %s that a test runs", k, r.ID, portDir))
			}
		}
	}
	return out
}
