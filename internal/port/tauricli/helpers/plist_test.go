// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package helpers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergePlistAndXMLRoundTrip(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "base.plist")
	baseData, err := MarshalPlistXML(map[string]any{
		"CFBundleShortVersionString": "1.0.0",
		"Flag":                       true,
		"Count":                      int64(7),
		"Ratio":                      1.5,
		"Items":                      []string{"a", "b"},
		"Raw":                        []byte("hello"),
		"Nested":                     map[string]any{"Keep": "old", "OnlyBase": true},
		"Escaped":                    `A & B <C> "D"`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(basePath, baseData, 0o644); err != nil {
		t.Fatal(err)
	}

	merged, err := MergePlist([]PlistKind{
		PlistPath(basePath),
		PlistDict(map[string]any{
			"CFBundleShortVersionString": "2.0.0",
			"Nested":                     map[string]any{"Keep": "new"},
			"Extra":                      false,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if merged["CFBundleShortVersionString"] != "2.0.0" {
		t.Fatalf("version = %v", merged["CFBundleShortVersionString"])
	}
	if merged["Escaped"] != `A & B <C> "D"` {
		t.Fatalf("escaped = %q", merged["Escaped"])
	}
	// Upstream merge_plist is shallow at the top level.
	nested, ok := merged["Nested"].(map[string]any)
	if !ok || nested["Keep"] != "new" {
		t.Fatalf("nested = %#v", merged["Nested"])
	}
	if _, leaked := nested["OnlyBase"]; leaked {
		t.Fatalf("upstream merge_plist replaces top-level key shallowly, got %#v", nested)
	}
	if string(merged["Raw"].([]byte)) != "hello" {
		t.Fatalf("raw = %q", merged["Raw"])
	}
	if merged["Extra"] != false {
		t.Fatalf("extra = %v", merged["Extra"])
	}
}

func TestParsePlistXMLErrors(t *testing.T) {
	if _, err := ParsePlistXML([]byte("")); err == nil {
		t.Fatal("expected error for empty input")
	}
	if _, err := ParsePlistXML([]byte(`<plist version="1.0"><string>not-a-dict</string></plist>`)); err == nil {
		t.Fatal("expected error for non-dict root")
	}
	if _, err := MergePlist([]PlistKind{PlistPath(filepath.Join(t.TempDir(), "missing.plist"))}); err == nil {
		t.Fatal("expected error for missing plist file")
	}
}

func TestDateAndTruncatedPlist(t *testing.T) {
	const raw = "<plist><dict><key>Created</key><date>2024-01-02T00:00:00Z</date></dict>"
	if _, err := ParsePlistXML([]byte(raw)); err == nil {
		t.Fatal("incomplete plist")
	}
	d, e := ParsePlistXML([]byte(raw + "</plist>"))
	if e != nil {
		t.Fatal(e)
	}
	out, e := MarshalPlistXML(d)
	if e != nil || !strings.Contains(string(out), "<date>2024-01-02T00:00:00Z</date>") {
		t.Fatal(string(out), e)
	}
}
