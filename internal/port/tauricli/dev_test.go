// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauricli

import (
	"context"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

func TestSetupDevHookWaitBuiltinAndEnv(t *testing.T) {
	dist := t.TempDir()
	var gotCmd util.Command
	var gotWait bool
	var stopped, closed, reloaded int
	var gotOverlay []string

	opts := DevSetupOptions{Target: "aarch64-linux-android"}
	cfg := DevSetupConfig{
		BeforeDevScript:        "npm run dev",
		BeforeDevCWD:           "web",
		BeforeDevWait:          false,
		FrontendDistDir:        dist,
		BuildRunner:            "my-runner",
		AdditionalWatchFolders: []string{"extra"},
	}
	session, err := SetupDev(context.Background(), &opts, cfg, DevSetupDeps{
		Dirs:            Dirs{Frontend: "/proj", Tauri: "/proj/src"},
		HostGOOS:        "linux",
		PlatformVersion: "1.0",
		Env:             map[string]string{"TAURI_DEV_HOST": "192.168.1.5"},
		StartHook: func(_ context.Context, cmd util.Command, wait bool) (func(), error) {
			gotCmd = cmd
			gotWait = wait
			return func() { stopped++ }, nil
		},
		StartBuiltinServer: func(dir string, ip net.IP, port *uint16) (net.Addr, func() error, error) {
			if dir != dist || !ip.Equal(net.IPv4(127, 0, 0, 1)) || port != nil {
				t.Fatalf("unexpected builtin args: dir=%q ip=%v port=%v", dir, ip, port)
			}
			return &net.TCPAddr{IP: ip, Port: 1430}, func() error { closed++; return nil }, nil
		},
		ReloadConfig: func(overlays []string) error {
			reloaded++
			gotOverlay = append([]string(nil), overlays...)
			return nil
		},
		DialTimeout: func(context.Context, string, string, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatalf("SetupDev: %v", err)
	}
	wantHookDir := filepath.Join("/proj/src", "web")
	if gotWait || gotCmd.Program != "sh" || gotCmd.Dir != wantHookDir {
		t.Fatalf("unexpected hook: wait=%v program=%q args=%v dir=%q (want %q)", gotWait, gotCmd.Program, gotCmd.Args, gotCmd.Dir, wantHookDir)
	}
	if gotCmd.Env["TAURI_DEV_HOST"] != "192.168.1.5" || gotCmd.Env["TAURI_ENV_DEBUG"] != "true" || gotCmd.Env["TAURI_ENV_TARGET_TRIPLE"] != "aarch64-linux-android" {
		t.Fatalf("unexpected hook env: %+v", gotCmd.Env)
	}
	if session.DevURL == nil || session.DevURL.String() != "http://127.0.0.1:1430" {
		t.Fatalf("DevURL = %v", session.DevURL)
	}
	if opts.Runner != "my-runner" || !slices.Equal(opts.AdditionalWatchFolders, []string{"extra"}) {
		t.Fatalf("opts not updated: %+v", opts)
	}
	if reloaded != 1 || len(gotOverlay) != 1 || !strings.Contains(gotOverlay[0], "http://127.0.0.1:1430") {
		t.Fatalf("overlay reload mismatch: reloaded=%d overlays=%v", reloaded, gotOverlay)
	}
	session.Stop()
	session.Stop()
	if stopped != 1 || closed != 1 {
		t.Fatalf("expected idempotent stop=1 close=1, got stopped=%d closed=%d", stopped, closed)
	}
}

func TestWaitForDevServerRetriesMessagesAndLimit(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:5173")
	var warns []string
	attempts := 0
	err := WaitForDevServer(context.Background(), u, DevSetupDeps{
		DialTimeout: func(context.Context, string, string, time.Duration) error {
			attempts++
			return errors.New("connection refused")
		},
		Sleep: func(context.Context, time.Duration) error { return nil },
		Warn:  func(m string) { warns = append(warns, m) },
	})
	if err == nil || !strings.Contains(err.Error(), "Could not connect to `http://127.0.0.1:5173` after 180s.") {
		t.Fatalf("unexpected timeout error: %v", err)
	}
	if attempts != DevServerWaitMaxAttempts {
		t.Fatalf("attempts = %d, want %d", attempts, DevServerWaitMaxAttempts)
	}
	if len(warns) == 0 || warns[0] != "Waiting for your frontend dev server to start on http://127.0.0.1:5173..." {
		t.Fatalf("unexpected warns: %v", warns)
	}

	// Waiting cleans up hook and stops on context cancel.
	var stopped int
	ctx, cancel := context.WithCancel(context.Background())
	_, err = SetupDev(ctx, &DevSetupOptions{}, DevSetupConfig{
		BeforeDevScript: "npm run dev",
		DevURL:          u,
	}, DevSetupDeps{
		Dirs: Dirs{Frontend: "/proj"},
		StartHook: func(context.Context, util.Command, bool) (func(), error) {
			return func() { stopped++ }, nil
		},
		DialTimeout: func(context.Context, string, string, time.Duration) error {
			cancel()
			return errors.New("refused")
		},
	})
	if !errors.Is(err, context.Canceled) || stopped != 1 {
		t.Fatalf("expected cancel cleanup: err=%v stopped=%d", err, stopped)
	}

	// ReloadConfig failure cleans up both background hook and built-in dev server (mutation M14).
	reloadErr := errors.New("reload failed")
	var rStopped, rClosed int
	_, err = SetupDev(context.Background(), &DevSetupOptions{}, DevSetupConfig{
		BeforeDevScript: "npm run dev",
		FrontendDistDir: t.TempDir(),
	}, DevSetupDeps{
		Dirs: Dirs{Frontend: "/proj", Tauri: "/proj/src"},
		StartHook: func(context.Context, util.Command, bool) (func(), error) {
			return func() { rStopped++ }, nil
		},
		StartBuiltinServer: func(_ string, ip net.IP, _ *uint16) (net.Addr, func() error, error) {
			return &net.TCPAddr{IP: ip, Port: 1430}, func() error { rClosed++; return nil }, nil
		},
		ReloadConfig: func([]string) error { return reloadErr },
	})
	if !errors.Is(err, reloadErr) || rStopped != 1 || rClosed != 1 {
		t.Fatalf("expected reload cleanup: err=%v stopped=%d closed=%d", err, rStopped, rClosed)
	}
}
