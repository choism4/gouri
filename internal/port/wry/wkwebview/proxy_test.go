package wkwebview

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

// fakeNetwork counts its objects with those of the fake runtime.
type fakeNetwork struct {
	*fake
	missing, refused bool
}

func (n *fakeNetwork) Load() bool { return !n.missing }
func (n *fakeNetwork) EndpointCreateHost(host, port string) ID {
	defer n.on("EndpointCreateHost", host, port)()
	if n.fail["endpoint"] {
		return 0
	}
	return n.object("endpoint")
}
func (n *fakeNetwork) proxy(kind string, endpoint ID) ID {
	defer n.on("ProxyConfigCreate "+kind, endpoint)()
	if n.fail["proxy"] {
		return 0
	}
	return n.object("proxy", n.keep(endpoint))
}
func (n *fakeNetwork) ProxyConfigCreateSocksv5(endpoint ID) ID     { return n.proxy("socks", endpoint) }
func (n *fakeNetwork) ProxyConfigCreateHTTPConnect(endpoint ID) ID { return n.proxy("http", endpoint) }
func (n *fakeNetwork) DataStoreSetProxyConfiguration(store, config ID) bool {
	defer n.on("DataStoreSetProxyConfiguration", store, config)()
	if n.refused {
		return false
	}
	o := n.o(store)
	o.owns = append(o.owns, n.keep(config))
	return true
}

func newFakeNetwork(t *testing.T) *fakeNetwork { return fakeNetworkOn(t, newFake(t)) }

// asBoth runs a test as macOS and as iOS, each at the first version that has proxies.
func asBoth(t *testing.T, test func(t *testing.T, n *fakeNetwork)) {
	for i, start := range []func(*testing.T) *fake{newFake, newPhone} {
		t.Run([]string{"macOS", "iOS"}[i], func(t *testing.T) {
			n := fakeNetworkOn(t, start(t))
			n.os = [3]int{half.firstWithDataStores(), 0, 0}
			test(t, n)
		})
	}
}

func fakeNetworkOn(t *testing.T, f *fake) *fakeNetwork {
	n := &fakeNetwork{fake: f}
	oldFeature, oldNetwork := macProxy, nw
	macProxy, nw = true, n
	t.Cleanup(func() { macProxy, nw = oldFeature, oldNetwork })
	return n
}

var (
	socks    = wry.ProxyConfigSocks5{Endpoint: wry.ProxyEndpoint{Host: "::1", Port: "1080"}}
	viaHTTP  = wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: "proxy.example", Port: "3128"}}
	isOption = func(config wry.ProxyConfig) func(*options) {
		return func(o *options) {
			o.ProxyConfig = config
			o.Incognito = true // the default store of the fake outlives the test
		}
	}
)

func proxyCalls(log []string) (calls []string) {
	for _, entry := range log {
		if strings.Contains(entry, "Endpoint") || strings.Contains(entry, "Proxy") {
			calls = append(calls, entry)
		}
	}
	return calls
}

func TestProxy(t *testing.T) {
	for _, c := range []struct {
		config wry.ProxyConfig
		want   []string
	}{
		{nil, nil},
		{socks, []string{"EndpointCreateHost ::1 1080", "ProxyConfigCreate socks endpoint", "DataStoreSetProxyConfiguration private store proxy"}},
		{viaHTTP, []string{"EndpointCreateHost proxy.example 3128", "ProxyConfigCreate http endpoint", "DataStoreSetProxyConfiguration private store proxy"}},
	} {
		t.Run(fmt.Sprintf("%T", c.config), func(t *testing.T) {
			asBoth(t, func(t *testing.T, n *fakeNetwork) {
				v, _ := n.webview(isOption(c.config), func(o *options) { o.JavaScriptDisabled, o.Autoplay = true, true })
				if got := proxyCalls(n.log); !reflect.DeepEqual(got, c.want) {
					t.Errorf("%v: %q", c.config, got)
				}
				if c.want == nil {
					return
				}
				checkOrder(t, n.log, "ConfigurationPreferences", "EndpointCreateHost", "DataStoreSetProxyConfiguration", "setValue:forKey: preferences allowsPictureInPictureMediaPlayback", "ConfigurationDisallowContentJavaScript", "InitWryWebView")
				// The store has the only reference to the configuration, and that the only one to the endpoint.
				for _, o := range n.objects {
					if (o.kind == "endpoint" || o.kind == "proxy") && o.refs != 1 {
						t.Errorf("%s has %d references", o.kind, o.refs)
					}
				}
				if !slices.ContainsFunc(n.o(v.dataStore).owns, func(id ID) bool { return n.o(id).kind == "proxy" }) {
					t.Error("the store has no proxy")
				}
			})
		})
	}
}

// Without the feature mac-proxy a proxy is ignored, as upstream.
func TestProxyWithoutTheFeature(t *testing.T) {
	asBoth(t, func(t *testing.T, n *fakeNetwork) {
		macProxy = false
		n.webview(isOption(socks))
		if got := proxyCalls(n.log); got != nil {
			t.Errorf("%q", got)
		}
	})
}

