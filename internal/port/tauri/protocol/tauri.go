// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/protocol/tauri.rs.
// The mobile dev-server proxy (#[cfg(all(dev, mobile))]) is DevServer and ProxyDevRequest.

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
//
// In upstream Tauri, AppManager::get_asset additionally performs percent decoding,
// fallback lookup (/x -> /x.html -> /x/index.html -> /index.html), CSP nonce
// injection, and returns an error when no asset matches. Those behaviors belong
// to the manager/asset slice.
type TauriAssetProvider interface {
	ConfiguredSecurityHeaders() []Header
	GetAsset(path string, useHTTPS bool) (TauriAsset, error)
}

// DevServer is a TauriAssetProvider whose answers come from the development server, on a phone. Request has
// the path with the query, and base the headers so far.
type DevServer interface {
	Request(path string, base Response, req Request) (Response, error)
}

// WebResourceRequestHandler mirrors crate::webview::WebResourceRequestHandler.
type WebResourceRequestHandler func(req Request, resp *Response)

// GetTauriResponse translates src/protocol/tauri.rs::get_response (and get's error wrapper).
//
// This function is synchronous and may perform blocking work via provider.GetAsset;
// callers must invoke it off the UI thread. Invalid response header values are
// rejected with 500 "failed to parse header value" (never passing CR/LF through).
func GetTauriResponse(
	provider TauriAssetProvider,
	windowOrigin string,
	proxyDevServer bool,
	handler WebResourceRequestHandler,
	req Request,
) Response {
	resp, err := getTauriResponseErr(provider, windowOrigin, proxyDevServer, handler, req)
	if err != nil {
		hdrs := []Header{{Name: "content-type", Value: "text/plain"}}
		if isValidHeaderValue(windowOrigin) {
			hdrs = append(hdrs, Header{Name: "Access-Control-Allow-Origin", Value: windowOrigin})
		}
		return Response{
			Status:  500,
			Headers: hdrs,
			Body:    []byte(err.Error()),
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
		if err := validateHeaderValue(h.Value); err != nil {
			return Response{}, err
		}
		resp.AddHeader(h.Name, h.Value)
	}
	if err := validateHeaderValue(windowOrigin); err != nil {
		return Response{}, err
	}
	resp.AddHeader("Access-Control-Allow-Origin", windowOrigin)

	if server, ok := provider.(DevServer); ok && proxyDevServer {
		resp, err := server.Request(path, resp, req)
		if err == nil && handler != nil {
			handler(req, &resp)
		}
		return resp, err
	}

	asset, err := provider.GetAsset(path, strings.EqualFold(req.Scheme, "https"))
	if err != nil {
		return Response{}, err
	}
	if err := validateHeaderValue(asset.MimeType); err != nil {
		return Response{}, err
	}
	resp.AddHeader("content-type", asset.MimeType)
	if asset.CSPHeader != nil {
		if err := validateHeaderValue(*asset.CSPHeader); err != nil {
			return Response{}, err
		}
		resp.AddHeader("Content-Security-Policy", *asset.CSPHeader)
	}
	resp.Body = asset.Bytes

	if handler != nil {
		handler(req, &resp)
	}
	return resp, nil
}
