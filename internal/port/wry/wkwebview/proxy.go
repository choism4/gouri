// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/proxy.rs, with the part of new_ns_view
// (mod.rs:369-384) that uses it. Both belong to the feature mac-proxy, which is not on by default.

package wkwebview

import (
	"errors"
	"strings"

	"github.com/choism4/gouri/internal/port/wry"
)

// macProxy is the feature mac-proxy of wry, macos-proxy of tauri: the build tag macos_proxy.
// Without it a proxy is ignored, as upstream.
var macProxy = macProxyFeature

// ErrProxyUnsupported is the error for a proxy on a system before macOS 14 or iOS 17. Upstream has no
// check: Network has no such functions there, and an application that needs them does not start.
var ErrProxyUnsupported = errors.New("wkwebview: a proxy needs macOS 14 or iOS 17")

// network is what is used of Network.framework, and the property of the data store that takes
// the result. Its objects are Objective-C objects, and the caller owns those that are returned.
type network interface {
	// Load is false if the system does not have the functions below.
	Load() bool
	// EndpointCreateHost is nw_endpoint_create_host. The strings have no NUL. It can return 0.
	EndpointCreateHost(host, port string) ID
	// ProxyConfigCreateSocksv5 and ProxyConfigCreateHTTPConnect, without TLS options, retain the endpoint.
	ProxyConfigCreateSocksv5(endpoint ID) ID
	ProxyConfigCreateHTTPConnect(endpoint ID) ID
	// DataStoreSetProxyConfiguration sets proxyConfigurations to an array of one. The store
	// retains it. It is false if WebKit raises an exception, as it does if there is no such property.
	DataStoreSetProxyConfiguration(store, config ID) bool
}

// nw is nil where Network is not called yet, which is iOS.
var nw = nativeNetwork()

// newEndpoint is TryFrom<ProxyEndpoint> for nw_endpoint_t. The caller owns the endpoint.
func newEndpoint(endpoint wry.ProxyEndpoint) (ID, error) {
	if strings.Contains(endpoint.Host, "\x00") || strings.Contains(endpoint.Port, "\x00") {
		return 0, wry.ProxyEndpointCreationFailedError{}
	}
	if e := nw.EndpointCreateHost(endpoint.Host, endpoint.Port); e != 0 {
		return e, nil
	}
	return 0, wry.ProxyEndpointCreationFailedError{}
}

// setProxy gives the data store the proxy of the attributes. The store belongs to every web view that
// uses it, so the proxy does too, as upstream.
//
// Upstream panics if there is no endpoint, and gives neither the endpoint nor the configuration back.
func setProxy(store ID, osMajor int, config wry.ProxyConfig) error {
	if config == nil {
		return nil
	}
	if nw == nil || osMajor < half.firstWithDataStores() || !nw.Load() {
		return ErrProxyUnsupported
	}
	var endpoint wry.ProxyEndpoint
	var create func(ID) ID
	switch config := config.(type) {
	case wry.ProxyConfigHTTP:
		endpoint, create = config.Endpoint, nw.ProxyConfigCreateHTTPConnect
	case wry.ProxyConfigSocks5:
		endpoint, create = config.Endpoint, nw.ProxyConfigCreateSocksv5
	default:
		return errors.New("wkwebview: unknown kind of proxy")
	}
	e, err := newEndpoint(endpoint)
	if err != nil {
		return err
	}
	defer sys.Release(e)
	proxy := create(e)
	if proxy == 0 {
		return wry.ProxyEndpointCreationFailedError{}
	}
	defer sys.Release(proxy)
	if !nw.DataStoreSetProxyConfiguration(store, proxy) {
		return ErrProxyUnsupported
	}
	return nil
}
