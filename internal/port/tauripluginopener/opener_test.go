package tauripluginopener

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func strPtr(s string) *string { return &s }

func TestOpenerURLSecurityBorders(t *testing.T) {
	dec := DecodeScopeEntry(nil)
	must := func(raw string) Entry {
		var v acl.Value
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		e, err := dec(v)
		if err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		return e
	}
	scope := Scope{
		Allowed: []Entry{
			must(`{"url":"mailto:*"}`),
			must(`{"url":"tel:*"}`),
			must(`{"url":"http://*"}`),
			must(`{"url":"https://*"}`),
			must(`{"url":"https://allowed-app.example/*","app":"firefox"}`),
		},
		Denied: []Entry{
			must(`{"url":"https://evil.example/*"}`),
		},
	}

	// Default allowed URLs with no `with`.
	if !scope.IsURLAllowed("https://example.invalid", nil) {
		t.Fatal("expected https URL with nil program to be allowed")
	}
	// Forbidden schemes refused.
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,<script>", "file:///etc/passwd", "parity-blocked://example"} {
		if scope.IsURLAllowed(bad, nil) {
			t.Fatalf("expected %q to be refused", bad)
		}
	}
	// Arbitrary `with` program refused when scope uses Application::Default.
	if scope.IsURLAllowed("https://example.invalid", strPtr("/tmp/url-recorder.sh")) {
		t.Fatal("expected custom `with` program to be refused under default scope")
	}
	// Denied overrides allowed.
	if scope.IsURLAllowed("https://evil.example/a", nil) {
		t.Fatal("expected denied URL to be refused")
	}
	// Specific app allowed only for matching URL + app.
	if !scope.IsURLAllowed("https://allowed-app.example/x", strPtr("firefox")) {
		t.Fatal("expected matching app to be allowed")
	}
	if scope.IsURLAllowed("https://allowed-app.example/x", strPtr("chrome")) {
		t.Fatal("expected non-matching app to be refused")
	}

	// Exact upstream error strings.
	if got := errForbiddenURL("javascript:alert(1)", nil).Error(); got != "Not allowed to open url javascript:alert(1)" {
		t.Fatalf("errForbiddenURL = %q", got)
	}
	if got := errForbiddenURL("https://example.invalid", strPtr("/tmp/x")).Error(); got != "Not allowed to open url https://example.invalid with /tmp/x" {
		t.Fatalf("errForbiddenURL(with) = %q", got)
	}
	if got := errForbiddenPath("/secret", strPtr("sh")).Error(); got != "Not allowed to open path /secret with sh" {
		t.Fatalf("errForbiddenPath = %q", got)
	}
}

func TestOpenerPathScopeAndDotfiles(t *testing.T) {
	dir := t.TempDir()
	allowed := filepath.Join(dir, "docs")
	_ = os.MkdirAll(allowed, 0o755)
	dotTrue := true
	sc := Scope{
		Allowed: []Entry{
			{IsURL: false, Path: strPtr(filepath.Join(allowed, "**")), App: Application{Kind: AppDefault}},
		},
		Denied: []Entry{
			{IsURL: false, Path: strPtr(filepath.Join(allowed, "secret.txt")), App: Application{Kind: AppDefault}},
		},
		RequireLiteralLeadingDot: &dotTrue,
	}
	if ok, err := sc.IsPathAllowed(nil, filepath.Join(allowed, "readme.txt"), nil); err != nil || !ok {
		t.Fatalf("expected allowed path, got ok=%v err=%v", ok, err)
	}
	if ok, err := sc.IsPathAllowed(nil, filepath.Join(allowed, "secret.txt"), nil); err != nil || ok {
		t.Fatalf("expected denied path to be refused, got ok=%v err=%v", ok, err)
	}
	if ok, err := sc.IsPathAllowed(nil, filepath.Join(allowed, ".env"), nil); err != nil || ok {
		t.Fatalf("expected dotfile to be refused, got ok=%v err=%v", ok, err)
	}
	if ok, err := sc.IsPathAllowed(nil, filepath.Join(allowed, "readme.txt"), strPtr("/bin/sh")); err != nil || ok {
		t.Fatalf("expected custom `with` on path to be refused, got ok=%v err=%v", ok, err)
	}
}

func TestOpenerClickScript(t *testing.T) {
	p := Init()
	for _, tc := range []struct {
		v                 string
		skipSame, inherit bool
	}{
		{"2.0.0", true, false}, {"2.5.0", true, false}, {"2.5.1", false, false}, {"2.5.4", false, false},
		{"2.7.2", false, false}, {"2.7.3", false, true}, {"", false, true},
	} {
		script := p.InitializationScriptForVersion(tc.v)
		if !strings.Contains(script, "plugin:opener|open_url") || strings.Contains(script, "window.location.origin") != tc.skipSame || strings.Contains(script, "base[target]") != tc.inherit {
			t.Errorf("wrong click listener for %q", tc.v)
		}
	}
	disabled := NewBuilder().OpenJSLinksOnClick(false).Build()
	if disabled.InitializationScript != nil || disabled.InitializationScriptForVersion != nil {
		t.Fatal("click listener enabled for opted-out opener")
	}
}
