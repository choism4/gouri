// Copyright handlebars-rust contributors
// SPDX-License-Identifier: MIT

package handlebars

import (
	"strings"
	"testing"
)

// TestPR147FollowUps covers serde_json's 128-level nesting limit and the
// parser mutations listed under Follow-ups in review-147-b4c3c4a.md.
func TestPR147FollowUps(t *testing.T) {
	// Nesting limit: 127 works, 128 fails (matching serde_json remaining_depth = 128).
	arr127 := strings.Repeat("[", 127) + "1" + strings.Repeat("]", 127)
	if _, err := parseSerdeJSON(arr127); err != nil {
		t.Fatalf("127 nested arrays should succeed, got %v", err)
	}
	arr128 := strings.Repeat("[", 128) + "1" + strings.Repeat("]", 128)
	if _, err := parseSerdeJSON(arr128); err == nil {
		t.Fatal("128 nested arrays must fail with recursion limit exceeded")
	}
	obj127 := strings.Repeat(`{"a":`, 127) + "1" + strings.Repeat("}", 127)
	if _, err := parseSerdeJSON(obj127); err != nil {
		t.Fatalf("127 nested objects should succeed, got %v", err)
	}
	obj128 := strings.Repeat(`{"a":`, 128) + "1" + strings.Repeat("}", 128)
	if _, err := parseSerdeJSON(obj128); err == nil {
		t.Fatal("128 nested objects must fail with recursion limit exceeded")
	}
	// Side-by-side arrays/objects must restore remainingDepth after closing.
	sideArr := "[" + strings.Repeat("[],", 299) + "[]]"
	if _, err := parseSerdeJSON(sideArr); err != nil {
		t.Fatalf("300 side-by-side arrays must succeed (depth restored), got %v", err)
	}
	sideObj := "[" + strings.Repeat("{},", 299) + "{}]"
	if _, err := parseSerdeJSON(sideObj); err != nil {
		t.Fatalf("300 side-by-side objects must succeed (depth restored), got %v", err)
	}

	// Lone low surrogate rejected directly by parseSerdeJSON (including two in a row).
	for _, bad := range []string{`"\uDC00"`, `"\uDFFF"`, `"\uDC00\uDC00"`} {
		if _, err := parseSerdeJSON(bad); err == nil {
			t.Fatalf("expected lone low surrogate error for %s", bad)
		}
	}
	// Leading zeros rejected directly by parseSerdeJSON.
	for _, bad := range []string{"01", "-01", "00"} {
		if _, err := parseSerdeJSON(bad); err == nil {
			t.Fatalf("expected leading zero error for %s", bad)
		}
	}
	// Non-string object keys rejected directly by parseSerdeJSON.
	for _, bad := range []string{`{a:1}`, `{1:2}`, `{true:1}`, `{xa":1}`} {
		if _, err := parseSerdeJSON(bad); err == nil {
			t.Fatalf("expected non-string object key error for %s", bad)
		}
	}

	// Vertical tab (0x0b) must NOT be treated as Pest WHITESPACE.
	r := New()
	if _, err := r.RenderTemplate("{{\vx}}", map[string]any{"x": "ok"}); err == nil {
		t.Fatal("expected parse error for vertical tab inside mustache")
	}
	out, err := r.RenderTemplate("\v{{x}}", map[string]any{"x": "ok"})
	if err != nil || out != "\vok" {
		t.Fatalf("vertical tab in raw text = %q err %v, want %q", out, err, "\vok")
	}

	// Comment with space between `--` and `}}` falls back to hbs_comment_compact
	// (valid per grammar.pest) and renders empty; whitespace before `--}}` also renders empty.
	if out, err := r.RenderTemplate("a{{!-- hi -- }}b", nil); err != nil || out != "ab" {
		t.Fatalf("compact comment fallback = %q err %v, want \"ab\"", out, err)
	}
	if out, err := r.RenderTemplate("a{{!-- hi \t\r\n--}}b", nil); err != nil || out != "ab" {
		t.Fatalf("valid comment = %q err %v, want \"ab\"", out, err)
	}
}
