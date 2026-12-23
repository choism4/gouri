// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/dev.rs::setup (lines 136-325).

package tauricli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
)

const (
	// DevServerWaitMaxAttempts matches src/dev.rs:297.
	DevServerWaitMaxAttempts = 90
	// DevServerWaitInterval matches src/dev.rs:295.
	DevServerWaitInterval = 2 * time.Second
	// DevServerDialTimeout matches src/dev.rs:296.
	DevServerDialTimeout = 1 * time.Second
)

// DevSetupOptions mirrors the fields of crate::dev::Options read and mutated
// by src/dev.rs::setup.
type DevSetupOptions struct {
	Runner                 string
	Target                 string
	Features               []string
	ExitOnPanic            bool
	Config                 []string
	ReleaseMode            bool
	Args                   []string
	NoDevServerWait        bool
	NoWatch                bool
	AdditionalWatchFolders []string
	NoDevServer            bool
	Port                   *uint16
	Host                   net.IP
}

// DevSetupConfig carries the ConfigMetadata fields read by src/dev.rs::setup.
type DevSetupConfig struct {
	BeforeDevScript        string
	BeforeDevCWD           string
	BeforeDevWait          bool
	DevURL                 *url.URL
	FrontendDistDir        string
	BuildRunner            string
	AdditionalWatchFolders []string
}

// DevSetupDeps injects external hooks and clocks so SetupDev is testable
// without real processes, servers, or sleeps.
// Child start/stop MUST be routed through StartHook (the single seam in
// internal/mobilecli/process.go).
type DevSetupDeps struct {
	Dirs Dirs
	// SetWorkingDir is optional; when non-nil it is called with Dirs.Tauri.
	SetWorkingDir func(dir string) error
	// CheckMismatchedPackages is optional and unimplemented here pending
	// coordinator direction on Go/npm package version semantics.
	CheckMismatchedPackages func(frontendDir, tauriDir string) error
	// Env holds extra variables (e.g. interface.Env()) merged into the
	// beforeDevCommand child process environment.
	Env map[string]string
	// HostGOOS defaults to runtime.GOOS.
	HostGOOS string
	// PlatformVersion populates TAURI_ENV_PLATFORM_VERSION.
	PlatformVersion string
	// StartHook starts beforeDevCommand (blocking when wait is true; returning an
	// idempotent stop function when wait is false).
	StartHook func(ctx context.Context, cmd util.Command, wait bool) (stop func(), err error)
	// StartBuiltinServer overrides StartBuiltinDevServer for tests.
	StartBuiltinServer func(dir string, ip net.IP, port *uint16) (net.Addr, func() error, error)
	// ReloadConfig is called after the built-in dev server injects its devUrl overlay.
	ReloadConfig func(overlays []string) error
	// DialTimeout overrides TCP dialing during dev server wait for tests.
	DialTimeout func(ctx context.Context, network, addr string, timeout time.Duration) error
	// Sleep overrides sleeping between wait attempts for tests.
	Sleep func(ctx context.Context, d time.Duration) error
	// LookupAddr resolves domain names to IPs during dev server wait.
	LookupAddr func(ctx context.Context, host string) ([]string, error)
	Info       func(string)
	Warn       func(string)
	Error      func(string)
}

// DevSession owns the background beforeDevCommand handle and optional built-in
// static dev server started by SetupDev.
type DevSession struct {
	DevURL       *url.URL
	NotifyReload func()

	mu          sync.Mutex
	stopHook    func()
	closeServer func() error
	stopped     bool
}

// Stop terminates the background beforeDevCommand (via StartHook's stop
// callback) and closes the built-in dev server. Safe to call multiple times or
// on a nil receiver.
func (s *DevSession) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	stopHook := s.stopHook
	closeServer := s.closeServer
	s.stopHook = nil
	s.closeServer = nil
	s.mu.Unlock()

	if stopHook != nil {
		stopHook()
	}
	if closeServer != nil {
		_ = closeServer()
	}
}

