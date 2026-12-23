// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/dev/builtin_dev_server.rs.
// Serves static files from frontendDist when no devUrl is configured.
// Live-reload WebSocket injection is intentionally omitted here because the
// file-watcher subsystem belongs to the future interface/rust.rs port.

package tauricli

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

const defaultBuiltinDevPort = 1430

// BuiltinDevServer is a running static file server for frontendDist.
type BuiltinDevServer struct {
	Addr     net.Addr
	server   *http.Server
	listener net.Listener
}

// URL returns the http:// URL of the running server.
func (s *BuiltinDevServer) URL() string {
	return "http://" + s.Addr.String()
}

// Close shuts down the server and closes its listener. Safe to call multiple times.
func (s *BuiltinDevServer) Close() error {
	if s == nil || s.server == nil {
		return nil
	}
	return s.server.Close()
}

// StartBuiltinDevServer mirrors tauri-cli 2.12.6 src/dev/builtin_dev_server.rs::start.
// When port is nil, binds to the first available port starting at 1430.
// When port is non-nil, binds strictly to that port or returns
// "Couldn't bind to <port> on <ip>".
func StartBuiltinDevServer(dir string, ip net.IP, port *uint16) (*BuiltinDevServer, error) {
	canonDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to canonicalize path %s: %w", dir, err)
	}
	if ip == nil {
		ip = net.IPv4(127, 0, 0, 1)
	}

	autoPort := port == nil
	curPort := defaultBuiltinDevPort
	if !autoPort {
		curPort = int(*port)
	}

	var ln net.Listener
	for {
		addrStr := net.JoinHostPort(ip.String(), strconv.Itoa(curPort))
		ln, err = net.Listen("tcp", addrStr)
		if err == nil {
			break
		}
		if !autoPort {
			return nil, fmt.Errorf("Couldn't bind to %d on %s", curPort, ip)
		}
		if curPort >= 65535 {
			return nil, fmt.Errorf("Couldn't bind to any port on %s: %w", ip, err)
		}
		curPort++
	}

	tcpAddr := ln.Addr().(*net.TCPAddr)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		host := requestHost(r)
		if host == "" || !isAllowedHost(host, tcpAddr) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusForbidden)
			return
		}

		decoded, err := url.PathUnescape(r.URL.Path)
		if err != nil {
			decoded = r.URL.Path
		}
		rel := decoded
		if rel != "/" {
			rel = strings.TrimPrefix(rel, "/")
		}

		candidates := []string{
			filepath.Join(canonDir, filepath.FromSlash(rel)),
			filepath.Join(canonDir, filepath.FromSlash(rel+".html")),
			filepath.Join(canonDir, filepath.FromSlash(rel), "index.html"),
			filepath.Join(canonDir, "index.html"),
		}
		var data []byte
		for _, cand := range candidates {
			b, rerr := readFileScoped(cand, canonDir)
			if rerr == nil {
				data = b
				break
			}
		}
		if data == nil {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotFound)
			return
		}

		mimeURI := rel
		if mimeURI == "/" {
			mimeURI = "index.html"
		}
		ct := tauriutils.ParseMimeTypeWithFallback(data, mimeURI, tauriutils.MimeOctetStream)
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	return &BuiltinDevServer{
		Addr:     tcpAddr,
		server:   srv,
		listener: ln,
	}, nil
}

func readFileScoped(path, scope string) ([]byte, error) {
	canon, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(scope, canon)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return nil, os.ErrPermission
	}
	info, err := os.Stat(canon)
	if err != nil || info.IsDir() {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(canon)
}

func requestHost(r *http.Request) string {
	raw := r.Host
	if raw == "" {
		raw = r.URL.Host
	}
	if raw == "" {
		return ""
	}
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return strings.ToLower(host)
}

func isAllowedHost(host string, address *net.TCPAddr) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || address.IP.IsUnspecified() || ip.Equal(address.IP) {
		return true
	}
	return false
}
