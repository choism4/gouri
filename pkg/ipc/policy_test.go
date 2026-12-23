package ipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestOriginFromURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"gouri://localhost/index.html?x=1", "gouri://localhost"},
		{"https://Example.COM:443/app/view", "https://example.com"},
		{"http://example.com:80/foo", "http://example.com"},
		{"http://localhost:1420/hub", "http://localhost:1420"},
		{"https://sub.example.com:8443/", "https://sub.example.com:8443"},
		{"file:///tmp/demo/index.html", "file://"},
		{"about:blank", "about:blank"},
	}
	for _, tc := range cases {
		if got := OriginFromURL(tc.raw); got != tc.want {
			t.Errorf("OriginFromURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestMatchOriginPatterns(t *testing.T) {
	cases := []struct {
		pattern string
		origin  string
		pageURL string
		want    bool
	}{
		{"*", "https://any.example.com", "", true},
		{"gouri://localhost", "gouri://localhost", "gouri://localhost/index.html", true},
		{"gouri://localhost", "https://evil.example.com", "https://evil.example.com/", false},
		{"http://localhost:*", "http://localhost:1420", "", true},
		{"http://localhost:*", "http://localhost:5173", "", true},
		{"http://localhost:*", "https://localhost:1420", "", false},
		{"https://*.example.com", "https://app.example.com", "", true},
		{"https://*.example.com", "https://a.b.example.com", "", true},
		{"https://*.example.com", "https://example.com", "", false},
		{"https://*.example.com", "https://evil-example.com", "", false},
		{"https://trusted.example.com/app/*", "https://trusted.example.com", "https://trusted.example.com/app/settings", true},
		{"https://trusted.example.com/app/*", "https://trusted.example.com", "https://trusted.example.com/other", false},
		{"file://", "file://", "file:///tmp/index.html", true},
	}
	for _, tc := range cases {
		if got := MatchOrigin(tc.pattern, tc.origin, tc.pageURL); got != tc.want {
			t.Errorf("MatchOrigin(%q, %q, %q) = %v, want %v", tc.pattern, tc.origin, tc.pageURL, got, tc.want)
		}
	}
}

func TestIPCPolicyAuthorizationAndBridgeGating(t *testing.T) {
	// 1. Without a policy only the application's own commands work, from its own page.
	var nilPol *IPCPolicy
	if err := nilPol.Authorize("main", "gouri://localhost", "", "anything"); err != nil {
		t.Fatalf("nil policy unexpectedly denied: %v", err)
	}
	if !nilPol.ShouldInjectBridge("main") {
		t.Fatal("nil policy should inject bridge")
	}

	emptyPol := &IPCPolicy{}
	for _, p := range []*IPCPolicy{nilPol, emptyPol} {
		if err := p.Authorize("main", "https://example.com", "", "anything"); err == nil {
			t.Fatal("a policy without rules allowed another site")
		}
		if err := p.Authorize("main", "gouri://localhost", "", "plugin:fs|remove"); err == nil {
			t.Fatal("a policy without rules allowed a plugin command")
		}
	}

	// 2. Scoped multi-window policy.
	pol := &IPCPolicy{
		DisableIPCWindows: []string{"untrusted-*"},
		Rules: []CapabilityRule{
			{
				ID:                "prefs",
				Windows:           []string{"preferences"},
				AllowedOrigins:    []string{"gouri://localhost", "http://localhost:*"},
				AllowedCommands:   []string{"prefs_*", "plugin:dialog|open"},
				DeniedCommands:    []string{"prefs_reset_all"},
				AllowGlobalBridge: true,
			},
			{
				ID:                "empty-cmds",
				Windows:           []string{"sandbox"},
				AllowedOrigins:    []string{"https://trusted.example.com"},
				AllowedCommands:   []string{},
				AllowGlobalBridge: false,
			},
		},
	}

	if pol.ShouldInjectBridge("untrusted-oauth") {
		t.Fatal("DisableIPCWindows should disable bridge injection")
	}
	if pol.ShouldInjectBridge("sandbox") {
		t.Fatal("empty AllowedCommands + AllowGlobalBridge=false should disable bridge injection")
	}
	if pol.ShouldInjectBridge("unknown") {
		t.Fatal("unmatched window should not inject bridge when policy has rules")
	}
	if !pol.ShouldInjectBridge("preferences") {
		t.Fatal("preferences window should inject bridge")
	}

	origins, restricted := pol.AllowedOriginsForWindow("preferences")
	if !restricted || len(origins) != 2 {
		t.Fatalf("AllowedOriginsForWindow(preferences) = (%v, %v), want 2 restricted origins", origins, restricted)
	}

	// Allowed cases
	if err := pol.Authorize("preferences", "gouri://localhost", "gouri://localhost/prefs.html", "prefs_get"); err != nil {
		t.Fatalf("expected prefs_get on preferences from gouri://localhost to succeed: %v", err)
	}
	if err := pol.Authorize("preferences", "http://localhost:1420", "", "plugin:dialog|open"); err != nil {
		t.Fatalf("expected plugin:dialog|open on preferences from http://localhost:1420 to succeed: %v", err)
	}

	// Denied cases
	deniedCases := []struct {
		name    string
		win     string
		origin  string
		pageURL string
		cmd     string
	}{
		{"disabled window", "untrusted-oauth", "gouri://localhost", "", "prefs_get"},
		{"explicit deny overrides wildcard", "preferences", "gouri://localhost", "", "prefs_reset_all"},
		{"unlisted command", "preferences", "gouri://localhost", "", "plugin:fs|readTextFile"},
		{"wrong origin on trusted window", "preferences", "https://evil.example.com", "https://evil.example.com/", "prefs_get"},
		{"unlisted window", "other", "gouri://localhost", "", "prefs_get"},
		{"empty AllowedCommands means 0 allowed", "sandbox", "https://trusted.example.com", "", "anything"},
	}
	for _, tc := range deniedCases {
		err := pol.Authorize(tc.win, tc.origin, tc.pageURL, tc.cmd)
		if err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), "ipc permission denied:") {
			t.Errorf("%s: error = %q, want prefix 'ipc permission denied:'", tc.name, err.Error())
		}
	}
}

