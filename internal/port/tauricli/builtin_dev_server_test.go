// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauricli

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/notify"
)

func TestStartBuiltinDevServerServesAndBlocksTraversal(t *testing.T) {
	root := t.TempDir()
	dist := filepath.Join(root, "dist")
	if err := os.MkdirAll(filepath.Join(dist, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html><head></head><body>home</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "sub", "index.html"), []byte("<html><head></head><body>sub</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	var zero uint16
	srv, err := StartBuiltinDevServer(dist, net.IPv4(127, 0, 0, 1), &zero)
	if err != nil {
		t.Fatalf("StartBuiltinDevServer: %v", err)
	}
	defer srv.Close()

	// Root returns index.html with text/html and injected reload script.
	resp, err := http.Get(srv.URL() + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	wantWSURL := fmt.Sprintf("ws://%s/__tauri_cli", srv.Addr.String())
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(body), "home") || !strings.Contains(string(body), wantWSURL) {
		t.Fatalf("GET / = (%d, %q, %q)", resp.StatusCode, resp.Header.Get("Content-Type"), string(body))
	}

	// Subdirectory resolves sub/index.html.
	resp, err = http.Get(srv.URL() + "/sub")
	if err != nil {
		t.Fatalf("GET /sub: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "sub") {
		t.Fatalf("GET /sub = (%d, %q)", resp.StatusCode, string(body))
	}

	// Disallowed Host header, invalid/overflowing ports, and malformed colons return 403 Forbidden (incl. M31).
	for _, badHost := range []string{"evil.example", "127.0.0.1:notaport", "127.0.0.1:99999", "127.0.0.1:0", "127.0.0.1:", "::1", "evil:foo.localhost", "[::1]:bad", "127.0.0.1:80:80"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL()+"/", nil)
		req.Host = badHost
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET bad host %q: %v", badHost, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("bad host %q status = %d, want 403", badHost, resp.StatusCode)
		}
	}

	// Valid bracketed IPv6 loopback without port remains allowed.
	req, _ := http.NewRequest(http.MethodGet, srv.URL()+"/", nil)
	req.Host = "[::1]"
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET valid [::1]: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid [::1] status = %d, want 200", resp.StatusCode)
	}

	// Traversal path does not expose secret.txt outside dist.
	resp, err = http.Get(srv.URL() + "/../secret.txt")
	if err != nil {
		t.Fatalf("GET traversal: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(body), "nope") {
		t.Fatalf("traversal leaked secret.txt: %q", string(body))
	}

	// Explicit occupied port fails with exact upstream message.
	busyPort := uint16(srv.Addr.(*net.TCPAddr).Port)
	if _, err := StartBuiltinDevServer(dist, net.IPv4(127, 0, 0, 1), &busyPort); err == nil || !strings.Contains(err.Error(), "Couldn't bind to ") {
		t.Fatalf("busy port err = %v", err)
	}

	// Close is idempotent.
	if err := srv.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	_ = srv.Close()
}

func TestBuiltinDevServerReloadWebSocket(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html><head></head><body>ok</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	var zero uint16
	srv, err := StartBuiltinDevServer(dist, net.IPv4(127, 0, 0, 1), &zero)
	if err != nil {
		t.Fatalf("StartBuiltinDevServer: %v", err)
	}
	defer srv.Close()

	// Cross-origin WebSocket upgrade and invalid Host port must be rejected with 403 Forbidden.
	for _, tc := range []struct{ host, origin string }{
		{srv.Addr.String(), "https://evil.example"},
		{"127.0.0.1:notaport", "http://127.0.0.1"},
		{"127.0.0.1:99999", "http://127.0.0.1"},
		{"::1", "http://127.0.0.1"},
		{"evil:foo.localhost", "http://localhost"},
	} {
		badConn, err := net.DialTimeout("tcp", srv.Addr.String(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(badConn, "GET /__tauri_cli HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", tc.host, tc.origin)
		badResp, err := http.ReadResponse(bufio.NewReader(badConn), nil)
		_ = badConn.Close()
		if err != nil {
			t.Fatal(err)
		}
		badResp.Body.Close()
		if badResp.StatusCode != http.StatusForbidden {
			t.Fatalf("WS host=%q origin=%q status = %d, want 403", tc.host, tc.origin, badResp.StatusCode)
		}
	}

	// Allowed origin upgrades to 101 and receives {"reload": true} on NotifyReload.
	_, br := connectReload(t, srv)
	srv.NotifyReload()
	expectReload(t, br)

	// Verify isAllowedOrigin accepts tauri:// and tauri.localhost.
	if !isAllowedOrigin("tauri://localhost", "127.0.0.1", 1430) {
		t.Fatal("expected tauri://localhost origin allowed")
	}
	if !isAllowedOrigin("http://tauri.localhost", "127.0.0.1", 1430) {
		t.Fatal("expected http://tauri.localhost origin allowed")
	}
}

func TestBuiltinDevServerParsesHostHeader(t *testing.T) {
	for _, tc := range []struct {
		raw, uri, host string
		port           int
	}{
		{"127.0.0.1:1430", "/", "127.0.0.1", 1430},
		{"[::1]:1430", "/", "::1", 1430},
		{"LocalHost", "/", "localhost", 0},
		{"", "/", "", 0},
		{"", "http://127.0.0.1:1430/", "127.0.0.1", 1430},
	} {
		u, err := url.Parse(tc.uri)
		if err != nil {
			t.Fatal(err)
		}
		got, port := requestHostAndPort(&http.Request{Host: tc.raw, URL: u})
		if got != tc.host || port != tc.port {
			t.Errorf("requestHostAndPort(%q, %q) = (%q, %d), want (%q, %d)", tc.raw, tc.uri, got, port, tc.host, tc.port)
		}
	}
}

func connectReload(t *testing.T, srv *BuiltinDevServer) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", srv.Addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprintf(conn, "GET /__tauri_cli HTTP/1.1\r\nHost: %s\r\nOrigin: http://%s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", srv.Addr.String(), srv.Addr.String())
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("WS upgrade status = %d, want 101", resp.StatusCode)
	}

	// Wait briefly for server readLoop registration, then trigger reload.
	deadline := time.Now().Add(time.Second)
	for {
		srv.mu.Lock()
		n := len(srv.clients)
		srv.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("reload client not registered")
		}
		time.Sleep(5 * time.Millisecond)
	}

	return conn, br
}

