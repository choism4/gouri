//go:build unix

// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauricli

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestBuiltinDevServerRejectsFIFO(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html><head></head><body>home</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	fifoPath := filepath.Join(dist, "pipe.txt")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	var zero uint16
	srv, err := StartBuiltinDevServer(dist, net.IPv4(127, 0, 0, 1), &zero)
	if err != nil {
		t.Fatalf("StartBuiltinDevServer: %v", err)
	}
	defer srv.Close()

	resp, err := http.Get(srv.URL() + "/pipe.txt")
	if err != nil {
		t.Fatalf("GET fifo: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "home") && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("fifo response = (%d, %q)", resp.StatusCode, string(body))
	}
}
