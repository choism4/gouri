// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The extern block of wry 0.57.4, src/wkwebview/proxy.rs.

//go:build darwin && !ios

package wkwebview

import (
	"log/slog"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

type networkFramework struct{}

func nativeNetwork() network { return networkFramework{} }

// networkFunctions are looked up with the first proxy, as the system may not have them.
var networkFunctions = sync.OnceValue(func() (f struct {
	endpointCreateHost           func(host, port string) objcID
	proxyConfigCreateSocksv5     func(endpoint objcID) objcID
	proxyConfigCreateHTTPConnect func(endpoint, tlsOptions objcID) objcID
	err                          error
}) {
	if f.err = objc.LoadFrameworks(); f.err != nil {
		return f
	}
	var lib uintptr
	if lib, f.err = purego.Dlopen("/System/Library/Frameworks/Network.framework/Network", purego.RTLD_GLOBAL|purego.RTLD_LAZY); f.err != nil {
		return f
	}
	for name, fn := range map[string]any{
		"nw_endpoint_create_host":             &f.endpointCreateHost,
		"nw_proxy_config_create_socksv5":      &f.proxyConfigCreateSocksv5,
		"nw_proxy_config_create_http_connect": &f.proxyConfigCreateHTTPConnect,
	} {
		symbol, err := purego.Dlsym(lib, name)
		if err != nil {
			f.err = err
			return f
		}
		purego.RegisterFunc(fn, symbol)
	}
	return f
})

func (networkFramework) Load() bool {
	err := networkFunctions().err
	if err != nil {
		slog.Debug("wry: no proxy functions", "err", err)
	}
	return err == nil
}
func (networkFramework) EndpointCreateHost(host, port string) ID {
	return ID(networkFunctions().endpointCreateHost(host, port))
}
func (networkFramework) ProxyConfigCreateSocksv5(endpoint ID) ID {
	return ID(networkFunctions().proxyConfigCreateSocksv5(obj(endpoint)))
}
func (networkFramework) ProxyConfigCreateHTTPConnect(endpoint ID) ID {
	return ID(networkFunctions().proxyConfigCreateHTTPConnect(obj(endpoint), 0))
}
func (networkFramework) DataStoreSetProxyConfiguration(store, config ID) bool {
	return try(store, "setValue:forKey:", objc.NSArray(obj(config)), objc.NSString("proxyConfigurations"))
}
