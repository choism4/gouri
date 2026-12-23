// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/isolation.rs.
//
// Upstream quirk preserved verbatim:
// - IsolationRequestToPath trims leading and trailing '/' BEFORE checking
//   if path.is_empty(); for any non-empty path it still calls
//   path.chars().skip(1).collect(), dropping the first character (so
//   "/index.html" becomes "ndex.html" -> 404, while "/" becomes "" -> "index.html").

package protocol

import "strings"

// IsolationProvider supplies the embedded asset, security headers, CSP hook,
// and IsolationJavascriptRuntime template rendering for isolation.rs.
type IsolationProvider interface {
	ConfiguredSecurityHeaders() []Header
	GetAsset(key string) ([]byte, bool)
	SetCSP(html string, basePolicy string) (newHTML string, cspHeader string)
	RenderTemplate(html string, aesGCMKey [32]byte, windowOrigin string) (string, error)
}

// IsolationFrameSrc mirrors isolation.rs frame_src computation.
func IsolationFrameSrc(schema string, useHTTPS bool, isWindowsOrAndroid bool) string {
	if isWindowsOrAndroid {
		scheme := "http"
		if useHTTPS {
			scheme = "https"
		}
		return scheme + "://" + schema + ".localhost"
	}
	return schema + ":"
}

// IsolationRequestToPath translates src/protocol/isolation.rs::request_to_path.
func IsolationRequestToPath(req Request) string {
	trimmed := strings.Trim(req.Path, "/")
	decoded := percentDecodeLossy(trimmed)
	if decoded == "" {
		return "index.html"
	}
	runes := []rune(decoded)
	if len(runes) <= 1 {
		return ""
	}
	return string(runes[1:])
}

// GetIsolationResponse translates the handler closure inside src/protocol/isolation.rs::get.
func GetIsolationResponse(
	provider IsolationProvider,
	schema string,
	aesGCMKey [32]byte,
	windowOrigin string,
	useHTTPS bool,
	isWindowsOrAndroid bool,
	req Request,
) Response {
	frameSrc := IsolationFrameSrc(schema, useHTTPS, isWindowsOrAndroid)
	if IsolationRequestToPath(req) != "index.html" {
		return Response{
			Status:  404,
			Headers: []Header{{Name: "content-type", Value: "text/plain"}},
			Body:    []byte{},
		}
	}
	assetBytes, ok := provider.GetAsset("index.html")
	if !ok {
		return Response{
			Status:  404,
			Headers: []Header{{Name: "content-type", Value: "text/plain"}},
			Body:    []byte{},
		}
	}
	html := utf8Lossy(assetBytes)
	baseCSP := "default-src 'none'; frame-src " + frameSrc
	html, csp := provider.SetCSP(html, baseCSP)
	rendered, err := provider.RenderTemplate(html, aesGCMKey, windowOrigin)
	if err != nil {
		return Response{
			Status:  500,
			Headers: []Header{{Name: "content-type", Value: "text/plain"}},
			Body:    []byte{},
		}
	}
	var resp Response
	resp.Status = 200
	for _, h := range provider.ConfiguredSecurityHeaders() {
		resp.AddHeader(h.Name, h.Value)
	}
	resp.AddHeader("content-type", "text/html")
	resp.AddHeader("Content-Security-Policy", csp)
	resp.Body = []byte(rendered)
	return resp
}