// SetupDev translates tauri-cli 2.12.6 src/dev.rs::setup.
// On error after starting beforeDevCommand or the built-in dev server, it
// cleans up both before returning.
func SetupDev(ctx context.Context, opts *DevSetupOptions, cfg DevSetupConfig, deps DevSetupDeps) (*DevSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts == nil {
		return nil, errors.New("dev setup: nil options")
	}
	session := &DevSession{DevURL: cfg.DevURL}

	if deps.CheckMismatchedPackages != nil {
		check := deps.CheckMismatchedPackages
		feDir, tauriDir := deps.Dirs.Frontend, deps.Dirs.Tauri
		errLog := deps.Error
		go func() {
			if err := check(feDir, tauriDir); err != nil && errLog != nil {
				errLog(err.Error())
			}
		}()
	}

	if deps.SetWorkingDir != nil && deps.Dirs.Tauri != "" {
		if err := deps.SetWorkingDir(deps.Dirs.Tauri); err != nil {
			return nil, fmt.Errorf("failed to set current directory: %w", err)
		}
	}

	if cfg.BeforeDevScript != "" {
		if deps.StartHook == nil {
			return nil, errors.New("dev setup: StartHook is required to run beforeDevCommand")
		}
		cwd := cfg.BeforeDevCWD
		if cwd == "" {
			cwd = deps.Dirs.Frontend
		} else if !filepath.IsAbs(cwd) {
			// Upstream src/dev.rs:148 calls set_current_dir(dirs.tauri) before
			// running beforeDevCommand, matching src/build.rs:163.
			if deps.Dirs.Tauri != "" {
				cwd = filepath.Join(deps.Dirs.Tauri, cwd)
			} else if deps.Dirs.Frontend != "" {
				cwd = filepath.Join(deps.Dirs.Frontend, cwd)
			}
		}
		host := deps.HostGOOS
		if host == "" {
			host = runtime.GOOS
		}
		if deps.Info != nil {
			deps.Info(fmt.Sprintf("Running BeforeDevCommand (`%s`)", cfg.BeforeDevScript))
		}
		cmd := helpers.HookCommand(host, cfg.BeforeDevScript, cwd, opts.Target, deps.PlatformVersion, !opts.ReleaseMode)
		if len(deps.Env) > 0 {
			if cmd.Env == nil {
				cmd.Env = make(map[string]string, len(deps.Env))
			}
			maps.Copy(cmd.Env, deps.Env)
		}
		stop, err := deps.StartHook(ctx, cmd, cfg.BeforeDevWait)
		if err != nil {
			session.Stop()
			return nil, formatHookExitError("beforeDevCommand", cfg.BeforeDevScript, err)
		}
		if stop != nil {
			session.stopHook = stop
		}
	}

	if opts.Runner == "" {
		opts.Runner = cfg.BuildRunner
	}

	devURL := cfg.DevURL
	if !opts.NoDevServer && devURL == nil && cfg.FrontendDistDir != "" {
		if info, err := os.Stat(cfg.FrontendDistDir); err == nil && info.IsDir() {
			ip := opts.Host
			if ip == nil {
				ip = net.IPv4(127, 0, 0, 1)
			}
			var (
				addr    net.Addr
				closeFn func() error
			)
			if deps.StartBuiltinServer != nil {
				addr, closeFn, err = deps.StartBuiltinServer(cfg.FrontendDistDir, ip, opts.Port)
			} else {
				var srv *BuiltinDevServer
				srv, err = StartBuiltinDevServer(cfg.FrontendDistDir, ip, opts.Port)
				if err == nil {
					addr = srv.Addr
					closeFn = srv.Close
					session.NotifyReload = srv.NotifyReload
				}
			}
			if err != nil {
				session.Stop()
				return nil, fmt.Errorf("failed to start builtin dev server: %w", err)
			}
			session.closeServer = closeFn
			serverURL := "http://" + addr.String()
			parsed, err := url.Parse(serverURL)
			if err != nil {
				session.Stop()
				return nil, fmt.Errorf("invalid builtin dev server URL %q: %w", serverURL, err)
			}
			devURL = parsed
			session.DevURL = parsed

			overlayBytes, _ := json.Marshal(map[string]any{
				"build": map[string]any{
					"devUrl": serverURL,
				},
			})
			opts.Config = append(opts.Config, string(overlayBytes))
			if deps.ReloadConfig != nil {
				if err := deps.ReloadConfig(opts.Config); err != nil {
					session.Stop()
					return nil, err
				}
			}
		}
	}

	if !opts.NoDevServerWait && devURL != nil {
		if err := WaitForDevServer(ctx, devURL, deps); err != nil {
			session.Stop()
			return nil, err
		}
	}

	if len(opts.AdditionalWatchFolders) == 0 && len(cfg.AdditionalWatchFolders) > 0 {
		opts.AdditionalWatchFolders = append(opts.AdditionalWatchFolders, cfg.AdditionalWatchFolders...)
	}

	return session, nil
}

