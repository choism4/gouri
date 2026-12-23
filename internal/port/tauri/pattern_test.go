// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"regexp"
	"strings"
	"testing"
)

var uuidV4Re = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestPatternAndScripts(t *testing.T) {
	if IsolationIframeSrcDomain != "localhost" {
		t.Fatalf("IsolationIframeSrcDomain = %q", IsolationIframeSrcDomain)
	}

	bf := NewBrownfieldPattern()
	bfObj := PatternObjectFrom(&bf)
	if bfObj.Pattern != "brownfield" || bfObj.Side != "" {
		t.Fatalf("bfObj = %+v", bfObj)
	}
	bfJS, err := RenderPatternScript(bfObj)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bfJS, `value: __tauriDeepFreeze({"pattern":"brownfield"})`) || strings.Contains(bfJS, "__TEMPLATE_pattern__") {
		t.Fatalf("unexpected brownfield script:\n%s", bfJS)
	}

	iso1, err := NewIsolationPattern("isolation", nil, &IsolationKeys{AESGCMKey: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	iso2, err := NewIsolationPattern("isolation", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !uuidV4Re.MatchString(iso1.Key) || !uuidV4Re.MatchString(iso2.Key) {
		t.Fatalf("keys not UUID v4: %q, %q", iso1.Key, iso2.Key)
	}
	if iso1.Key == iso2.Key {
		t.Fatalf("expected distinct random keys, got %q twice", iso1.Key)
	}
	isoObj := PatternObjectFrom(&iso1)
	if isoObj.Pattern != "isolation" || isoObj.Side != IsolationSideOriginal {
		t.Fatalf("isoObj = %+v", isoObj)
	}
	isoJS, err := RenderPatternScript(isoObj)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(isoJS, `{"pattern":"isolation","side":"original"}`) {
		t.Fatalf("unexpected isolation script:\n%s", isoJS)
	}

	if got := FormatRealSchemaForOS("isolation", false, "darwin"); got != "isolation://localhost/" {
		t.Fatalf("darwin schema = %q", got)
	}
	if got := FormatRealSchemaForOS("isolation", false, "windows"); got != "http://isolation.localhost/" {
		t.Fatalf("windows http schema = %q", got)
	}
	if got := FormatRealSchemaForOS("isolation", true, "windows"); got != "https://isolation.localhost/" {
		t.Fatalf("windows https schema = %q", got)
	}
	if got := FormatRealSchemaForOS("isolation", true, "android"); got != "https://isolation.localhost/" {
		t.Fatalf("android https schema = %q", got)
	}
	// Assert exact pattern.js contract text (kills pattern.js text mutation).
	for _, needle := range []string{
		"Object.defineProperty(window.__TAURI_INTERNALS__, '__TAURI_PATTERN__'",
		"__tauriDeepFreeze(",
	} {
		if !strings.Contains(bfJS, needle) {
			t.Fatalf("pattern.js missing %q:\n%s", needle, bfJS)
		}
	}
}
