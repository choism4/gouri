// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package html2

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/rustpath"
)

func TestHTML2RoundTripAndSelectors(t *testing.T) {
	// Textarea apparent script tag is NOT a real script element.
	doc, err := ParseDoc("<textarea><script>not a script</script></textarea><script>actual()</script>")
	if err != nil {
		t.Fatal(err)
	}
	scripts := SelectScriptTextsNotEmpty(doc)
	if !reflect.DeepEqual(scripts, []string{"actual()"}) {
		t.Fatalf("textarea scripts = %#v, want [\"actual()\"]", scripts)
	}

	// Template contents are skipped by selectors.
	doc2, err := ParseDoc("<template><script>f()</script></template><script>g()</script>")
	if err != nil {
		t.Fatal(err)
	}
	scripts2 := SelectScriptTextsNotEmpty(doc2)
	if !reflect.DeepEqual(scripts2, []string{"g()"}) {
		t.Fatalf("template scripts = %#v, want [\"g()\"]", scripts2)
	}

	// Standards mode closes <p> before <table> and inserts <tbody>.
	doc3, err := ParseDoc("<!DOCTYPE html><p>one<p>two<table><tr><td>three</table><svg viewBox=\"0 0 10 10\"></svg><title>A&nbsp;B</title>")
	if err != nil {
		t.Fatal(err)
	}
	out := string(SerializeDoc(doc3))
	for _, want := range []string{"<p>one</p><p>two</p>", "<tbody><tr><td>three</td></tr></tbody>", `viewBox="0 0 10 10"`, "A&nbsp;B"} {
		if !strings.Contains(out, want) {
			t.Errorf("SerializeDoc missing %q in:\n%s", want, out)
		}
	}

	// InjectCSP and AppendScriptToHead.
	doc4, err := ParseDoc("<html></html>")
	if err != nil {
		t.Fatal(err)
	}
	InjectCSP(doc4, "default-src 'self'")
	AppendScriptToHead(doc4, "window.x=1")
	out4 := string(SerializeDoc(doc4))
	if !strings.Contains(out4, `<meta http-equiv="Content-Security-Policy" content="default-src 'self'">`) {
		t.Errorf("InjectCSP unexpected output: %s", out4)
	}
	if !strings.Contains(out4, "<script>window.x=1</script>") {
		t.Errorf("AppendScriptToHead unexpected output: %s", out4)
	}

	// InlineIsolation joins with rustpath without cleaning `..` before OS sees it.
	dir := t.TempDir()
	hook := filepath.Join(dir, "hook.js")
	if err := os.WriteFile(hook, []byte("window.__TAURI_ISOLATION_HOOK__=p=>p;"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc5, err := ParseDoc(`<html><head><script src="/hook.js"></script></head></html>`)
	if err != nil {
		t.Fatal(err)
	}
	if err := InlineIsolation(doc5, dir, rustpath.Unix); err != nil {
		t.Fatalf("InlineIsolation: %v", err)
	}
	if !strings.Contains(string(SerializeDoc(doc5)), "window.__TAURI_ISOLATION_HOOK__=p=>p;") {
		t.Fatalf("hook script not inlined")
	}
}
