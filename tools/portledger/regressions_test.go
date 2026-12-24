// Copyright 2026 Gouri contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareLedgerRows(t *testing.T) {
	k := func(id string) ledgerRowKey {
		return ledgerRowKey{path: "port/ledger/tao/src/a.tsv", id: id}
	}
	base := map[ledgerRowKey]ledgerRowSummary{
		k("status_unrev"):  {hash: "h1", status: "translated", evidence: "unit"},
		k("status_miss"):   {hash: "h2", status: "ported", evidence: "live"},
		k("status_na"):     {hash: "h3", status: "not-applicable", evidence: "read"},
		k("ev_drop"):       {hash: "h4", status: "translated", evidence: "unit"},
		k("ev_scope_drop"): {hash: "h5", status: "covered", evidence: "read:macos,windows"},
		k("hash_changed"):  {hash: "h6", status: "translated", evidence: "unit"},
		k("allowed_id"):    {hash: "h7", status: "translated", evidence: "unit"},
		k("upgrade_ok"):    {hash: "h8", status: "translated", evidence: "read"},
	}
	cur := map[ledgerRowKey]ledgerRowSummary{
		k("status_unrev"):  {hash: "h1", status: "unreviewed", evidence: ""},
		k("status_miss"):   {hash: "h2", status: "missing", evidence: "read"},
		k("status_na"):     {hash: "h3", status: "unreviewed", evidence: ""},
		k("ev_drop"):       {hash: "h4", status: "translated", evidence: "read"},
		k("ev_scope_drop"): {hash: "h5", status: "covered", evidence: "read:macos"},
		k("hash_changed"):  {hash: "NEW", status: "unreviewed", evidence: ""},
		k("allowed_id"):    {hash: "h7", status: "unreviewed", evidence: ""},
		k("upgrade_ok"):    {hash: "h8", status: "translated", evidence: "unit"},
	}
	allow := map[string]bool{
		"port/ledger/tao/src/a.tsv#allowed_id": true,
	}
	problems := compareLedgerRows(base, cur, allow)
	if len(problems) != 5 {
		t.Fatalf("got %d problems (%v), want 5", len(problems), problems)
	}
}

