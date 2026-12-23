// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauricli

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	conn, err := net.DialTimeout("tcp", srv.Addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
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
		if n == 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	srv.NotifyReload()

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

	// Verify isAllowedOrigin accepts tauri:// and tauri.localhost.
	if !isAllowedOrigin("tauri://localhost", "127.0.0.1", 1430) {
		t.Fatal("expected tauri://localhost origin allowed")
	}
	if !isAllowedOrigin("http://tauri.localhost", "127.0.0.1", 1430) {
		t.Fatal("expected http://tauri.localhost origin allowed")
	}
}
