// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/proxy.rs, and the part of new_ns_view in src/wkwebview/mod.rs that uses it.
//
// Upstream compiles both only with the feature mac-proxy, which is off by default and which needs macOS 14 or iOS 17.
// Go has no features, so the version of the system decides when the web view is made.

package wkwebview

import (
	"log/slog"
	"strings"

	"github.com/choism4/gouri/internal/port/wry"
)

// newNWEndpoint is TryFrom<ProxyEndpoint> for nw_endpoint_t. The caller owns the endpoint.
func newNWEndpoint(endpoint wry.ProxyEndpoint) (ID, error) {
	if strings.ContainsRune(endpoint.Host, 0) || strings.ContainsRune(endpoint.Port, 0) {
		return 0, wry.ProxyEndpointCreationFailedError{}
	}
	if id := sys.NewNetworkEndpoint(endpoint.Host, endpoint.Port); id != 0 {
		return id, nil
	}
	return 0, wry.ProxyEndpointCreationFailedError{}
}

// setProxy sends all connections of the data store through the proxy. Other web views with the same store use it
// too. Upstream panics where this returns an error.
func (c *creation) setProxy(dataStore ID) error {
	var endpoint wry.ProxyEndpoint
	socks5 := false
	switch config := c.attributes.ProxyConfig.(type) {
	case nil:
		return nil
	case wry.ProxyConfigHTTP:
		endpoint = config.Endpoint
	case wry.ProxyConfigSocks5:
		endpoint, socks5 = config.Endpoint, true
	}
	if c.osMajor < half.firstWithDataStores() {
		slog.Warn("wry: the proxy is ignored, it needs macOS 14 or iOS 17")
		return nil
	}
	nwEndpoint, err := newNWEndpoint(endpoint)
	if err != nil {
		return err
	}
	defer sys.Release(nwEndpoint)
	proxy := sys.NewProxyConfig(nwEndpoint, socks5)
	if proxy == 0 {
		return wry.ProxyEndpointCreationFailedError{}
	}
	defer sys.Release(proxy)
	sys.DataStoreSetProxyConfiguration(dataStore, proxy)
	return nil
}
