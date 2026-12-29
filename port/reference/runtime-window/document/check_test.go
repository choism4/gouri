// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package document

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// A run in which each step gives what the port must give, except for the changes.
func checked(port bool, change map[string]any) (lines []string) {
	c := Check(func(line string) { lines = append(lines, line) })
	c.Event("page load Finished", nil)
	c.Settle("page load Finished")
	for _, s := range Steps() {
		c.Cut(s.Name)
		c.Fact("eval", "ok", nil)
		for name, value := range s.Want(port) {
			if other, ok := change[s.Name+" "+name]; ok {
				value = other
			}
			c.Fact(name, value, nil)
		}
		c.Event("report", nil)
	}
	c.Cut("exit")
	c.Fact("values", Values, nil)
	return
}

func TestCheck(t *testing.T) {
	// Exercise the production quiet period and timeout without relying on a
	// loaded runner waking up between two short wall-clock deadlines.
	synctest.Test(t, checkWithClock)
}

func checkWithClock(t *testing.T) {
	failed := func(lines []string) (out []string) {
		if len(lines) != len(Steps())+2 {
			t.Errorf("%d lines: %q", len(lines), lines)
		}
		for _, line := range lines {
			if rest, ok := strings.CutPrefix(line, "FAIL "); ok {
				step, _, _ := strings.Cut(rest, ":")
				out = append(out, step)
			}
		}
		return
	}
	if got := failed(checked(true, nil)); got != nil {
		t.Errorf("failed: %q", got)
	}
	// What Tauri answers is a failure in exactly the requests that the port refuses.
	want := []string{"subframe over messages", "subframe over scheme", "no document", "old document"}
	if got := failed(checked(false, nil)); !slices.Equal(got, want) {
		t.Errorf("failed: %q", got)
	}
	for _, change := range []string{"large JSON value", "second read value", "old document ran", "next document commit", "large raw data send"} {
		if got := failed(checked(true, map[string]any{change: "other"})); len(got) != 1 || !strings.HasPrefix(change, got[0]) {
			t.Errorf("%s: %q", change, got)
		}
	}
	var lines []string
	c := Check(func(line string) { lines = append(lines, line) })
	c.Settle("report")
	if !slices.Equal(lines, []string{"FAIL launch: no report"}) {
		t.Errorf("%q", lines)
	}
}
