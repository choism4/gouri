package protocol

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

type foreignAssetProvider struct {
	data []byte
	mime string
}

func (f *foreignAssetProvider) ServeAsset(string) ([]byte, string, error) {
	return f.data, f.mime, nil
}

// embeddedDevProxy embeds *DevProxyProvider so it satisfies the unexported
// devProxy interface by promotion, yet must NOT be treated as a direct
// *DevProxyProvider by Router.
type embeddedDevProxy struct {
	*DevProxyProvider
	called bool
}

func (e *embeddedDevProxy) ServeAsset(string) ([]byte, string, error) {
	e.called = true
	return []byte("from-embedded"), "text/plain", nil
}

func TestRouterDevProxyDecoupling(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Access-Control-Allow-Origin", "https://upstream.example")
		_, _ = w.Write([]byte("from-upstream:" + r.URL.Path))
	}))
	defer upstream.Close()

	proxy, err := NewDevProxyProvider(upstream.URL)
	if err != nil {
		t.Fatalf("NewDevProxyProvider: %v", err)
	}

	fsAssets := NewFSAssetProvider(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>fs</html>")},
	}, WithHeaders(map[string]string{
		"Access-Control-Allow-Origin": "https://fs.example",
	}))

	foreign := &foreignAssetProvider{data: []byte("from-foreign"), mime: "text/plain"}
	embedded := &embeddedDevProxy{DevProxyProvider: proxy}

	t.Run("isAsyncAsset", func(t *testing.T) {
		if !NewRouter(WithAssetProvider(proxy)).isAsyncAsset("gouri://localhost/index.html") {
			t.Fatal("expected DevProxyProvider to be async")
		}
		if NewRouter(WithAssetProvider(fsAssets)).isAsyncAsset("gouri://localhost/index.html") {
			t.Fatal("expected FSAssetProvider not to be async")
		}
		if NewRouter(WithAssetProvider(foreign)).isAsyncAsset("gouri://localhost/index.html") {
			t.Fatal("expected foreign provider not to be async")
		}
		if NewRouter(WithAssetProvider(embedded)).isAsyncAsset("gouri://localhost/index.html") {
			t.Fatal("expected foreign provider embedding *DevProxyProvider not to be async")
		}
	})

	t.Run("handleContent", func(t *testing.T) {
		ctx := context.Background()

		respProxy := NewRouter(WithAssetProvider(proxy)).handleContent(ctx, http.MethodGet, "gouri://localhost/hello", nil, nil)
		if respProxy == nil || string(respProxy.Data) != "from-upstream:/hello" {
			t.Fatalf("proxy handleContent = %+v", respProxy)
		}

		respFS := NewRouter(WithAssetProvider(fsAssets)).handleContent(ctx, http.MethodGet, "gouri://localhost/index.html", nil, nil)
		if respFS == nil || string(respFS.Data) != "<html>fs</html>" {
			t.Fatalf("fs handleContent = %+v", respFS)
		}

		respForeign := NewRouter(WithAssetProvider(foreign)).handleContent(ctx, http.MethodGet, "gouri://localhost/x", nil, nil)
		if respForeign == nil || string(respForeign.Data) != "from-foreign" {
			t.Fatalf("foreign handleContent = %+v", respForeign)
		}

		embedded.called = false
		respEmbedded := NewRouter(WithAssetProvider(embedded)).handleContent(ctx, http.MethodGet, "gouri://localhost/hello", nil, nil)
		if respEmbedded == nil || !embedded.called || string(respEmbedded.Data) != "from-embedded" {
			t.Fatalf("embedded handleContent = %+v called=%v", respEmbedded, embedded.called)
		}
	})

	t.Run("Handle CORS preservation", func(t *testing.T) {
		ctx := context.Background()

		// Non-proxy FSAssetProvider keeps its explicit Access-Control-Allow-Origin.
		respFS := NewRouter(WithAssetProvider(fsAssets)).Handle(ctx, http.MethodGet, "gouri://localhost/index.html", nil, nil)
		if got := respFS.Headers["Access-Control-Allow-Origin"]; got != "https://fs.example" {
			t.Fatalf("fs ACAO = %q, want https://fs.example", got)
		}

		// DevProxyProvider passes through AllowAppReader (does not short-circuit on upstream ACAO).
		respProxy := NewRouter(WithAssetProvider(proxy)).Handle(ctx, http.MethodGet, "gouri://localhost/hello", nil, nil)
		if got := respProxy.Headers["Access-Control-Allow-Origin"]; got == "https://upstream.example" {
			t.Fatalf("proxy ACAO should be handled by AllowAppReader, got %q", got)
		}

		// Foreign provider embedding *DevProxyProvider keeps non-proxy behavior.
		respEmbedded := NewRouter(WithAssetProvider(embedded)).Handle(ctx, http.MethodGet, "gouri://localhost/hello", nil, nil)
		if respEmbedded == nil || string(respEmbedded.Data) != "from-embedded" {
			t.Fatalf("embedded Handle = %+v", respEmbedded)
		}
	})
}
