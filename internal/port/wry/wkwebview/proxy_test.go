// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

func TestProxy(t *testing.T) {
	endpoint := wry.ProxyEndpoint{Host: "proxy", Port: "1080"}
	for _, start := range platforms {
		for _, test := range []struct {
			config wry.ProxyConfig
			first  bool // the first version of the system that can
			fail   string
			calls  []string
			failed bool
		}{
			{config: nil, first: true},
			{config: wry.ProxyConfigHTTP{Endpoint: endpoint}},
			{config: wry.ProxyConfigHTTP{Endpoint: endpoint}, first: true, calls: []string{"NewNetworkEndpoint",
				"NewProxyConfig endpoint proxy 1080 false", "DataStoreSetProxyConfiguration store proxy", "setValue:forKey: preferences allowsPic", "InitWryWebView"}},
			{config: wry.ProxyConfigSocks5{Endpoint: endpoint}, first: true, calls: []string{"NewNetworkEndpoint",
				"NewProxyConfig endpoint proxy 1080 true", "DataStoreSetProxyConfiguration store proxy"}},
			{config: wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: "a\x00b", Port: "1"}}, first: true, failed: true},
			{config: wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: "a", Port: "1\x00"}}, first: true, failed: true},
			{config: wry.ProxyConfigHTTP{Endpoint: endpoint}, first: true, fail: "NewNetworkEndpoint", failed: true},
			{config: wry.ProxyConfigHTTP{Endpoint: endpoint}, first: true, fail: "NewProxyConfig", failed: true},
		} {
			f := start(t)
			f.os = [3]int{half.firstWithDataStores(), 0, 0}
			if !test.first {
				f.os[0]--
			}
			f.fail[test.fail] = true
			w := f.window()
			v, err := f.make(w, false, func(o *options) { o.ProxyConfig = test.config })
			if test.failed != errors.Is(err, wry.ProxyEndpointCreationFailedError{}) || !test.failed && err != nil {
				t.Errorf("iOS %v, %+v: %v", f.phone, test, err)
			}
			checkOrder(t, f.log, test.calls...)
			if set := position(f.log, "DataStoreSetProxy") >= 0; set != (test.calls != nil) {
				t.Errorf("iOS %v, %+v: set %v", f.phone, test, set)
			}
			if v != nil {
				v.Close()
			}
			w.close()
			for _, e := range f.end() {
				t.Errorf("iOS %v, %+v: %s", f.phone, test, e)
			}
		}
	}
}