func expectReload(t *testing.T, br *bufio.Reader) {
	t.Helper()
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		t.Fatalf("read WS frame header: %v", err)
	}
	if hdr[0] != 0x81 {
		t.Fatalf("WS frame byte0 = 0x%x, want 0x81 (FIN+text)", hdr[0])
	}
	payload := make([]byte, hdr[1]&0x7F)
	if _, err := io.ReadFull(br, payload); err != nil {
		t.Fatalf("read WS frame payload: %v", err)
	}
	if string(payload) != `{"reload": true}` {
		t.Fatalf("WS reload payload = %q, want %q", string(payload), `{"reload": true}`)
	}

}

// FSEvents may deliver changes from immediately before subscription.
// Opening the file can send Created before WriteFile writes the first
// byte. On macOS wait for the content change on a separate watch so that
// the dev server cannot mistake that write for a later reload.
func writeInitialAsset(t *testing.T, path string) {
	t.Helper()
	ready := make(chan struct{}, 1)
	w, err := notify.New(func(e notify.Event, _ error) {
		written := e.Kind.Type == "create"
		if runtime.GOOS == "darwin" {
			written = e.Kind == notify.DataContent
		}
		if written && len(e.Paths) == 1 && filepath.Base(e.Paths[0]) == filepath.Base(path) {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := w.Watch(filepath.Dir(path), false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ready:
	case <-time.After(6 * time.Second):
		t.Fatal("did not observe the initial asset write")
	}
}

func TestBuiltinDevServerReloadsNestedChanges(t *testing.T) {
	dist := t.TempDir()
	nested := filepath.Join(dist, "scripts", "src")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(nested, "app.js")
	writeInitialAsset(t, file)
	// Enumerate the new directories before watching. On Windows their
	// first lookup after creation can report Modify(Any) for both of
	// them, even in the Rust watcher and without reading app.js.
	for _, dir := range []string{filepath.Dir(nested), nested} {
		if _, err := os.ReadDir(dir); err != nil {
			t.Fatal(err)
		}
	}
	var zero uint16
	srv, err := StartBuiltinDevServer(dist, nil, &zero)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	conn, br := connectReload(t, srv)
	// A normal page serving its own assets must never trigger a reload loop.
	resp, err := http.Get(srv.URL() + "/scripts/src/app.js")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(body) != "first" {
		t.Fatalf("serve nested asset: status %d, body %q, error %v", resp.StatusCode, body, err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(1600 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := br.Peek(1); !os.IsTimeout(err) {
		t.Fatalf("read triggered reload or lost connection: %v", err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(6 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// Save through a temporary file as an editor does. The Tauri CLI
	// checks the first event in the batch, which on Linux can be Open
	// for writes performed in place.
	saved := filepath.Join(nested, ".save.js")
	for _, v := range []string{"second", "third"} {
		if err := os.WriteFile(saved, []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(saved, file); err != nil {
		t.Fatal(err)
	}
	expectReload(t, br)
	// tauri-cli 2 broadcasts once per non-access batch from
	// notify-debouncer-full 0.6.0, which expires each event individually on
	// a 250ms ticker. A temp-file save can therefore emit one reload for
	// creating the temp file and a second for renaming it, then go quiet.
	if err := conn.SetReadDeadline(time.Now().Add(600 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := br.Peek(1); err == nil {
		expectReload(t, br)
		if err := conn.SetReadDeadline(time.Now().Add(600 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		if _, err := br.Peek(1); !os.IsTimeout(err) {
			t.Fatalf("reloads continued without a change: %v", err)
		}
	} else if !os.IsTimeout(err) {
		t.Fatalf("lost connection or unexpected error after reload: %v", err)
	}
	resp, err = http.Get(srv.URL() + "/scripts/src/app.js")
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(body) != "third" {
		t.Fatalf("serve updated nested asset: status %d, body %q, error %v", resp.StatusCode, body, err)
	}
}

// Regression test for debouncer.go:247 folding a later write into a waiting
// create event while keeping the create event's older timestamp. A reload for
// another file sent in between must not cause the updated file's reload to be
// dropped.
func TestBuiltinDevServerReloadsFileCreatedThenModifiedAcrossReload(t *testing.T) {
	dist := t.TempDir()
	fileA := filepath.Join(dist, "a.js")
	fileB := filepath.Join(dist, "b.js")
	var zero uint16
	srv, err := StartBuiltinDevServer(dist, net.IPv4(127, 0, 0, 1), &zero)
	if err != nil {
		t.Fatalf("StartBuiltinDevServer: %v", err)
	}
	defer srv.Close()

	conn, br := connectReload(t, srv)
	if err := conn.SetReadDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}

	// Create A at ~0s, then B at ~0.7s (before A's 1s debounced reload fires).
	tStart := time.Now()
	if err := os.WriteFile(fileA, []byte("a1"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(tStart.Add(700 * time.Millisecond)))
	if err := os.WriteFile(fileB, []byte("b1"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reload #1 fires for A at ~1.0s-1.25s while B's create event (~0.7s) is still waiting.
	expectReload(t, br)

	// Modify B immediately after reload #1. The debouncer folds this modify into
	// B's waiting create event, keeping its ~0.7s timestamp.
	if err := os.WriteFile(fileB, []byte("b2"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Reload #2 must still fire so the page receives b2 instead of keeping b1.
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	expectReload(t, br)
}
