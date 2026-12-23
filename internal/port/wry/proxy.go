// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/proxy.rs.

package wry

// ProxyEndpoint describes a proxy server host and port.
type ProxyEndpoint struct {
	// Host is the proxy server host (e.g. 192.168.0.100, localhost, example.com, etc.).
	Host string
	// Port is the proxy server port (e.g. 1080, 3128, etc.).
	Port string
}

// ProxyConfig is the sealed interface for wry::ProxyConfig.
type ProxyConfig interface {
	proxyConfig()
}

// ProxyConfigHTTP connects to the proxy server via HTTP CONNECT.
type ProxyConfigHTTP struct {
	Endpoint ProxyEndpoint
}

func (ProxyConfigHTTP) proxyConfig() {}

// ProxyConfigSocks5 connects to the proxy server via SOCKSv5.
type ProxyConfigSocks5 struct {
	Endpoint ProxyEndpoint
}

func (ProxyConfigSocks5) proxyConfig() {}
