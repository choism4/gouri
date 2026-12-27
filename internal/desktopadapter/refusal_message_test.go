package desktopadapter

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/url"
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
