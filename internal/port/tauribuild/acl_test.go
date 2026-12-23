// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestSuggestIdentifierUpstream(t *testing.T) {
	defaultCandidates := []string{
		"fs:allow-read-text-file",
		"fs:allow-write-text-file",
		"fs:default",
		"core:default",
		"core:event:allow-listen",
	}

	t.Run("suggests_on_missing_trailing_character", func(t *testing.T) {
		got, ok := suggestIdentifier("fs:allow-read-text-fil", defaultCandidates)
		if !ok || got != "fs:allow-read-text-file" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
	})

	t.Run("suggests_nearest_candidate_for_typo", func(t *testing.T) {
		got, ok := suggestIdentifier("fs:allow-read-text-fiel", defaultCandidates)
		if !ok || got != "fs:allow-read-text-file" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
	})

	t.Run("picks_the_closest_candidate", func(t *testing.T) {
		c := []string{"core:event:allow-listen", "core:event:allow-unlisten"}
		got, ok := suggestIdentifier("core:event:allow-listenx", c)
		if !ok || got != "core:event:allow-listen" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
	})

	t.Run("no_suggestion_for_read_write_mismatch", func(t *testing.T) {
		if got, ok := suggestIdentifier("fs:allow-read-text-file", []string{"fs:allow-write-text-file"}); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("no_suggestion_for_listen_unlisten_mismatch", func(t *testing.T) {
		if got, ok := suggestIdentifier("core:event:allow-listen", []string{"core:event:allow-unlisten"}); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("suggests_transposed_letters_in_action", func(t *testing.T) {
		got, ok := suggestIdentifier("core:event:allow-lisetn", []string{"core:event:allow-listen"})
		if !ok || got != "core:event:allow-listen" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
	})

	t.Run("no_suggestion_for_different_hyphenation", func(t *testing.T) {
		if got, ok := suggestIdentifier("fs:allow-readtext-file", []string{"fs:allow-read-text-file"}); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("short_action_components_must_match_exactly", func(t *testing.T) {
		if got, ok := suggestIdentifier("core:window:allow-on", []string{"core:window:allow-in"}); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("no_suggestion_for_totally_different_identifier", func(t *testing.T) {
		if got, ok := suggestIdentifier("totally-unrelated", defaultCandidates); ok {
			t.Fatalf("expected none, got %q", got)
		}
		if got, ok := suggestIdentifier("", defaultCandidates); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("no_suggestion_for_incomplete_permission", func(t *testing.T) {
		if got, ok := suggestIdentifier("fs:allow", defaultCandidates); ok {
			t.Fatalf("expected none, got %q", got)
		}
		if got, ok := suggestIdentifier("fs:allow-foo", defaultCandidates); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("no_suggestion_for_different_namespace", func(t *testing.T) {
		if got, ok := suggestIdentifier("xx:allow-read-text-file", defaultCandidates); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("suggests_for_namespace_typo", func(t *testing.T) {
		c := []string{"core:window:allow-set-title", "dialog:default"}
		if got, ok := suggestIdentifier("core:windw:allow-set-title", c); !ok || got != "core:window:allow-set-title" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
		if got, ok := suggestIdentifier("dialgo:default", c); !ok || got != "dialog:default" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
	})

	t.Run("no_namespace_typo_suggestion_when_namespace_exists", func(t *testing.T) {
		c := []string{"core:window:allow-close", "core:webview:allow-print"}
		if got, ok := suggestIdentifier("core:window:allow-print", c); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("suggests_missing_allow_prefix", func(t *testing.T) {
		c := []string{"core:window:allow-set-title", "core:window:deny-set-title", "allow-echo"}
		if got, ok := suggestIdentifier("core:window:set-title", c); !ok || got != "core:window:allow-set-title" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
		if got, ok := suggestIdentifier("core:window:set-titel", c); !ok || got != "core:window:allow-set-title" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
		if got, ok := suggestIdentifier("echo", c); !ok || got != "allow-echo" {
			t.Fatalf("got (%q, %v)", got, ok)
		}
	})

	t.Run("no_suggestion_without_candidates", func(t *testing.T) {
		if got, ok := suggestIdentifier("fs:allow-read", nil); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})

	t.Run("exact_match_is_never_suggested", func(t *testing.T) {
		if got, ok := suggestIdentifier("fs:default", defaultCandidates); ok {
			t.Fatalf("expected none, got %q", got)
		}
	})
}

func TestNormalizeDepPluginName(t *testing.T) {
	cases := []struct {
		key  string
		want string
		ok   bool
	}{
		{"DEP_TAURI_CORE__CORE_PLUGIN___PERMISSION_FILES_PATH", "core", true},
		{"DEP_TAURI_FS__CORE_PLUGIN___PERMISSION_FILES_PATH", "fs", true},
		{"DEP_TAURI_PLUGIN_DIALOG_PERMISSION_FILES_PATH", "dialog", true},
		{"DEP_MY_PLUG_GLOBAL_SCOPE_SCHEMA_PATH", "my-plug", true},
		{"OTHER_VAR", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeDepPluginName(tc.key)
		if ok != tc.ok || got != tc.want {
			t.Errorf("normalizeDepPluginName(%q) = (%q, %v), want (%q, %v)", tc.key, got, ok, tc.want, tc.ok)
		}
	}
}

func TestBuildACLContainmentAndDepEnv(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "out")
	depDir := filepath.Join(tmp, "dep")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(depDir, 0o755); err != nil {
		t.Fatal(err)
	}

	permFile := filepath.Join(depDir, "hello.toml")
	if err := os.WriteFile(permFile, []byte("[[permission]]\nidentifier = \"allow-hi\"\ncommands.allow = [\"hi\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listFile := filepath.Join(depDir, "list.json")
	if err := os.WriteFile(listFile, []byte(`["hello.toml"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	scopeFile := filepath.Join(depDir, "global-scope.json")
	if err := os.WriteFile(scopeFile, []byte(`{"type":"string"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	capDir := filepath.Join(tmp, "caps")
	if err := os.MkdirAll(capDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(capDir, "main.json"), []byte(`{"identifier":"main","windows":["main"],"permissions":["hello:allow-hi"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	env := newFakeEnv(tmp, map[string]string{
		"TARGET":                             "x86_64-unknown-linux-gnu",
		"DEP_HELLO_PERMISSION_FILES_PATH":    listFile,
		"DEP_HELLO_GLOBAL_SCOPE_SCHEMA_PATH": scopeFile,
	})
	deps := Deps{
		Env:       env,
		WriteRoot: outDir,
	}
	attrs := NewAttributes().
		CapabilitiesPathPattern(filepath.Join(capDir, "*")).
		AppManifest(NewAppManifest().Commands("local_cmd"))

	// Pre-create a stale allowed-commands.json to verify unset REMOVE_UNUSED_COMMANDS removes it.
	staleAllowed := filepath.Join(outDir, "allowed-commands.json")
	if err := os.WriteFile(staleAllowed, []byte(`{"commands":["stale"],"has_app_acl":false}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var res BuildResult
	if err := BuildACL(outDir, tauriutils.TargetLinux, tauriutils.DefaultConfig(), attrs, deps, &res); err != nil {
		t.Fatalf("BuildACL failed: %v", err)
	}
	for _, rel := range []string{
		filepath.Join("gen", "schemas", "acl-manifests.json"),
		filepath.Join("gen", "schemas", "capabilities.json"),
		filepath.Join("permissions", "autogenerated", "local_cmd.toml"),
		"acl-manifests.json",
		"capabilities.json",
	} {
		if !pathExists(filepath.Join(outDir, rel)) {
			t.Errorf("expected %s inside outDir", rel)
		}
	}
	if pathExists(staleAllowed) {
		t.Fatal("expected stale allowed-commands.json to be removed when REMOVE_UNUSED_COMMANDS is unset")
	}
	// Ensure nothing was written to tmp/gen or tmp/permissions outside outDir.
	if pathExists(filepath.Join(tmp, "gen")) || pathExists(filepath.Join(tmp, "permissions")) {
		t.Fatal("BuildACL wrote outside WriteRoot")
	}

	// Verify plugin name escaping rejects ..
	badAttrs := NewAttributes().Plugin("../escape", NewInlinedPlugin().Commands("x"))
	if err := BuildACL(outDir, tauriutils.TargetLinux, tauriutils.DefaultConfig(), badAttrs, deps, &res); err == nil || !strings.Contains(err.Error(), "outside output root") {
		t.Fatalf("expected containment error for ../escape plugin, got %v", err)
	}
}

func TestACLPerFileSymlinkEscapeProtection(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "out")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(outside, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	danglingTarget := filepath.Join(outside, "never-created.json")

	// Try creating symlinks; skip only on Windows if unprivileged.
	probe := filepath.Join(tmp, "probe-link")
	if err := os.Symlink(sentinel, probe); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_ = os.Remove(probe)

	cases := []struct {
		name   string
		rel    string
		target string
		attrs  Attributes
	}{
		{
			name:   "target_schema_symlink",
			rel:    filepath.Join("gen", "schemas", "linux-schema.json"),
			target: sentinel,
			attrs:  NewAttributes(),
		},
		{
			name:   "group_schema_dangling_symlink",
			rel:    filepath.Join("gen", "schemas", "desktop-schema.json"),
			target: danglingTarget,
			attrs:  NewAttributes(),
		},
		{
			name:   "autogenerated_command_symlink",
			rel:    filepath.Join("permissions", "autogenerated", "ping.toml"),
			target: sentinel,
			attrs:  NewAttributes().AppManifest(NewAppManifest().Commands("ping")),
		},
		{
			name:   "app_permission_list_symlink",
			rel:    filepath.Join("app-manifest", "__app__-permission-files"),
			target: sentinel,
			attrs:  NewAttributes(),
		},
		{
			name:   "acl_manifests_json_symlink",
			rel:    filepath.Join("gen", "schemas", "acl-manifests.json"),
			target: sentinel,
			attrs:  NewAttributes(),
		},
		{
			name:   "acl_manifests_json_dangling_symlink",
			rel:    filepath.Join("gen", "schemas", "acl-manifests.json"),
			target: danglingTarget,
			attrs:  NewAttributes(),
		},
		{
			name:   "capabilities_json_symlink",
			rel:    filepath.Join("gen", "schemas", "capabilities.json"),
			target: sentinel,
			attrs:  NewAttributes(),
		},
		{
			name:   "capabilities_json_dangling_symlink",
			rel:    filepath.Join("gen", "schemas", "capabilities.json"),
			target: danglingTarget,
			attrs:  NewAttributes(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caseOut := filepath.Join(tmp, "case-"+tc.name)
			linkPath := filepath.Join(caseOut, tc.rel)
			if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tc.target, linkPath); err != nil {
				t.Fatal(err)
			}
			env := newFakeEnv(tmp, map[string]string{"TARGET": "x86_64-unknown-linux-gnu"})
			deps := Deps{Env: env, WriteRoot: caseOut}
			var res BuildResult
			err := BuildACL(caseOut, tauriutils.TargetLinux, tauriutils.DefaultConfig(), tc.attrs, deps, &res)
			if err == nil || !strings.Contains(err.Error(), "outside output root") {
				t.Fatalf("expected symlink escape refusal for %s, got %v", tc.rel, err)
			}
			if got, rerr := os.ReadFile(sentinel); rerr != nil || string(got) != "untouched" {
				t.Fatalf("sentinel modified: %q err=%v", got, rerr)
			}
			if pathExists(danglingTarget) {
				t.Fatalf("dangling outside target was created: %s", danglingTarget)
			}
		})
	}
}

func TestReadPermissionsStrictJSON(t *testing.T) {
	tmp := t.TempDir()
	cases := []struct {
		name    string
		list    string
		perm    string
		wantSub string
	}{
		{name: "list_null", list: "null", wantSub: "invalid type: null, expected a sequence"},
		{name: "list_object", list: "{}", wantSub: "invalid type: map, expected a sequence"},
		{name: "list_non_string_item", list: "[123]", wantSub: "invalid type: integer, expected a string"},
		{name: "perm_null", list: `["p.json"]`, perm: "null", wantSub: "expected a struct"},
		{name: "perm_duplicate_field", list: `["p.json"]`, perm: `{"permission":[],"permission":[]}`, wantSub: "duplicate field"},
		{name: "perm_field_null", list: `["p.json"]`, perm: `{"permission":null}`, wantSub: "invalid type: null, expected a sequence"},
		{name: "set_field_null", list: `["p.json"]`, perm: `{"set":null}`, wantSub: "invalid type: null, expected a sequence"},
		{name: "perm_wrong_type", list: `["p.json"]`, perm: `{"permission":"bad"}`, wantSub: "invalid type: string, expected a sequence"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(tmp, tc.name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			listPath := filepath.Join(dir, "list.json")
			if err := os.WriteFile(listPath, []byte(tc.list), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.perm != "" {
				if err := os.WriteFile(filepath.Join(dir, "p.json"), []byte(tc.perm), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			env := newFakeEnv(tmp, map[string]string{
				"DEP_DEMO_PERMISSION_FILES_PATH": listPath,
			})
			_, err := readPermissionsFromEnv(env, defaultTOMLParser{})
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSub, err)
			}
		})
	}
}
