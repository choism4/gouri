package protocol_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/transporttest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/protocol"
)

type everyPath struct{}

func (everyPath) IsAllowed(string) bool { return true }

func TestOnlyOwnPagesReadContent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.txt")
	if err := os.WriteFile(file, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	ran := 0
	binary := protocol.WithBinaryHandler("data", func(context.Context, map[string]string) ([]byte, string, error) {
		ran++
		return []byte("binary"), "text/plain", nil
	})
	files := fstest.MapFS{"index.html": {Data: []byte("page")}}
	router, err := protocol.NewFromConfig(core.Config{ProductName: "T", Identifier: "com.example.t"}, false, nil,
		binary, protocol.WithLocalFileRoot(dir), protocol.WithAssetProvider(protocol.NewFSAssetProvider(files)))
	if err != nil {
		t.Fatal(err)
	}
	send := func(handle func(context.Context, string, string, map[string]string, []byte) *protocol.SchemeResponse) func(transporttest.Request, string, bool) transporttest.Answer {
		return func(r transporttest.Request, page string, noIPC bool) transporttest.Answer {
			var shown *ipc.PageCall
			if page != "" {
				shown = &ipc.PageCall{Window: "main", Origin: ipc.OriginFromURL(page), PageURL: page}
			}
			ctx := ipc.RuntimeGuard{Origins: []string{transporttest.DevPage}}.SchemeContext(ipc.WithWindowLabel(context.Background(), "main"))
			resp := handle(ipc.WithSchemeWindow(ctx, shown, noIPC), r.Method, r.URL, r.Headers, nil)
			return transporttest.Answer{Status: resp.StatusCode, Headers: resp.Headers, Body: string(resp.Data)}
		}
	}
	count := func() int { n := ran; ran = 0; return n }
	for _, u := range []string{"gouri://localhost/binary/data?x=1", "gouri://binary/data", "http://gouri.localhost/binary/data"} {
		transporttest.CheckContent(t, transporttest.Content{Name: u, URL: u, Body: "binary", Binary: true, Ran: count, Send: send(router.Handle)})
	}
	transporttest.CheckContent(t, transporttest.Content{Name: "local file", URL: "gouri://localhost/asset/x.txt", Body: "file", Send: send(router.Handle)})
	transporttest.CheckContent(t, transporttest.Content{Name: "asset protocol", URL: "asset://localhost/" + url.PathEscape(file), Body: "file", Send: send(protocol.NewAssetHandler(everyPath{}).Handle)})
	transporttest.CheckContent(t, transporttest.Content{Name: "bundled file", URL: "gouri://localhost/index.html", Body: "page", Open: true, Send: send(router.Handle)})
}

// The policy of the runtime decides about binary handlers per window.
func TestBinaryHandlersFollowThePolicy(t *testing.T) {
	router, err := protocol.NewFromConfig(core.Config{ProductName: "T", Identifier: "com.example.t"}, false, nil,
		protocol.WithBinaryHandler("data", func(context.Context, map[string]string) ([]byte, string, error) { return []byte("binary"), "", nil }))
	if err != nil {
		t.Fatal(err)
	}
	for window, want := range map[string]int{"main": http.StatusOK, "off": http.StatusForbidden, "unnamed": http.StatusForbidden} {
		policy := &ipc.IPCPolicy{DisableIPCWindows: []string{"off"}, Rules: []ipc.CapabilityRule{{ID: "main", Windows: []string{"main", "off"}, Local: true, AllowedCommands: []string{"x"}}}}
		ctx := ipc.RuntimeGuard{Policy: policy}.SchemeContext(ipc.WithWindowLabel(context.Background(), window))
		if got := router.Handle(ctx, http.MethodGet, "gouri://localhost/binary/data", map[string]string{"Origin": "gouri://localhost"}, nil); got.StatusCode != want {
			t.Errorf("window %s: status %d, want %d", window, got.StatusCode, want)
		}
	}
}
