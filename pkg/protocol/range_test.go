package protocol_test

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/pkg/protocol"
)

func TestApplyRangeWindowClampsChunks(t *testing.T) {
	t.Parallel()

	// Within cap: unchanged.
	s, e := protocol.ApplyRangeWindow(0, 99, 1000, protocol.RangeConfig{MaxChunkBytes: 256})
	if s != 0 || e != 99 {
		t.Fatalf("within cap = [%d,%d], want [0,99]", s, e)
	}

	// Open-ended / larger than cap: clamped to MaxChunkBytes.
	s, e = protocol.ApplyRangeWindow(100, 9999, 10000, protocol.RangeConfig{MaxChunkBytes: 256})
	if s != 100 || e != 355 {
		t.Fatalf("clamped = [%d,%d], want [100,355]", s, e)
	}

	// Negative MaxChunkBytes disables clamping.
	s, e = protocol.ApplyRangeWindow(0, 9999, 10000, protocol.RangeConfig{MaxChunkBytes: -1})
	if s != 0 || e != 9999 {
		t.Fatalf("unlimited = [%d,%d], want [0,9999]", s, e)
	}

	// Empty total yields invalid window.
	s, e = protocol.ApplyRangeWindow(0, 0, 0, protocol.DefaultRangeConfig())
	if s != 0 || e != -1 {
		t.Fatalf("empty total = [%d,%d], want [0,-1]", s, e)
	}
}

func TestServeLocalFileRangeCapsAndFullBodyFallback(t *testing.T) {
	t.Parallel()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("0123456789abcdef"), 64) // 1024 bytes
	filePath := filepath.Join(dir, "sample.bin")
	if err := os.WriteFile(filePath, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := protocol.RangeConfig{
		MaxChunkBytes:    128,
		ReadBufferBytes:  32,
		MaxFullBodyBytes: 512,
	}

	// 1. Open-ended Range request is clamped to MaxChunkBytes (128).
	resp := protocol.ServeLocalFileRange(filePath, int64(len(payload)), http.MethodGet, map[string]string{
		"Range": "bytes=64-",
	}, cfg)
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("open-ended range status = %d, want 206", resp.StatusCode)
	}
	if resp.Headers["Content-Range"] != "bytes 64-191/1024" || resp.Headers["Content-Length"] != "128" {
		t.Fatalf("unexpected open-ended headers: %+v", resp.Headers)
	}
	if !bytes.Equal(resp.Data, payload[64:192]) {
		t.Fatalf("open-ended payload mismatch: len=%d", len(resp.Data))
	}

	// 2. Non-ranged GET exceeding MaxFullBodyBytes returns bounded 206 instead of reading full file.
	resp = protocol.ServeLocalFileRange(filePath, int64(len(payload)), http.MethodGet, nil, cfg)
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("oversized non-ranged GET status = %d, want 206", resp.StatusCode)
	}
	if resp.Headers["Content-Range"] != "bytes 0-127/1024" || resp.Headers["Content-Length"] != "128" {
		t.Fatalf("unexpected oversized GET headers: %+v", resp.Headers)
	}
	if !bytes.Equal(resp.Data, payload[:128]) {
		t.Fatal("oversized GET data mismatch")
	}

	// 3. Default RangeConfig serves non-ranged GET as 200 OK with full body (RFC 9110).
	resp = protocol.ServeLocalFileRange(filePath, int64(len(payload)), http.MethodGet, nil, protocol.DefaultRangeConfig())
	if resp.StatusCode != http.StatusOK || len(resp.Data) != len(payload) || resp.Headers["Content-Length"] != "1024" {
		t.Fatalf("default non-ranged GET mismatch: status=%d len=%d headers=%+v", resp.StatusCode, len(resp.Data), resp.Headers)
	}

	// 4. HEAD on oversized file still returns 200 OK with full Content-Length and empty body.
	resp = protocol.ServeLocalFileRange(filePath, int64(len(payload)), http.MethodHead, nil, cfg)
	if resp.StatusCode != http.StatusOK || len(resp.Data) != 0 || resp.Headers["Content-Length"] != "1024" {
		t.Fatalf("HEAD response mismatch: status=%d len=%d headers=%+v", resp.StatusCode, len(resp.Data), resp.Headers)
	}

	// 5. Router.WithRangeConfig and AssetHandler.WithRangeConfig honor custom caps.
	router := protocol.NewRouter(
		protocol.WithLocalFileRoot(dir),
		protocol.WithRangeConfig(cfg),
	)
	rResp := router.Handle(context.Background(), http.MethodGet, "gouri://localhost/asset/sample.bin", map[string]string{
		"Range": "bytes=0-",
	}, nil)
	if rResp.StatusCode != http.StatusPartialContent || len(rResp.Data) != 128 {
		t.Fatalf("router ranged response: status=%d len=%d", rResp.StatusCode, len(rResp.Data))
	}

	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	realFile := filepath.Join(realDir, "sample.bin")
	ah := protocol.NewAssetHandler(prefixScope{root: realDir}).WithRangeConfig(cfg)
	aResp := ah.Handle(context.Background(), http.MethodGet, tauriConvertFileSrc(realFile), map[string]string{
		"Range": "bytes=200-",
	}, nil)
	if aResp.StatusCode != http.StatusPartialContent || aResp.Headers["Content-Range"] != "bytes 200-327/1024" || len(aResp.Data) != 128 {
		t.Fatalf("asset handler ranged response: status=%d headers=%+v len=%d", aResp.StatusCode, aResp.Headers, len(aResp.Data))
	}
}

func TestServeLocalFileRangeRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("media.bin", []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	got := protocol.ServeLocalFileRange("media.bin", 6, http.MethodGet, map[string]string{"Range": "bytes=1-3"}, protocol.DefaultRangeConfig())
	if got.StatusCode != 206 || string(got.Data) != "bcd" {
		t.Fatalf("got %d %q", got.StatusCode, got.Data)
	}
}