// A web view that cannot use its proxy is not made: it would connect directly. The fake finds what is left over.
func TestProxyErrors(t *testing.T) {
	failed := wry.ProxyEndpointCreationFailedError{}
	at := func(host, port string) wry.ProxyConfig {
		return wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: host, Port: port}}
	}
	for name, c := range map[string]struct {
		config  wry.ProxyConfig
		prepare func(*fakeNetwork)
		want    error
		calls   int
	}{
		"too old":         {socks, func(n *fakeNetwork) { n.os = [3]int{half.firstWithDataStores() - 1, 9, 9} }, ErrProxyUnsupported, 0},
		"no functions":    {socks, func(n *fakeNetwork) { n.missing = true }, ErrProxyUnsupported, 0},
		"NUL in the host": {at("a\x00b", "1"), nil, failed, 0},
		"NUL in the port": {at("a", "1\x00"), nil, failed, 0},
		"no endpoint":     {socks, func(n *fakeNetwork) { n.fail["endpoint"] = true }, failed, 1},
		"no proxy":        {viaHTTP, func(n *fakeNetwork) { n.fail["proxy"] = true }, failed, 2},
		"exception":       {viaHTTP, func(n *fakeNetwork) { n.refused = true }, ErrProxyUnsupported, 3},
	} {
		t.Run(name, func(t *testing.T) {
			asBoth(t, func(t *testing.T, n *fakeNetwork) {
				w := n.window()
				defer w.close()
				if c.prepare != nil {
					c.prepare(n)
				}
				v, err := n.make(w, false, isOption(c.config), func(o *options) { o.JavaScriptDisabled = true })
				if v != nil || !errors.Is(err, c.want) || len(proxyCalls(n.log)) != c.calls {
					t.Errorf("%v, %v, %q", v, err, proxyCalls(n.log))
				}
				// The preferences can be those of a configuration of the caller. An error leaves them alone.
				for _, call := range n.log {
					if strings.Contains(call, "allowsPictureInPicture") || strings.Contains(call, "DisallowContentJavaScript") {
						t.Errorf("%s before the error", call)
					}
				}
			})
		})
	}
}

// On a system without WebKit a proxy is an error and not a panic.
func TestProxyWithoutNetwork(t *testing.T) {
	newFakeNetwork(t)
	nw = nil
	for _, osMajor := range []int{13, 17} {
		for _, config := range []wry.ProxyConfig{socks, viaHTTP} {
			if err := setProxy(1, osMajor, config); !errors.Is(err, ErrProxyUnsupported) {
				t.Errorf("%d: %v", osMajor, err)
			}
		}
		if err := setProxy(1, osMajor, nil); err != nil {
			t.Error(err)
		}
	}
}

// A build on another thread leaves the builder and its configuration alone, so that the main thread can close it.
func TestBuilderAwayFromTheMainThread(t *testing.T) {
	f := newFake(t)
	config := NewOwned(f.NewConfiguration())
	b := wry.NewWebViewBuilder().WithWebViewConfiguration(config)
	f.threads = true
	for _, build := range []func(wry.WebViewBackend, wry.HasWindowHandle) (*wry.WebView, error){b.BuildWith, b.BuildAsChildWith} {
		done := make(chan error)
		go func() { _, err := build(Backend{}, nil); done <- err }()
		if err := <-done; !errors.Is(err, wry.NotMainThreadError{}) {
			t.Error(err)
		}
	}
	f.threads = false
	if config.Get() == 0 {
		t.Error("another thread released the configuration")
	}
	b.Close()
	if config.Get() != 0 {
		t.Error("Close did not release the configuration")
	}
}

// A popup on the configuration of its opener has the store of the opener, and so changes its proxy too.
func TestProxyOfAGivenConfiguration(t *testing.T) {
	n := newFakeNetwork(t)
	config := n.NewConfiguration()
	store := n.NonPersistentDataStore()
	n.ConfigurationSetWebsiteDataStore(config, store)
	v, _ := n.webview(isOption(socks), func(o *options) { o.WebViewConfiguration = NewOwned(config) })
	if v.dataStore != store || len(n.o(store).owns) != 1 {
		t.Errorf("store %v, not %v, with %v", v.dataStore, store, n.o(store).owns)
	}
	n.Release(store)
}

// The builder gives back what it does not hand to the backend, and the backend uses the rest up.
func TestConfigurationOfTheBuilder(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.close()
	replaced, given, kept := NewOwned(f.NewConfiguration()), NewOwned(f.NewConfiguration()), NewOwned(f.NewConfiguration())
	mine := given.Clone()
	b := wry.NewWebViewBuilder().WithWebViewConfiguration(replaced).WithWebViewConfiguration(given)
	if replaced.Get() != 0 || given.Get() == 0 {
		t.Error("the replaced configuration is still owned, or the new one is not")
	}
	webview, err := b.BuildWith(Backend{}, w)
	if err != nil {
		t.Fatal(err)
	}
	if given.Get() != 0 || f.o(mine.Get()).refs != 1 {
		t.Errorf("the configuration has %d references", f.o(mine.Get()).refs)
	}
	mine.Release()
	if err := webview.Close(); err != nil {
		t.Error(err)
	}
	if _, err := wry.NewWebViewBuilder().WithWebViewConfiguration(kept).BuildWith(Backend{}, handle{nil, errTest}); !errors.Is(err, errTest) || kept.Get() != 0 {
		t.Errorf("%v, configuration %v", err, kept.Get())
	}
}