func TestCheckRegressionsRealPR248Case(t *testing.T) {
	root := filepath.Join("..", "..")
	if err := exec.Command("git", "-C", root, "cat-file", "-e", "47125774^{commit}").Run(); err != nil {
		t.Skip("historical commit 47125774 not present")
	}
	if err := exec.Command("git", "-C", root, "cat-file", "-e", "cc3a348f^{commit}").Run(); err != nil {
		t.Skip("historical commit cc3a348f not present")
	}
	problems, err := checkRegressions(root, "47125774", "cc3a348f", true)
	if err != nil {
		t.Fatalf("checkRegressions failed: %v", err)
	}
	var statusReg, evReg int
	for _, p := range problems {
		if strings.Contains(p, "status regressed") {
			statusReg++
		} else if strings.Contains(p, "evidence regressed") {
			evReg++
		}
	}
	if statusReg != 142 || evReg != 1 {
		t.Fatalf("47125774..cc3a348f got status=%d evidence=%d (total=%d), want status=142 evidence=1 (sample: %v)",
			statusReg, evReg, len(problems), problems[:min(5, len(problems))])
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func writeTSV(t *testing.T, dir, rel string, rows ...string) {
	t.Helper()
	up := filepath.Join(dir, "port", "upstream.json")
	if _, err := os.Stat(up); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(up), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(up, []byte("[]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	content := header + "\n" + strings.Join(rows, "\n") + "\n"
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRegressionsMergeBase(t *testing.T) {
	dir := t.TempDir()
	const tsv = "port/ledger/c/src/a.tsv"
	rowUnrev := "1\tlinux\tfn\tfoo\th1\tunreviewed\t\t\t\t"
	rowChecked := "1\tlinux\tfn\tfoo\th1\ttranslated\tunit\t\tinternal/port/c/a.go#Foo\tok"

	runGit(t, dir, "init", "-b", "main")
	writeTSV(t, dir, tsv, rowUnrev)
	runGit(t, dir, "add", tsv)
	runGit(t, dir, "commit", "-m", "initial")

	// Branch feat from initial before main upgrades foo.
	runGit(t, dir, "checkout", "-b", "feat")
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("work"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "other.txt")
	runGit(t, dir, "commit", "-m", "feat work")

	// main upgrades foo after feat forked.
	runGit(t, dir, "checkout", "main")
	writeTSV(t, dir, tsv, rowChecked)
	runGit(t, dir, "add", tsv)
	runGit(t, dir, "commit", "-m", "main checks foo")

	// Case 1: feat is behind main -> merge-base must pass; raw -no-merge-base must fail.
	runGit(t, dir, "checkout", "feat")
	problems, err := checkRegressions(dir, "main", "", true)
	if err != nil {
		t.Fatalf("behind-base merge-base check failed: %v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("behind-base with merge-base got %v, want 0 problems", problems)
	}
	rawProblems, err := checkRegressions(dir, "main", "", false)
	if err != nil {
		t.Fatalf("behind-base raw check failed: %v", err)
	}
	if len(rawProblems) != 1 {
		t.Fatalf("behind-base without merge-base got %d problems (%v), want 1", len(rawProblems), rawProblems)
	}

	// Case 2: feat merges main, and the merge commit sets foo back to unreviewed (like PR 248 / GitHub merge ref).
	runGit(t, dir, "merge", "--no-ff", "--no-commit", "main")
	writeTSV(t, dir, tsv, rowUnrev)
	runGit(t, dir, "add", tsv)
	runGit(t, dir, "commit", "-m", "merge main and accidentally reset foo")
	problems, err = checkRegressions(dir, "main", "", true)
	if err != nil {
		t.Fatalf("merge-then-reset check failed: %v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "foo: status regressed") {
		t.Fatalf("merge-then-reset got %v, want 1 foo status regression", problems)
	}

	// Case 3: feat resets foo in a follow-up commit after merging main.
	runGit(t, dir, "reset", "--hard", "HEAD~1")
	runGit(t, dir, "merge", "--no-ff", "main", "-m", "clean merge")
	writeTSV(t, dir, tsv, rowUnrev)
	runGit(t, dir, "add", tsv)
	runGit(t, dir, "commit", "-m", "regress foo after merge")
	problems, err = checkRegressions(dir, "main", "", true)
	if err != nil {
		t.Fatalf("post-merge reset check failed: %v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "foo: status regressed") {
		t.Fatalf("post-merge reset got %v, want 1 foo status regression", problems)
	}
}

func TestCheckRegressionsTrailerWithSpaces(t *testing.T) {
	dir := t.TempDir()
	const tsv = "port/ledger/c/src/a.tsv"

	runGit(t, dir, "init", "-b", "main")
	writeTSV(t, dir, tsv,
		"1\tlinux\ttrait\ttrait Foo::bar\th1\ttranslated\tunit\t\tinternal/port/c/a.go#Foo\tok",
		"2\tlinux\ttrait\ttrait Foo::baz\th2\ttranslated\tunit\t\tinternal/port/c/a.go#Baz\tok",
	)
	runGit(t, dir, "add", tsv)
	runGit(t, dir, "commit", "-m", "base")

	runGit(t, dir, "checkout", "-b", "feat")
	writeTSV(t, dir, tsv,
		"1\tlinux\ttrait\ttrait Foo::bar\th1\tunreviewed\t\t\t\t",
		"2\tlinux\ttrait\ttrait Foo::baz\th2\tunreviewed\t\t\t\t",
	)
	runGit(t, dir, "add", tsv)
	runGit(t, dir, "commit", "-m", "reset trait rows\n\nAllow-Ledger-Regression: "+tsv+"#trait Foo::bar")

	problems, err := checkRegressions(dir, "main", "", true)
	if err != nil {
		t.Fatalf("checkRegressions failed: %v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "trait Foo::baz") {
		t.Fatalf("got %v, want only trait Foo::baz (trait Foo::bar allowed by trailer)", problems)
	}
}
