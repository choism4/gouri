// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/tauri.rs.
// Mobile dev-server proxy (#[cfg(all(dev, mobile))]) is omitted.

package protocol

import "strings"

// TauriAsset represents the resolved asset returned by AppManager::get_asset.
// Supplied via interface so this package does not duplicate asset translation.
type TauriAsset struct {
	Bytes     []byte
	MimeType  string
	CSPHeader *string
}

// TauriAssetProvider abstracts AppManager::get_asset and configured security headers.
type TauriAssetProvider interface {
	ConfiguredSecurityHeaders() []Header
	GetAsset(path string, useHTTPS bool) (TauriAsset, error)
}

// WebResourceRequestHandler mirrors crate::webview::WebResourceRequestHandler.
type WebResourceRequestHandler func(req Request, resp *Response)

// GetTauriResponse translates src/protocol/tauri.rs::get_response (and get's error wrapper).
func GetTauriResponse(
	provider TauriAssetProvider,
	windowOrigin string,
	proxyDevServer bool,
	handler WebResourceRequestHandler,
	req Request,
) Response {
	resp, err := getTauriResponseErr(provider, windowOrigin, proxyDevServer, handler, req)
	if err != nil {
		return Response{
			Status: 500,
			Headers: []Header{
				{Name: "content-type", Value: "text/plain"},
				{Name: "Access-Control-Allow-Origin", Value: windowOrigin},
			},
			Body: []byte(err.Error()),
		}
	}
	return resp
}

func getTauriResponseErr(
	provider TauriAssetProvider,
	windowOrigin string,
	proxyDevServer bool,
	handler WebResourceRequestHandler,
	req Request,
) (Response, error) {
	path := req.URI
	if !proxyDevServer {
		if idx := strings.IndexAny(path, "?#"); idx >= 0 {
			path = path[:idx]
		}
	}
	if stripped, ok := strings.CutPrefix(path, "tauri://localhost"); ok {
		path = stripped
	} else {
		path = ""
	}

	var resp Response
	resp.Status = 200
	for _, h := range provider.ConfiguredSecurityHeaders() {
		resp.AddHeader(h.Name, h.Value)
	}
	resp.AddHeader("Access-Control-Allow-Origin", windowOrigin)

	asset, err := provider.GetAsset(path, strings.EqualFold(req.Scheme, "https"))
	if err != nil {
		return Response{}, err
	}
	resp.AddHeader("content-type", asset.MimeType)
	if asset.CSPHeader != nil {
		resp.AddHeader("Content-Security-Policy", *asset.CSPHeader)
	}
	resp.Body = asset.Bytes

	if handler != nil {
		handler(req, &resp)
	}
	return resp, nil
}
