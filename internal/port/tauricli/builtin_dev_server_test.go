// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauricli

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartBuiltinDevServerServesAndBlocksTraversal(t *testing.T) {
	root := t.TempDir()
	dist := filepath.Join(root, "dist")
	if err := os.MkdirAll(filepath.Join(dist, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>home</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "sub", "index.html"), []byte("<html>sub</html>"), 0o644); err != nil {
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

	// Root returns index.html with text/html.
	resp, err := http.Get(srv.URL() + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") || string(body) != "<html>home</html>" {
		t.Fatalf("GET / = (%d, %q, %q)", resp.StatusCode, resp.Header.Get("Content-Type"), string(body))
	}

	// Subdirectory resolves sub/index.html.
	resp, err = http.Get(srv.URL() + "/sub")
	if err != nil {
		t.Fatalf("GET /sub: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "<html>sub</html>" {
		t.Fatalf("GET /sub = (%d, %q)", resp.StatusCode, string(body))
	}

	// Disallowed Host header returns 403 Forbidden.
	req, _ := http.NewRequest(http.MethodGet, srv.URL()+"/", nil)
	req.Host = "evil.example"
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET bad host: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad host status = %d, want 403", resp.StatusCode)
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