func TestRouterEnforcesPolicyBeforeHandlersAndSpoofing(t *testing.T) {
	r := NewRouter()
	var called atomic.Int32
	var fallbackCalled atomic.Int32

	r.Bind("prefs_save", func(ctx context.Context, _ json.RawMessage) (any, error) {
		called.Add(1)
		return WindowLabelFromContext(ctx), nil
	})
	r.SetFallback(func(_ context.Context, cmd string, _ json.RawMessage) (any, error) {
		fallbackCalled.Add(1)
		return cmd, nil
	})

	r.SetPolicy(&IPCPolicy{
		Rules: []CapabilityRule{
			{
				Windows:         []string{"preferences"},
				AllowedOrigins:  []string{"gouri://localhost"},
				AllowedCommands: []string{"prefs_*"},
			},
		},
	})

	// 1. Disallowed window trying to spoof windowLabel in JSON envelope!
	nativeCtx := WithNativeWindowLabel(context.Background(), "remote")
	nativeCtx = WithOrigin(nativeCtx, "https://remote.example.com")
	spoofPayload := []byte(`{"id":"1","cmd":"prefs_save","windowLabel":"preferences"}`)
	resp := r.HandleRaw(nativeCtx, spoofPayload)
	if resp.OK {
		t.Fatalf("expected spoofed remote window request to be rejected, got OK: %+v", resp)
	}
	if !strings.Contains(resp.Error, ErrCodePermissionDenied) || !strings.Contains(resp.Error, "ipc permission denied:") {
		t.Fatalf("unexpected error response: %+v", resp)
	}
	if called.Load() != 0 {
		t.Fatalf("handler executed %d times despite permission denial", called.Load())
	}

	// 2. Fallback command denied before fallback runs.
	prefCtx := WithNativeWindowLabel(context.Background(), "preferences")
	prefCtx = WithOrigin(prefCtx, "gouri://localhost")
	resp = r.Handle(prefCtx, core.InvokeRequest{ID: "2", Cmd: "secret_fallback"})
	if resp.OK || fallbackCalled.Load() != 0 {
		t.Fatalf("fallback ran despite denial: resp=%+v fallbackCalled=%d", resp, fallbackCalled.Load())
	}

	// 3. Allowed command succeeds and sees native window label.
	resp = r.HandleRaw(prefCtx, []byte(`{"id":"3","cmd":"prefs_save","windowLabel":"main"}`))
	if !resp.OK || resp.Data != "preferences" {
		t.Fatalf("expected OK with native label 'preferences', got %+v", resp)
	}

	// 4. HandleWithOrigin sets native window label and origin cleanly.
	resp = r.HandleWithOrigin(context.Background(), "preferences", "https://evil.example.com", core.InvokeRequest{
		ID:  "4",
		Cmd: "prefs_save",
	})
	if resp.OK {
		t.Fatalf("expected wrong origin via HandleWithOrigin to be denied, got %+v", resp)
	}
}

func TestParseTauriCapabilitiesDir(t *testing.T) {
	dir := t.TempDir()
	capJSON := `{
  "identifier": "main-cap",
  "windows": ["main", "prefs"],
  "remote": {
    "urls": ["https://trusted.example.com/*"]
  },
  "permissions": [
    "core:default",
    "dialog:allow-open",
    {"identifier": "fs:allow-read-text-file"}
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, "default.json"), []byte(capJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	pol, err := ParseTauriCapabilitiesDir(dir)
	if err != nil {
		t.Fatalf("ParseTauriCapabilitiesDir failed: %v", err)
	}
	if pol == nil || len(pol.Rules) != 1 {
		t.Fatalf("unexpected policy: %+v", pol)
	}

	if err := pol.Authorize("main", "gouri://localhost", "gouri://localhost/", "plugin:dialog|open"); err != nil {
		t.Fatalf("expected plugin:dialog|open on main: %v", err)
	}
	if err := pol.Authorize("prefs", "https://trusted.example.com", "https://trusted.example.com/settings", "plugin:fs|readTextFile"); err != nil {
		t.Fatalf("expected plugin:fs|readTextFile on trusted remote URL: %v", err)
	}
	if err := pol.Authorize("other", "gouri://localhost", "", "plugin:dialog|open"); err == nil {
		t.Fatal("expected unlisted window 'other' to be denied")
	}
	if err := pol.Authorize("main", "https://evil.example.com", "https://evil.example.com/", "plugin:dialog|open"); err == nil {
		t.Fatal("expected untrusted origin to be denied")
	}
}

func TestBuildOriginCheckedBootstrap(t *testing.T) {
	js := BuildOriginCheckedBootstrap([]string{"gouri://localhost", "http://localhost:*"}, []string{
		`window.__GOURI__ = { ok: true };`,
	})
	if !strings.Contains(js, `"gouri://localhost"`) || !strings.Contains(js, `window.__GOURI__ = { ok: true };`) {
		t.Fatalf("unexpected bootstrap JS:\n%s", js)
	}
}
