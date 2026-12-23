// Copyright 2026 Gouri contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type ledgerRowKey struct {
	path string // repo-relative slash path, e.g. port/ledger/tao/src/platform_impl/android/mod.tsv
	id   string
}

type ledgerRowSummary struct {
	hash     string
	status   string
	evidence string
}

var checkedStatuses = map[string]bool{
	"translated":     true,
	"ported":         true,
	"covered":        true,
	"divergent":      true,
	"not-applicable": true,
}

var uncheckedStatuses = map[string]bool{
	"unreviewed": true,
	"missing":    true,
}

var evidenceLevel = map[string]int{
	"":     0,
	"read": 1,
	"unit": 2,
	"live": 3,
}

// checkRegressions compares ledger rows at baseRev (or git merge-base of
// baseRev and the target commit when useMergeBase is true) against targetRev
// (or the working tree when targetRev is empty). A row with an unchanged hash
// fails if it drops from a checked status back to unreviewed/missing or loses
// evidence level/scope, unless allowed by an Allow-Ledger-Regression line in a
// commit message in compareBase..target.
func checkRegressions(root, baseRev, targetRev string, useMergeBase bool) ([]string, error) {
	if baseRev == "" {
		return nil, fmt.Errorf("check-regressions requires -base <commit>")
	}
	effectiveTarget := targetRev
	if effectiveTarget == "" {
		effectiveTarget = "HEAD"
	}
	compareBase := baseRev
	if useMergeBase {
		mb, err := gitOutput(root, "merge-base", baseRev, effectiveTarget)
		if err != nil {
			return nil, err
		}
		compareBase = strings.TrimSpace(string(mb))
	}
	baseRows, err := readLedgerRowsAtCommit(root, compareBase)
	if err != nil {
		return nil, err
	}
	var targetRows map[ledgerRowKey]ledgerRowSummary
	commitRange := compareBase + ".." + effectiveTarget
	if targetRev != "" {
		targetRows, err = readLedgerRowsAtCommit(root, targetRev)
		if err != nil {
			return nil, err
		}
	} else {
		l, err := openLedger(root)
		if err != nil {
			return nil, err
		}
		targetRows = rowsFromLedger(l)
	}
	allow, err := readAllowedRegressions(root, commitRange)
	if err != nil {
		return nil, err
	}
	return compareLedgerRows(baseRows, targetRows, allow), nil
}

func compareLedgerRows(baseRows, targetRows map[ledgerRowKey]ledgerRowSummary, allow map[string]bool) []string {
	var problems []string
	for k, base := range baseRows {
		if !checkedStatuses[base.status] {
			continue
		}
		cur, ok := targetRows[k]
		if !ok {
			continue
		}
		if cur.hash != base.hash {
			continue
		}
		if allow[k.path] || allow[k.path+"#"+k.id] {
			continue
		}
		if uncheckedStatuses[cur.status] {
			problems = append(problems, fmt.Sprintf("%s: %s: status regressed %s/%s -> %s/%s (hash %s unchanged)",
				k.path, k.id, base.status, base.evidence, cur.status, cur.evidence, base.hash))
			continue
		}
		if evidenceLost(base.evidence, cur.evidence) {
			problems = append(problems, fmt.Sprintf("%s: %s: evidence regressed %s/%s -> %s/%s (hash %s unchanged)",
				k.path, k.id, base.status, base.evidence, cur.status, cur.evidence, base.hash))
		}
	}
	sort.Strings(problems)
	return problems
}

func evidenceLost(baseEv, curEv string) bool {
	baseRank, baseScopes := parseEvidence(baseEv)
	curRank, curScopes := parseEvidence(curEv)
	if curRank < baseRank {
		return true
	}
	// If base had unscoped evidence (empty scope set), cur meets it as long as rank >= baseRank.
	if len(baseScopes) == 0 {
		return false
	}
	// If cur has unscoped evidence at >= rank, it covers all scopes.
	if len(curScopes) == 0 {
		return false
	}
	for scope := range baseScopes {
		if !curScopes[scope] {
			return true
		}
	}
	return false
}

