package publicassets

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/protocol"
)

func TestAdapterOptions(t *testing.T) {
	if code, _, _ := adapt(func(context.Context, string, string, map[string]string, []byte) *protocol.SchemeResponse { return nil })(context.Background(), "", "", nil, nil); code != 500 {
		t.Fatal("nil reply")
	}
	opts := Options{RouterOptions: []protocol.RouterOption{protocol.WithStaticBinary("fixture", []byte("yes"), "application/octet-stream")}}
	s, _, err := opts.schemes(desktopadapter.Application{})
	if err != nil {
		t.Fatal(err)
	}
	code, _, body := s.Handlers["gouri"](context.Background(), "GET", "gouri://localhost/binary/fixture", nil, nil)
	if code != 200 || string(body) != "yes" {
		t.Fatalf("router options %d", code)
	}
	opts.Provider = protocol.NewRouter()
	if _, _, e := opts.schemes(desktopadapter.Application{}); e == nil {
		t.Fatal("options applied to existing router")
	}
}

func TestAdapterDefaultRouterRange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample"), []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := Options{Range: protocol.RangeConfig{MaxChunkBytes: 2}, RouterOptions: []protocol.RouterOption{protocol.WithLocalFileRoot(dir)}}
	s, _, e := opts.schemes(desktopadapter.Application{})
	if e != nil {
		t.Fatal(e)
	}
	code, _, body := s.Handlers["gouri"](context.Background(), "GET", "gouri://localhost/asset/sample", map[string]string{"Range": "bytes=1-"}, nil)
	if code != 206 || string(body) != "bc" {
		t.Fatalf("default range %d %s", code, body)
	}
}
