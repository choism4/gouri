package desktopadapter

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	portproto "github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/pkg/core"
)

func TestUseTauriOriginAssetProtocolMatchesUpstreamAndKeepsScope(t *testing.T) {
	dir := t.TempDir()
	allowed := filepath.Join(dir, "allowed")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(allowed, "data.bin")
	payload := make([]byte, 256)
	for i := range payload {
		payload[i] = byte(i)
	}
	if err := os.WriteFile(file, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(allowed, "escape.txt")
	hasSymlink := os.Symlink(outside, symlink) == nil

	cfg := core.Config{
		App: core.AppConfig{
			UseTauriOrigin: true,
			Security: core.SecurityConfig{
				AssetProtocol: &core.AssetProtocolConfig{
					Enable: true,
					Scope:  core.FsScopeConfig{Allow: []string{filepath.Join(allowed, "**")}},
				},
			},
		},
	}
	app, err := ConvertConfig(cfg, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &tauri.Context{}
	if err := configureFiles(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	wantOrigin := portproto.Origin("tauri", false, runtime.GOOS == "windows")
	handler := adaptPortAsset(*ctx.AssetProtocol, app, false, nil, nil)

	doReq := func(targetPath, rng string) http.Response[[]byte] {
		u := "asset://localhost/" + url.PathEscape(targetPath)
		b := http.NewRequestBuilder().URI(u).Method("GET")
		if rng != "" {
			b = b.Header("Range", rng)
		}
		req, err := http.BuildRequest(b, []byte(nil))
		if err != nil {
			t.Fatalf("build req: %v", err)
		}
		ch := make(chan http.Response[[]byte], 1)
		handler("main", req, func(res http.Response[[]byte]) { ch <- res })
		return <-ch
	}
	getHdr := func(res http.Response[[]byte], name string) (string, bool) {
		for _, h := range res.Headers.Iter() {
			if strings.EqualFold(h.Name.String(), name) {
				return string(h.Value.Bytes()), true
			}
		}
		return "", false
	}

	// 200 OK: no Accept-Ranges header on non-range request.
	res200 := doReq(file, "")
	if res200.Status.Uint16() != 200 || len(res200.Body) != 256 {
		t.Fatalf("200 got status=%d len=%d", res200.Status.Uint16(), len(res200.Body))
	}
	if _, has := getHdr(res200, "accept-ranges"); has {
		t.Fatalf("200 unexpectedly had accept-ranges header")
	}
	if got, _ := getHdr(res200, "access-control-allow-origin"); got != wantOrigin {
		t.Fatalf("200 ACAO = %q, want %q", got, wantOrigin)
	}

	// 206 Partial Content: case-insensitive BYTES= (http-range 0.1.7).
	res206 := doReq(file, "BYTES=10-25")
	if res206.Status.Uint16() != 206 || len(res206.Body) != 16 || res206.Body[0] != 10 {
		t.Fatalf("206 got status=%d len=%d body=%v", res206.Status.Uint16(), len(res206.Body), res206.Body)
	}
	if got, _ := getHdr(res206, "accept-ranges"); got != "bytes" {
		t.Fatalf("206 accept-ranges = %q, want bytes", got)
	}
	if got, _ := getHdr(res206, "content-range"); got != "bytes 10-25/256" {
		t.Fatalf("206 content-range = %q", got)
	}

	// 416 Range Not Satisfiable: ONLY content-range: bytes */256, NO ACAO, NO content-type.
	res416 := doReq(file, "bytes=99999-100000")
	if res416.Status.Uint16() != 416 || len(res416.Body) != 0 {
		t.Fatalf("416 got status=%d body=%q", res416.Status.Uint16(), res416.Body)
	}
	if got, _ := getHdr(res416, "content-range"); got != "bytes */256" {
		t.Fatalf("416 content-range = %q", got)
	}
	if _, has := getHdr(res416, "access-control-allow-origin"); has {
		t.Fatal("416 must not include Access-Control-Allow-Origin")
	}
	if _, has := getHdr(res416, "content-type"); has {
		t.Fatal("416 must not include Content-Type")
	}

	// 403 Outside scope: empty body, NO content-type, NO content-length.
	res403 := doReq(outside, "")
	if res403.Status.Uint16() != 403 || len(res403.Body) != 0 {
		t.Fatalf("403 got status=%d body=%q", res403.Status.Uint16(), res403.Body)
	}
	if _, has := getHdr(res403, "content-type"); has {
		t.Fatal("403 must not include Content-Type")
	}
	if _, has := getHdr(res403, "content-length"); has {
		t.Fatal("403 must not include Content-Length")
	}

	// Symlink escape must still be refused with 403.
	if hasSymlink {
		resLink := doReq(symlink, "")
		if resLink.Status.Uint16() != 403 {
			t.Fatalf("symlink escape got status=%d, want 403", resLink.Status.Uint16())
		}
	}

	// Dot-dot traversal must be refused with 403.
	resDot := doReq(filepath.Join(allowed, "..", "secret.txt"), "")
	if resDot.Status.Uint16() != 403 {
		t.Fatalf("dot-dot traversal got status=%d, want 403", resDot.Status.Uint16())
	}
}