func parseEvidence(ev string) (int, map[string]bool) {
	best := 0
	scopes := make(map[string]bool)
	for _, part := range strings.Split(ev, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kind, scopeList, hasScope := strings.Cut(part, ":")
		if r := evidenceLevel[strings.TrimSpace(kind)]; r > best {
			best = r
		}
		if hasScope {
			for _, s := range strings.Split(scopeList, ",") {
				s = strings.TrimSpace(s)
				if s != "" {
					scopes[s] = true
				}
			}
		}
	}
	// Normalize single "read:macos,windows" form where comma split separated scopes.
	if strings.Contains(ev, ":") && !strings.Contains(ev, ";") {
		tokens := strings.Split(ev, ",")
		scopes = make(map[string]bool)
		best = 0
		inScope := false
		for _, tok := range tokens {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			if kind, sc, has := strings.Cut(tok, ":"); has {
				if r := evidenceLevel[strings.TrimSpace(kind)]; r > best {
					best = r
				}
				inScope = true
				if s := strings.TrimSpace(sc); s != "" {
					scopes[s] = true
				}
			} else if inScope && evidenceLevel[tok] == 0 {
				scopes[tok] = true
			} else {
				inScope = false
				if r := evidenceLevel[tok]; r > best {
					best = r
				}
			}
		}
	}
	return best, scopes
}

func rowsFromLedger(l *ledger) map[ledgerRowKey]ledgerRowSummary {
	out := make(map[ledgerRowKey]ledgerRowSummary)
	for file, rows := range l.rows {
		rel := filepath.ToSlash(filepath.Join("port", "ledger", strings.TrimSuffix(file, ".rs")+".tsv"))
		for _, r := range rows {
			out[ledgerRowKey{path: rel, id: r.ID}] = ledgerRowSummary{
				hash:     r.Hash,
				status:   r.Status,
				evidence: r.Evidence,
			}
		}
	}
	return out
}

func readLedgerRowsAtCommit(root, rev string) (map[ledgerRowKey]ledgerRowSummary, error) {
	lsOut, err := gitOutput(root, "ls-tree", "-r", "--name-only", rev, "port/ledger")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(lsOut)), "\n") {
		if strings.HasSuffix(line, ".tsv") {
			files = append(files, line)
		}
	}
	if len(files) == 0 {
		return map[ledgerRowKey]ledgerRowSummary{}, nil
	}
	var specs strings.Builder
	for _, f := range files {
		specs.WriteString(rev)
		specs.WriteByte(':')
		specs.WriteString(f)
		specs.WriteByte('\n')
	}
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(specs.String())
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git cat-file --batch %s: %w", rev, err)
	}
	out := make(map[ledgerRowKey]ledgerRowSummary)
	pos := 0
	for _, f := range files {
		nl := bytes.IndexByte(raw[pos:], '\n')
		if nl < 0 {
			return nil, fmt.Errorf("unexpected git cat-file EOF for %s:%s", rev, f)
		}
		header := string(raw[pos : pos+nl])
		pos += nl + 1
		if strings.HasSuffix(header, " missing") {
			continue
		}
		fields := strings.Fields(header)
		if len(fields) < 3 {
			return nil, fmt.Errorf("malformed git cat-file header %q", header)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("bad blob size in %q: %w", header, err)
		}
		blob := raw[pos : pos+size]
		pos += size + 1
		sc := bufio.NewScanner(bytes.NewReader(blob))
		for sc.Scan() {
			line := sc.Text()
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "line\t") {
				continue
			}
			cols := strings.Split(line, "\t")
			if len(cols) < 6 {
				continue
			}
			ev := ""
			if len(cols) > 6 {
				ev = cols[6]
			}
			out[ledgerRowKey{path: f, id: cols[3]}] = ledgerRowSummary{
				hash:     cols[4],
				status:   cols[5],
				evidence: ev,
			}
		}
	}
	return out, nil
}

const allowRegressionPrefix = "Allow-Ledger-Regression:"

func readAllowedRegressions(root, commitRange string) (map[string]bool, error) {
	out, err := gitOutput(root, "log", "--format=%B", commitRange)
	if err != nil {
		return nil, err
	}
	allow := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, allowRegressionPrefix)
		if !ok {
			continue
		}
		entry := strings.TrimSpace(rest)
		if entry == "" {
			continue
		}
		allow[entry] = true
	}
	return allow, nil
}

func gitOutput(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
