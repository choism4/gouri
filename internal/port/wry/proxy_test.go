// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests written for the Go translation of src/proxy.rs; upstream has none.

package wry

import "testing"

func TestProxyConfigVariants(t *testing.T) {
	ep := ProxyEndpoint{Host: "127.0.0.1", Port: "8080"}
	configs := []ProxyConfig{
		ProxyConfigHTTP{Endpoint: ep},
		ProxyConfigSocks5{Endpoint: ProxyEndpoint{Host: "localhost", Port: "1080"}},
	}

	var got []string
	for _, cfg := range configs {
		switch v := cfg.(type) {
		case ProxyConfigHTTP:
			got = append(got, "http:"+v.Endpoint.Host+":"+v.Endpoint.Port)
		case ProxyConfigSocks5:
			got = append(got, "socks5:"+v.Endpoint.Host+":"+v.Endpoint.Port)
		default:
			t.Fatalf("unexpected ProxyConfig variant %T", cfg)
		}
	}

	if len(got) != 2 || got[0] != "http:127.0.0.1:8080" || got[1] != "socks5:localhost:1080" {
		t.Fatalf("unexpected proxy variants: %v", got)
	}
}