// WaitForDevServer mirrors the TCP wait loop in tauri-cli 2.12.6 src/dev.rs:265-315.
func WaitForDevServer(ctx context.Context, devURL *url.URL, deps DevSetupDeps) error {
	if devURL == nil {
		return nil
	}
	host := devURL.Hostname()
	if host == "" {
		return fmt.Errorf("no host name in the dev URL `%s`", devURL.String())
	}
	port := devURL.Port()
	if port == "" {
		switch strings.ToLower(devURL.Scheme) {
		case "http", "ws":
			port = "80"
		case "https", "wss":
			port = "443"
		default:
			return fmt.Errorf("no port number in the dev URL `%s`", devURL.String())
		}
	}

	var addrs []string
	if ip := net.ParseIP(host); ip != nil {
		addrs = []string{net.JoinHostPort(ip.String(), port)}
	} else {
		lookup := deps.LookupAddr
		if lookup == nil {
			lookup = net.DefaultResolver.LookupHost
		}
		ips, err := lookup(ctx, host)
		if err != nil || len(ips) == 0 {
			return fmt.Errorf("failed to resolve the dev URL host `%s`: %w", host, err)
		}
		for _, resolved := range ips {
			addrs = append(addrs, net.JoinHostPort(resolved, port))
		}
	}

	dialFn := deps.DialTimeout
	if dialFn == nil {
		dialFn = func(dctx context.Context, network, addr string, timeout time.Duration) error {
			d := net.Dialer{Timeout: timeout}
			conn, err := d.DialContext(dctx, network, addr)
			if err != nil {
				return err
			}
			_ = conn.Close()
			return nil
		}
	}
	sleepFn := deps.Sleep
	if sleepFn == nil {
		sleepFn = func(sctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-sctx.Done():
				return sctx.Err()
			case <-t.C:
				return nil
			}
		}
	}

	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, addr := range addrs {
			if err := dialFn(ctx, "tcp", addr, DevServerDialTimeout); err == nil {
				return nil
			}
		}
		if i%3 == 1 && deps.Warn != nil {
			deps.Warn(fmt.Sprintf("Waiting for your frontend dev server to start on %s...", devURL.String()))
		}
		if i+1 == DevServerWaitMaxAttempts {
			totalSecs := int((time.Duration(DevServerWaitMaxAttempts) * DevServerWaitInterval).Seconds())
			return fmt.Errorf(
				"Could not connect to `%s` after %ds. Please make sure that is the URL to your dev server.",
				devURL.String(),
				totalSecs,
			)
		}
		if err := sleepFn(ctx, DevServerWaitInterval); err != nil {
			return err
		}
	}
}
