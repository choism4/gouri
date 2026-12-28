package desktopadapter

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestTauriPageRefusalText(t *testing.T) {
	// The global app.defaultWindowIcon() promise on a release build rejects
	// with this string under core:default. The developer log is more detailed.
	const cmd = "plugin:app|default_window_icon"
	const want = "Command plugin:app|default_window_icon not allowed by ACL"
	files := fstest.MapFS{"main.json": {Data: []byte(`{"identifier":"main-cap","windows":["main"],"permissions":["core:default"]}`)}}
	policy, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		tauri, debug bool
		policy       *ipc.IPCPolicy
	}{
		{"release", true, false, policy},
		{"release-empty", true, false, nil},
		{"dev-empty", true, true, nil},
		{"go-empty", false, false, nil},
		{"dev", true, true, policy},
		{"go-page", false, false, policy},
		{"custom-policy", true, false, &ipc.IPCPolicy{DefaultDeny: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			opts := IPCOptions{Policy: tc.policy, Logger: slog.New(slog.NewTextHandler(&log, nil))}
			p, v, r := policyFixture(t, opts)
			ctx := &tauri.Context{Authority: p.Authority}
			if _, err := ConnectIPC(opts)(nil, ctx, Application{UseTauriOrigin: tc.tauri}); err != nil {
				t.Fatal(err)
			}
			p.Policy = ctx.DocumentPolicy
			p.Debug = tc.debug
			r.Command = cmd
			if tc.tauri {
				r.Sender.URL = "tauri://localhost/"
				r.URL, _ = url.Parse(r.Sender.URL)
			}
			result, got := p.Authorize(v, r)
			if _, _, ok := result.For(v); ok || v.calls != 0 {
				t.Fatal("denied command was dispatched")
			}
			if tc.name == "release" || tc.name == "release-empty" {
				if got != want {
					t.Errorf("page got %q, want %q", got, want)
				}
			} else if !strings.HasPrefix(got, ipc.ErrCodePermissionDenied+": ") {
				t.Errorf("missing diagnostic on page: %q", got)
			}
			for _, fragment := range []string{"ipc_permission_denied", ipc.ErrCodePermissionDenied, cmd} {
				if !strings.Contains(log.String(), fragment) {
					t.Errorf("missing %q in diagnostic %s", fragment, &log)
				}
			}
		})
	}
}

func TestSourceDebugACLRefusals(t *testing.T) {
	fs := fstest.MapFS{"main.json": {Data: []byte(`[
  {"identifier":"library","windows":["main"],"permissions":["reader:docs"]},
  {"identifier":"other","windows":["z","prefs"],"permissions":["reader:write","reader:export"]}
  ]`)}}
	cfg := core.Config{}
	cfg.App.TauriWindowDefaults = true
	cfg.App.UseTauriOrigin = true
	cfg.Build.TauriFeatures = &core.TauriFeatures{}
	cfg.Build.TauriCrateVersion = "2.12.7"
	cfg.App.Security.InlinedPlugins = map[string]json.RawMessage{"reader": json.RawMessage(`{
 "permissions":{
 "close":{"identifier":"close","commands":{"deny":["close_item"]}},
 "write":{"identifier":"write","commands":{"allow":["save_file"]}},
 "export":{"identifier":"export","commands":{"allow":["save_file"]}},
 "read":{"identifier":"read","commands":{"allow":["open_item"]}}},
 "permission_sets":{"docs":{"identifier":"docs","permissions":["read","close"]}}}`)}
	policy, err := ipc.LoadProjectCapabilities(fs, ".", cfg)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	opts := IPCOptions{Policy: policy, Logger: slog.New(slog.NewTextHandler(&log, nil))}
	p, v, r := policyFixture(t, opts)
	app, err := ConvertConfig(cfg, Settings{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := buildRuntimeAuthority(policy, "linux", &app)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &tauri.Context{Dev: true, Authority: auth}
	if _, err := ConnectIPC(opts)(nil, ctx, app); err != nil {
		t.Fatal(err)
	}
	p.Policy, p.Authority, p.Debug = ctx.DocumentPolicy, ctx.Authority, true
	// A hot policy change must retain the source project's command
	// definitions, version and inlined manifests for development errors.
	host := App{built: app, authority: auth, ipc: ctx.DocumentPolicy.(*policySlot), opts: Options{
		Settings: Settings{GOOS: "linux", DevMode: true},
		IPC: func(b *tauri.Builder, _ *tauri.Context, _ func(string) (IPCAccess, error)) (*tauri.Builder, error) {
			return b, nil
		},
	}}
	if err := host.replacePolicy(policy); err != nil {
		t.Fatal(err)
	}
	r.Sender.URL = "tauri://localhost/"
	r.URL, _ = url.Parse(r.Sender.URL)
	for cmd, want := range map[string]string{
		"plugin:app|identifier":            "app.identifier not allowed. Permissions associated with this command: core:app:allow-identifier, core:app:default",
		"plugin:reader|close_item":         "reader.close_item explicitly denied on origin local\n\nreferenced by: capability: library, permission: close",
		"plugin:reader|openItem":           "reader.openItem not allowed. Command not found",
		"plugin:reader|play":               "reader.play not allowed. Command not found",
		"plugin:path|resolve_external_bin": "path.resolve_external_bin not allowed. Command not found",
		"plugin:reader|save_file": `reader.save_file not allowed on window "main", webview "view", URL: local

allowed on: [windows: "prefs", "z", URL: local], [windows: "prefs", "z", URL: local]

referenced by: capability: other, permission: write || capability: other, permission: export`,
	} {
		r.Command = cmd
		result, reason := p.Authorize(v, r)
		if _, _, ok := result.For(v); ok || v.calls != 0 {
			t.Fatal("a refusal dispatched the command")
		}
		if reason != want {
			t.Errorf("%s: got %q, want %q", cmd, reason, want)
		}
		if !strings.Contains(log.String(), ipc.ErrCodePermissionDenied) {
			t.Error("missing host refusal")
		}
		log.Reset()
	}
	r.Command = "plugin:reader|open_item"
	if _, reason := p.Authorize(v, r); reason != "" {
		t.Errorf("allowed command failed: %s", reason)
	}
}
