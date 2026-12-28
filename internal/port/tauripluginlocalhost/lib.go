// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-localhost 2.4.0, src/lib.rs, with the answers of tiny_http 0.12.0.

// Package tauripluginlocalhost translates tauri-plugin-localhost 2.4.0: a server that gives the pages of the application to
// programs on this computer.
package tauripluginlocalhost

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// Builder is Builder. Host is localhost if it is empty.
type Builder struct {
	Port uint16
	Host string
	// OnRequest may change the headers of the answer, for one request at a time. url is the path with its query, as the
	// request has it.
	OnRequest func(url string, header map[string]string)
}

// Build is build.
func (b Builder) Build() *tauri.Plugin {
	if b.Host == "" {
		b.Host = "localhost"
	}
	var server *http.Server
	return &tauri.Plugin{
		Name: "localhost",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			listener, err := b.listen()
			if err != nil {
				// Tauri goes on without the server too.
				slog.Error("the plugin localhost cannot listen", "host", b.Host, "port", b.Port, "error", err)
				return nil
			}
			server = &http.Server{ //nolint:gosec // programs of this computer may be slow
				Handler:                      b.handler(app.AssetResolver().Get, app.PluginVersion("localhost")),
				DisableGeneralOptionsHandler: true,
				ErrorLog:                     slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug),
			}
			go func() { _ = server.Serve(listener) }()
			return nil
		},
		OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
			if _, ok := e.Runtime.(tauriruntime.RunEventExit); ok && server != nil {
				_ = server.Close()
			}
		},
	}
}

// listen takes the first address of the host that it can have, as Rust does. net.Listen would prefer 127.0.0.1 to ::1.
func (b Builder) listen() (net.Listener, error) {
	addresses, err := net.DefaultResolver.LookupIPAddr(context.Background(), strings.Trim(b.Host, "[]"))
	for _, a := range addresses {
		var l net.Listener
		if l, err = net.Listen("tcp", net.JoinHostPort(a.String(), strconv.Itoa(int(b.Port)))); err == nil {
			return l, nil
		}
	}
	return nil, err
}

// chunked is the size from which tiny_http sends an answer in chunks.
const chunked = 32768

func (b Builder) handler(get func(path string) *protocol.TauriAsset, version string) http.HandlerFunc {
	// Since 2.3.2, the default is installed before the on_request hook.
	v, err := semver.ParseVersion(version)
	noCache := err != nil || v.Compare(semver.Version{Major: 2, Minor: 3, Patch: 2}) >= 0
	var one sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Server", "tiny-http (Rust)")
		path := r.RequestURI
		if uri, err := porthttp.ParseURI(path); err == nil {
			path = uri.Path()
		}
		found := get(path)
		if found == nil {
			// tiny_http answers so when nobody else does.
			h.Set("Content-Length", "0")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		header := map[string]string{"Content-Type": found.MimeType}
		if noCache {
			header["Cache-Control"] = "no-cache"
		}
		if found.CSPHeader != nil {
			header["Content-Security-Policy"] = *found.CSPHeader
		}
		if b.OnRequest != nil {
			one.Lock()
			func() {
				defer one.Unlock()
				b.OnRequest(r.RequestURI, header)
			}()
		}
		for name, value := range header {
			switch name = http.CanonicalHeaderKey(name); {
			case !ascii(name) || !ascii(value):
			// tiny_http has its own values for these. It would take a length, and the answer would be cut off or wait.
			case name == "Connection", name == "Trailer", name == "Transfer-Encoding", name == "Upgrade", name == "Content-Length":
			case name == "Content-Type", name == "Server":
				h.Set(name, value)
			default:
				h.Add(name, value)
			}
		}
		if len(found.Bytes) < chunked {
			h.Set("Content-Length", strconv.Itoa(len(found.Bytes)))
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(found.Bytes)
		}
	}
}

func ascii(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r > 0x7f }) < 0
}
