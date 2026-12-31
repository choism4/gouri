package protocol

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func FuzzRouterHandle(f *testing.F) {
	f.Add("GET", "gouri://localhost/", "")
	f.Add("GET", "gouri://localhost/../../etc/passwd", "")
	f.Add("GET", "gouri://localhost/binary/frame", "bytes=0-15")
	f.Add("GET", "gouri://localhost/binary/frame", "bytes=999999-")
	f.Add("GET", "gouri://localhost/binary/frame", "bytes=-0")
	f.Add("POST", "gouri://localhost/index.html", "invalid-range")

	assets := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>ok</body></html>")},
	}
	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("frame", []byte("0123456789abcdef"), "application/octet-stream")
	r := NewRouter(
		WithAssetProvider(NewFSAssetProvider(assets)),
		WithBinaryRegistry(binaries),
	)

	f.Fuzz(func(t *testing.T, method, rawURL, rangeHeader string) {
		headers := map[string]string{}
		if rangeHeader != "" {
			headers["Range"] = rangeHeader
		}
		resp := r.Handle(context.Background(), method, rawURL, headers, nil)
		if resp.StatusCode < 100 || resp.StatusCode > 599 {
			t.Fatalf("invalid HTTP status code %d for %q %q", resp.StatusCode, method, rawURL)
		}
	})
}

func FuzzParseConfig(f *testing.F) {
	f.Add([]byte(`{"productName":"Demo","identifier":"com.example.demo"}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"app":{"security":{"csp":"default-src 'self'"}}}`))
	f.Add([]byte(`not json`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		_, _ = core.ParseConfig(raw)
	})
}
