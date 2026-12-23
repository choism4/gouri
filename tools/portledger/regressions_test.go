// Copyright 2026 Gouri contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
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
	problems, err := checkRegressions(root, "47125774", "cc3a348f")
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
