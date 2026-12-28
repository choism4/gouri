// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/dev/builtin_dev_server.rs and
// src/dev/auto-reload.js.

package tauricli

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/notifydebouncerfull"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
)

const (
	defaultBuiltinDevPort = 1430
	wsAcceptGUID          = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	reloadPayload         = `{"reload": true}`
)

// autoReloadJS matches tauri-cli 2.12.6 src/dev/auto-reload.js.
const autoReloadJS = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// taken from https://github.com/thedodd/trunk/blob/5c799dc35f1f1d8f8d3d30c8723cbb761a9b6a08/src/autoreload.js

;(function () {
  const reload_url = '{{reload_url}}'
  const url = reload_url ? reload_url : window.location.href
  const poll_interval = 5000
  const reload_upon_connect = () => {
    window.setTimeout(() => {
      // when we successfully reconnect, we'll force a
      // reload (since we presumably lost connection to
      // tauri-cli due to it being killed)
      const ws = new WebSocket(url)
      ws.onopen = () => window.location.reload()
      ws.onclose = reload_upon_connect
    }, poll_interval)
  }

  const ws = new WebSocket(url)
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data)
    if (msg.reload) {
      window.location.reload()
    }
  }
  ws.onclose = reload_upon_connect
})()
`

// BuiltinDevServer is a running static file server for frontendDist with a
// /__tauri_cli WebSocket reload endpoint.
type BuiltinDevServer struct {
	Addr     net.Addr
	server   *http.Server
	listener net.Listener
	watcher  *notifydebouncerfull.Debouncer

	mu      sync.Mutex
	clients map[*reloadClient]struct{}
	closed  bool
}

type reloadClient struct {
	conn net.Conn
	mu   sync.Mutex
}

func (c *reloadClient) writeFrame(opcode byte, payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	header := make([]byte, 0, 10)
	header = append(header, 0x80|opcode)
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(n))
	case n <= 0xFFFF:
		header = append(header, 126, byte(n>>8), byte(n))
	default:
		header = append(header, 127)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		header = append(header, ext[:]...)
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

// URL returns the http:// URL of the running server.
func (s *BuiltinDevServer) URL() string {
	return "http://" + s.Addr.String()
}

// NotifyReload broadcasts {"reload": true} to all connected /__tauri_cli
// WebSocket clients. Call this when watched frontend files change.
func (s *BuiltinDevServer) NotifyReload() {
	if s == nil {
		return
	}
	s.mu.Lock()
	clients := make([]*reloadClient, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.Unlock()

	msg := []byte(reloadPayload)
	for _, c := range clients {
		if err := c.writeFrame(0x1, msg); err != nil {
			s.removeClient(c)
			_ = c.conn.Close()
		}
	}
}

func (s *BuiltinDevServer) addClient(c *reloadClient) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.clients[c] = struct{}{}
	return true
}

func (s *BuiltinDevServer) removeClient(c *reloadClient) {
	s.mu.Lock()
	delete(s.clients, c)
	s.mu.Unlock()
}

// Close shuts down the server, closes its listener, and disconnects all
// reload WebSocket clients. Safe to call multiple times.
func (s *BuiltinDevServer) Close() error {
	if s == nil || s.server == nil {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	clients := make([]*reloadClient, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.clients = make(map[*reloadClient]struct{})
	s.mu.Unlock()

	if s.watcher != nil {
		s.watcher.Close()
	}
	for _, c := range clients {
		_ = c.writeFrame(0x8, nil)
		_ = c.conn.Close()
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
	bds := &BuiltinDevServer{
		Addr:     tcpAddr,
		listener: ln,
		clients:  make(map[*reloadClient]struct{}),
	}

	if err := bds.watch(canonDir); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("builtin server failed to watch dir: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/__tauri_cli", func(w http.ResponseWriter, r *http.Request) {
		bds.handleWS(w, r, tcpAddr)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		host, _ := requestHostAndPort(r)
		if host == "" || !isAllowedHost(host, tcpAddr) {
			forbidden(w)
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
		if ct == tauriutils.MimeHtml.String() {
			data = injectReloadScript(data, tcpAddr)
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	bds.server = srv
	go func() {
		_ = srv.Serve(ln)
	}()

	return bds, nil
}

// watch mirrors the recursive, one-second debouncer in builtin_dev_server.rs.
// Fetching an asset produces access events on some systems. Never tell the
// page to reload because it read one of its own files.
func (s *BuiltinDevServer) watch(dir string) error {
	d, err := notifydebouncerfull.New(time.Second, func(events []notifydebouncerfull.Event, _ []error) {
		if len(events) > 0 && events[0].Kind.Type != "access" {
			s.NotifyReload()
		}
	})
	if err != nil {
		return err
	}
	if err := d.Watch(dir, true); err != nil {
		d.Close()
		return err
	}
	s.watcher = d
	return nil
}

func (s *BuiltinDevServer) handleWS(w http.ResponseWriter, r *http.Request, tcpAddr *net.TCPAddr) {
	host, port := requestHostAndPort(r)
	if host == "" || !isAllowedHost(host, tcpAddr) || !isAllowedOrigin(r.Header.Get("Origin"), host, port) {
		forbidden(w)
		return
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || key == "" {
		http.Error(w, "invalid websocket upgrade request", http.StatusBadRequest)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "websocket hijack unsupported", http.StatusInternalServerError)
		return
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return
	}

	sum := sha1.Sum([]byte(key + wsAcceptGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		_ = conn.Close()
		return
	}
	if err := brw.Flush(); err != nil {
		_ = conn.Close()
		return
	}

	client := &reloadClient{conn: conn}
	if !s.addClient(client) {
		_ = conn.Close()
		return
	}
	go s.readLoop(client, brw.Reader)
}

func (s *BuiltinDevServer) readLoop(c *reloadClient, br *bufio.Reader) {
	defer func() {
		s.removeClient(c)
		_ = c.conn.Close()
	}()
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return
		}
		opcode := hdr[0] & 0x0F
		masked := (hdr[1] & 0x80) != 0
		payloadLen := uint64(hdr[1] & 0x7F)
		switch payloadLen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(br, ext[:]); err != nil {
				return
			}
			payloadLen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(br, ext[:]); err != nil {
				return
			}
			payloadLen = binary.BigEndian.Uint64(ext[:])
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(br, mask[:]); err != nil {
				return
			}
		}
		if payloadLen > 64*1024 {
			return
		}
		var payload []byte
		if payloadLen > 0 {
			payload = make([]byte, payloadLen)
			if _, err := io.ReadFull(br, payload); err != nil {
				return
			}
			if masked {
				for i := range payload {
					payload[i] ^= mask[i%4]
				}
			}
		}
		switch opcode {
		case 0x8: // Close
			return
		case 0x9: // Ping -> Pong
			if err := c.writeFrame(0xA, payload); err != nil {
				return
			}
		}
	}
}

func injectReloadScript(htmlBytes []byte, address *net.TCPAddr) []byte {
	doc, err := html2.ParseDoc(html2.FromUTF8Lossy(htmlBytes))
	if err != nil {
		return htmlBytes
	}
	script := strings.ReplaceAll(autoReloadJS, "{{reload_url}}", fmt.Sprintf("ws://%s/__tauri_cli", address.String()))
	html2.AppendScriptToHead(doc, script)
	return html2.SerializeDoc(doc)
}

func forbidden(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusForbidden)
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
	if err != nil || !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(canon)
}

func requestHostAndPort(r *http.Request) (string, int) {
	raw := r.Host
	if raw == "" {
		raw = r.URL.Host
	}
	if raw == "" {
		return "", 0
	}
	host := raw
	port := 0
	if h, p, err := net.SplitHostPort(raw); err == nil {
		if p == "" {
			return "", 0
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return "", 0
			}
		}
		v, perr := strconv.Atoi(p)
		if perr != nil || v < 1 || v > 65535 {
			return "", 0
		}
		host = h
		port = v
	} else if strings.Contains(raw, ":") && !(strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]")) {
		// Reject malformed host:port values (e.g. IPv6 without brackets or trailing colon).
		return "", 0
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return strings.ToLower(host), port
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

// isAllowedOrigin mirrors src/dev/builtin_dev_server.rs::is_allowed_origin.
func isAllowedOrigin(rawOrigin, host string, port int) bool {
	if rawOrigin == "" {
		return true
	}
	u, err := url.Parse(rawOrigin)
	if err != nil {
		return false
	}
	originHost := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(u.Hostname(), "["), "]"))
	if originHost == "" {
		return false
	}
	if u.Scheme == "tauri" || originHost == "tauri.localhost" {
		return true
	}
	originPort := 80
	if p := u.Port(); p != "" {
		v, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		originPort = v
	} else if u.Scheme == "https" || u.Scheme == "wss" {
		originPort = 443
	}
	wantPort := port
	if wantPort == 0 {
		wantPort = 80
	}
	return originHost == host && originPort == wantPort
}
