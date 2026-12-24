package medialoopback_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/medialoopback"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
)

// The loopback hands the raw (still percent-encoded) path to the asset
// handler instead of normalising it the way WebKit normalises a URL, so the
// real protocol.AssetHandler and plugin.FSScope must reject every escape the
// path can carry, and the loopback must still serve only media.
func TestMediaLoopbackAssetPathsWithRealScope(t *testing.T) {
	tmp := t.TempDir()
	media := filepath.Join(tmp, "media")
	outside := filepath.Join(tmp, "outside")
	for _, d := range []string{media, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, body string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(media, "clip.wav"), "RIFFclip")
	write(filepath.Join(media, "notes.txt"), "in-scope notes")
	write(filepath.Join(outside, "secret.wav"), "RIFFsecret")
	if err := os.Symlink(filepath.Join(outside, "secret.wav"), filepath.Join(media, "link.wav")); err != nil {
		t.Fatal(err)
	}

	scope := plugin.NewFSScope(core.FsScopeConfig{Allow: []string{media + "/**"}}, nil)
	assets := protocol.NewAssetHandler(scope)
	server := medialoopback.New(medialoopback.Options{
		Dispatch: func(fn func()) { go fn() },
		Handler: func(scheme string) medialoopback.Handler {
			if scheme != "asset" {
				return nil
			}
			return func(ctx context.Context, method, uri string, headers map[string]string, _ []byte, respond func(int, map[string]string, []byte)) {
				resp := assets.Handle(ctx, method, uri, headers, nil)
				respond(resp.StatusCode, resp.Headers, resp.Data)
			}
		},
	})
	base, err := server.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	// enc is JavaScript's encodeURIComponent for these paths.
	enc := func(p string) string { return strings.ReplaceAll(p, "/", "%2F") }
	get := func(t *testing.T, path string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	if code, body := get(t, "asset/"+enc(filepath.Join(media, "clip.wav"))); code != 200 || body != "RIFFclip" {
		t.Fatalf("in-scope media = %d %q", code, body)
	}
	for _, c := range []struct {
		name, path string
	}{
		{"encoded ..%2F", "asset/" + enc(media) + "%2F..%2Foutside%2Fsecret.wav"},
		{"encoded %2e%2e", "asset/" + enc(media) + "%2F%2e%2e%2Foutside%2Fsecret.wav"},
		{"literal ../ after the scheme", "asset/" + enc(media) + "/../outside%2Fsecret.wav"},
		{"literal ../ over the scheme segment", "asset/../asset/" + enc(media) + "%2F..%2Foutside%2Fsecret.wav"},
		{"double slash", "asset//" + enc(media) + "%2F..%2Foutside%2Fsecret.wav"},
		{"double slash inside the path", "asset/" + enc(media) + "%2F%2F..%2F%2Foutside%2Fsecret.wav"},
		{"out-of-scope symlink", "asset/" + enc(filepath.Join(media, "link.wav"))},
		{"out of scope", "asset/" + enc(filepath.Join(outside, "secret.wav"))},
		{"in-scope non-media", "asset/" + enc(filepath.Join(media, "notes.txt"))},
		{"relative path", "asset/" + "media%2Fclip.wav"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, body := get(t, c.path)
			if code < 400 {
				t.Fatalf("status %d, want a refusal (body %q)", code, body)
			}
			if strings.Contains(body, "secret") || strings.Contains(body, "notes") {
				t.Fatalf("status %d leaked %q", code, body)
			}
		})
	}
	// A double slash that still names the in-scope file serves that file, as
	// the asset handler does for the same asset:// URL.
	if code, body := get(t, "asset//"+enc(filepath.Join(media, "clip.wav"))); code != 200 || body != "RIFFclip" {
		t.Fatalf("double slash to in-scope media = %d %q", code, body)
	}
}
