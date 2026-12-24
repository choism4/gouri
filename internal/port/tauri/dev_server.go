// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/tauri.rs:36-96, the part of get for all(dev, mobile).

package tauri

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/protocol"
)

// devServer gives a webview on a phone the pages of the development server. Each webview has its own
// client and cache, as upstream.
type devServer struct {
	*AppManager
	url    string
	client *http.Client
	cache  *protocol.DevResponseCache
}

func newDevServer(m *AppManager, origin string) (devServer, error) {
	address, err := m.AppURL(strings.HasPrefix(origin, "https"))
	if err != nil {
		return devServer{}, err
	}
	client := &http.Client{}
	if address.Scheme() == "https" {
		if pem := m.context.DevRootCertificate; len(pem) > 0 {
			slog.Info("adding dev server root certificate")
			roots, err := x509.SystemCertPool()
			if err != nil {
				roots = x509.NewCertPool()
			}
			if !roots.AppendCertsFromPEM(pem) {
				return devServer{}, errors.New("failed to parse TAURI_DEV_ROOT_CERTIFICATE")
			}
			transport := http.DefaultTransport.(*http.Transport).Clone()
			transport.TLSClientConfig = &tls.Config{RootCAs: roots}
			client.Transport = transport
		} else {
			slog.Warn("loading HTTPS URL; you might need to provide a certificate via the `dev --root-certificate-path` option.")
		}
	}
	return devServer{m, address.String(), client, protocol.NewDevResponseCache()}, nil
}

// Request is the call of proxy_dev_request in get_response.
func (d devServer) Request(path string, base protocol.Response, req protocol.Request) (protocol.Response, error) {
	return protocol.ProxyDevRequest(d.client, d.url, d.cache, path, base, req, runtime.GOOS)
}
