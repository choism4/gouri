package protocol_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
)

type prefixScope struct{ root string }

func (s prefixScope) IsAllowed(p string) bool {
	return strings.HasPrefix(filepath.Clean(p), s.root+string(filepath.Separator))
}

func tauriConvertFileSrc(p string) string {
	return "asset://localhost/" + url.PathEscape(filepath.ToSlash(p))
}

func TestAssetHandlerServesOnlyScopedFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(root, "allowed")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(allowed, "a b.png")
	secret := filepath.Join(root, "secret.txt")
	for _, f := range []string{img, secret} {
		if err := os.WriteFile(f, []byte("data-"+filepath.Base(f)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := protocol.NewAssetHandler(prefixScope{root: allowed})

	resp := h.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(img), map[string]string{"Origin": "gouri://localhost"}, nil)
	if resp.StatusCode != http.StatusOK || string(resp.Data) != "data-a b.png" {
		t.Fatalf("scoped file: status %d data %q", resp.StatusCode, resp.Data)
	}
	if resp.Headers["Access-Control-Allow-Origin"] != "gouri://localhost" {
		t.Fatalf("ACAO = %q, want app origin", resp.Headers["Access-Control-Allow-Origin"])
	}
	if !strings.Contains(resp.Headers["Access-Control-Expose-Headers"], "Content-Range") {
		t.Fatalf("Expose-Headers = %q, want range metadata exposed", resp.Headers["Access-Control-Expose-Headers"])
	}
	// encodeURIComponent form used by @tauri-apps/api (slashes as %2F).
	enc := "asset://localhost/" + strings.ReplaceAll(url.QueryEscape(filepath.ToSlash(img)), "+", "%20")
	if resp := h.Handle(context.Background(), http.MethodGet, enc, nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("encodeURIComponent URL: status %d", resp.StatusCode)
	}
	resp = h.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(img), map[string]string{"Origin": "https://evil.example"}, nil)
	if _, ok := resp.Headers["Access-Control-Allow-Origin"]; ok {
		t.Fatal("remote origin received a CORS grant")
	}
	for name, u := range map[string]string{
		"outside scope": tauriConvertFileSrc(secret),
		"traversal":     tauriConvertFileSrc(allowed + "/../secret.txt"),
	} {
		if resp := h.Handle(context.Background(), http.MethodGet, u, nil, nil); resp.StatusCode != http.StatusForbidden || len(resp.Data) != 0 {
			t.Errorf("%s: status %d data %q, want 403", name, resp.StatusCode, resp.Data)
		}
	}
	if resp := h.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(filepath.Join(allowed, "missing.png")), nil, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing file status %d, want 404", resp.StatusCode)
	}
	resp = h.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(img), map[string]string{"Range": "bytes=0-3"}, nil)
	if resp.StatusCode != http.StatusPartialContent || string(resp.Data) != "data" {
		t.Errorf("range: status %d data %q", resp.StatusCode, resp.Data)
	}
	if resp := protocol.NewAssetHandler(nil).Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(img), nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("nil scope status %d, want 403", resp.StatusCode)
	}
}

// Regression: gouri:// local-file responses carried Access-Control-Allow-Origin: *
// so any origin able to fetch the scheme could read files under the roots.
func TestLocalFileResponsesAreNotWorldReadable(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "x.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	router, err := protocol.NewFromConfig(core.Config{ProductName: "T", Identifier: "com.example.t"}, false, nil, protocol.WithLocalFileRoot(dir))
	if err != nil {
		t.Fatal(err)
	}
	u := "gouri://localhost/asset/x.txt"
	resp := router.Handle(context.Background(), http.MethodGet, u, map[string]string{"Origin": "https://evil.example"}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if v, ok := resp.Headers["Access-Control-Allow-Origin"]; ok {
		t.Fatalf("remote origin got ACAO %q", v)
	}
	// The development server is trusted only where the runtime names it.
	dev := map[string]string{"origin": "http://localhost:5173"}
	if resp := router.Handle(context.Background(), http.MethodGet, u, dev, nil); resp.Headers["Access-Control-Allow-Origin"] != "" {
		t.Fatalf("a server on this machine got ACAO %q", resp.Headers["Access-Control-Allow-Origin"])
	}
	ctx := ipc.RuntimeGuard{Origins: []string{"http://localhost:5173/"}}.SchemeContext(context.Background())
	if resp := router.Handle(ctx, http.MethodGet, u, dev, nil); resp.Headers["Access-Control-Allow-Origin"] != "http://localhost:5173" {
		t.Fatalf("dev origin ACAO = %q", resp.Headers["Access-Control-Allow-Origin"])
	}
}

func TestAssetScopeFileName(t *testing.T) {
	root := t.TempDir()
	scope := plugin.NewFSScope(core.FsScopeConfig{Allow: []string{filepath.Join(root, "*.txt")}}, nil)
	handler := protocol.NewAssetHandler(scope)
	file := filepath.Join(root, "Report.TXT")
	if err := os.WriteFile(file, []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	resp := handler.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(file), map[string]string{"Range": "bytes=1-3"}, nil)
	if runtime.GOOS == "linux" {
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("Linux case-sensitive allow: %d", resp.StatusCode)
		}
		return
	}
	if resp.StatusCode != http.StatusPartialContent || string(resp.Data) != "bcd" {
		t.Fatalf("range = %d %q", resp.StatusCode, resp.Data)
	}
}

type resolvedAsset struct{ path string }

func (s resolvedAsset) IsAllowed(string) bool                    { return true }
func (s resolvedAsset) ResolveAllowedPath(string) (string, bool) { return s.path, true }

func TestAssetUsesResolvedFile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "note.txt")
	if err := os.WriteFile(file, []byte("checked"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := protocol.NewAssetHandler(resolvedAsset{file})
	resp := handler.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(filepath.Join(root, "alias.txt")), nil, nil)
	if resp.StatusCode != http.StatusOK || string(resp.Data) != "checked" {
		t.Fatalf("response %d %q", resp.StatusCode, resp.Data)
	}
}
