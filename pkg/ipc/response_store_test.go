package ipc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestResponseStoreOneShotTTLAndBounds(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	store := ipc.NewResponseStore(ipc.ResponseStoreConfig{
		Threshold:  1024,
		TTL:        5 * time.Second,
		MaxEntries: 3,
		MaxBytes:   200,
		Now:        func() time.Time { return now },
	})

	// Basic Put + one-shot Take.
	tok, ok := store.Put(ipc.ResponseEntry{
		Data:        []byte(`{"hello":"world"}`),
		ContentType: "application/json; charset=utf-8",
		OK:          true,
	})
	if !ok || tok == "" {
		t.Fatalf("Put failed: tok=%q ok=%v", tok, ok)
	}
	if store.Len() != 1 || store.TotalBytes() != 17 {
		t.Fatalf("Len=%d TotalBytes=%d, want 1, 17", store.Len(), store.TotalBytes())
	}

	got, found := store.Take(tok)
	if !found || !got.OK || string(got.Data) != `{"hello":"world"}` {
		t.Fatalf("Take(%q) = (%+v, %v)", tok, got, found)
	}
	if store.Len() != 0 || store.TotalBytes() != 0 {
		t.Fatalf("after Take: Len=%d TotalBytes=%d, want 0, 0", store.Len(), store.TotalBytes())
	}
	// Second Take must fail (one-shot).
	if _, again := store.Take(tok); again {
		t.Fatal("expected second Take on same token to return false")
	}

	// TTL expiry cleans up abandoned entries.
	tokExpired, ok := store.Put(ipc.ResponseEntry{Data: make([]byte, 50), OK: true})
	if !ok {
		t.Fatal("Put for TTL test failed")
	}
	now = now.Add(6 * time.Second)
	if _, found := store.Take(tokExpired); found {
		t.Fatal("expected expired entry not to be returned")
	}
	if store.Len() != 0 || store.TotalBytes() != 0 {
		t.Fatalf("after expiry: Len=%d TotalBytes=%d, want 0, 0", store.Len(), store.TotalBytes())
	}

	// MaxEntries bound evicts oldest.
	var toks []string
	for i := 0; i < 4; i++ {
		tk, ok := store.Put(ipc.ResponseEntry{Data: []byte(fmt.Sprintf("item-%d", i)), OK: true})
		if !ok {
			t.Fatalf("Put %d failed", i)
		}
		toks = append(toks, tk)
	}
	if store.Len() != 3 {
		t.Fatalf("Len = %d, want 3", store.Len())
	}
	if _, found := store.Take(toks[0]); found {
		t.Fatal("expected oldest entry to be evicted when MaxEntries exceeded")
	}
	if entry, found := store.Take(toks[3]); !found || string(entry.Data) != "item-3" {
		t.Fatalf("newest entry missing: (%+v, %v)", entry, found)
	}

	// MaxBytes bound evicts oldest and rejects oversized single payload.
	store.Clear()
	if _, ok := store.Put(ipc.ResponseEntry{Data: make([]byte, 201), OK: true}); ok {
		t.Fatal("expected single payload exceeding MaxBytes to be rejected")
	}
	tkA, _ := store.Put(ipc.ResponseEntry{Data: make([]byte, 120), OK: true})
	tkB, ok := store.Put(ipc.ResponseEntry{Data: make([]byte, 120), OK: true})
	if !ok {
		t.Fatal("second 120-byte entry should evict first and succeed")
	}
	if _, found := store.Take(tkA); found {
		t.Fatal("expected first 120-byte entry evicted by MaxBytes bound")
	}
	if _, found := store.Take(tkB); !found {
		t.Fatal("expected second 120-byte entry present")
	}
}

func TestResponseStoreConcurrent(t *testing.T) {
	store := ipc.NewResponseStore()
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			payload := []byte(fmt.Sprintf(`{"worker":%d}`, id))
			for i := 0; i < 64; i++ {
				tok, ok := store.Put(ipc.ResponseEntry{Data: payload, OK: true})
				if !ok {
					t.Errorf("Put failed")
					return
				}
				entry, found := store.Take(tok)
				if !found || !bytes.Equal(entry.Data, payload) {
					t.Errorf("Take mismatch for worker %d", id)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	if store.Len() != 0 || store.TotalBytes() != 0 {
		t.Fatalf("store not empty after concurrent run: len=%d bytes=%d", store.Len(), store.TotalBytes())
	}
}

func TestParseIPCResponseToken(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"gouri://__ipc_res__/abc123", "abc123"},
		{"gouri://localhost/__ipc_res__/tok_456-xyz", "tok_456-xyz"},
		{"http://gouri.localhost/__ipc_res__/win789", "win789"},
		{"https://gouri.localhost/__ipc_res__/winTLS", "winTLS"},
		{"/__ipc_res__/rel001?ts=1", "rel001"},
	}
	for _, tc := range valid {
		got, ok := ipc.ParseIPCResponseToken(tc.raw)
		if !ok || got != tc.want {
			t.Errorf("ParseIPCResponseToken(%q) = (%q, %v), want (%q, true)", tc.raw, got, ok, tc.want)
		}
	}

	invalid := []string{
		"",
		"gouri://localhost/index.html",
		"gouri://__ipc_res__/",
		"gouri://localhost/__ipc_res__/",
		"gouri://__ipc_res__/../etc/passwd",
		"gouri://__ipc_res__/a/b",
		"https://example.com/__ipc_res__/abc123",
		"http://gouri.localhost:8080/__ipc_res__/abc123",
		"asset://localhost/__ipc_res__/abc123",
	}
	for _, raw := range invalid {
		if got, ok := ipc.ParseIPCResponseToken(raw); ok {
			t.Errorf("ParseIPCResponseToken(%q) = (%q, true), want false", raw, got)
		}
	}
}

func TestResponseStoreServeHTTPResponse(t *testing.T) {
	store := ipc.NewResponseStore()
	tok, _ := store.Put(ipc.ResponseEntry{
		Data:        []byte(`{"ok":true}`),
		ContentType: "application/json; charset=utf-8",
		OK:          true,
	})

	// Non-IPC URL is not handled.
	if _, _, _, handled := store.ServeHTTPResponse(http.MethodPost, "gouri://localhost/app.js", nil); handled {
		t.Fatal("expected normal asset URL not to be handled")
	}

	// OPTIONS preflight returns 204 + CORS + no-store.
	status, hdrs, body, handled := store.ServeHTTPResponse(http.MethodOptions, "gouri://__ipc_res__/"+tok, fromPage("gouri://localhost"))
	if !handled || status != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("OPTIONS = (%d, %v, len=%d, handled=%v)", status, hdrs, len(body), handled)
	}
	if hdrs["Access-Control-Allow-Origin"] != "gouri://localhost" || hdrs["Cache-Control"] != "no-store" {
		t.Fatalf("unexpected OPTIONS headers: %+v", hdrs)
	}

	// POST serves payload once with required headers.
	status, hdrs, body, handled = store.ServeHTTPResponse(http.MethodPost, "http://gouri.localhost/__ipc_res__/"+tok, fromPage("gouri://localhost"))
	if !handled || status != http.StatusOK || string(body) != `{"ok":true}` {
		t.Fatalf("POST = (%d, %q, handled=%v)", status, string(body), handled)
	}
	if hdrs["Cache-Control"] != "no-store" || hdrs["Access-Control-Allow-Origin"] != "gouri://localhost" || hdrs[ipc.HeaderIPCStatus] != "ok" {
		t.Fatalf("unexpected POST headers: %+v", hdrs)
	}
	if !strings.Contains(hdrs["Access-Control-Expose-Headers"], ipc.HeaderIPCStatus) {
		t.Fatalf("missing expose header: %+v", hdrs)
	}

	// Second POST returns 404 (one-shot deleted on read).
	status, _, _, handled = store.ServeHTTPResponse(http.MethodPost, "gouri://__ipc_res__/"+tok, fromPage("gouri://localhost"))
	if !handled || status != http.StatusNotFound {
		t.Fatalf("second POST = (%d, handled=%v), want (404, true)", status, handled)
	}
}

func TestCanUseIPCResponseScheme(t *testing.T) {
	allow := [][2]string{
		{"gouri://localhost", "gouri://localhost/index.html"},
		{"http://localhost:5173", "http://localhost:5173/"},
		{"http://gouri.localhost", "http://gouri.localhost/index.html"},
		{"https://gouri.localhost", "https://gouri.localhost/index.html"},
		{"", "gouri://localhost/app"},
	}
	for _, tc := range allow {
		if !ipc.CanUseIPCResponseScheme(tc[0], tc[1]) {
			t.Errorf("CanUseIPCResponseScheme(%q, %q) = false, want true", tc[0], tc[1])
		}
	}

	deny := [][2]string{
		{"", ""},
		{"null", "about:blank"},
		{"", "data:text/html,<h1>hi</h1>"},
		{"file://", "file:///tmp/index.html"},
		{"blob:", "blob:null/123"},
	}
	for _, tc := range deny {
		if ipc.CanUseIPCResponseScheme(tc[0], tc[1]) {
			t.Errorf("CanUseIPCResponseScheme(%q, %q) = true, want false", tc[0], tc[1])
		}
	}
}

func TestFormatResolveJSWithStoreAndFallback(t *testing.T) {
	store := ipc.NewResponseStore()

	// 1. Small payload stays inline.
	smallJS, err := ipc.FormatResolveJSWithStore(core.NewInvokeResponse("req_small", map[string]int{"x": 1}), store)
	if err != nil {
		t.Fatalf("small FormatResolveJSWithStore error: %v", err)
	}
	if !strings.HasPrefix(smallJS, "window.__GOURI_INTERNALS__.resolve(") || store.Len() != 0 {
		t.Fatalf("expected small payload inline with 0 stored entries, got %q (len=%d)", smallJS, store.Len())
	}

	// 2. Large json.RawMessage (> 16 KiB) offloads with zero escaping and compact trigger.
	largeRaw := makeLargeJSONPayload(32 * 1024)
	ctx := ipc.WithResponseStore(context.Background(), store)
	triggerJS, err := ipc.FormatResolveJSContext(ctx, core.NewInvokeResponse("req_large", largeRaw))
	if err != nil {
		t.Fatalf("large FormatResolveJSContext error: %v", err)
	}
	if !strings.HasPrefix(triggerJS, `window.__gouri_ipc_fetch("req_large","`) || len(triggerJS) > 100 {
		t.Fatalf("expected compact __gouri_ipc_fetch trigger, got len=%d %q", len(triggerJS), triggerJS)
	}
	if store.Len() != 1 {
		t.Fatalf("expected 1 stored response, got %d", store.Len())
	}
	tok := extractTokenFromTrigger(t, triggerJS)
	entry, ok := store.Take(tok)
	if !ok || !entry.OK || !bytes.Equal(entry.Data, largeRaw) {
		t.Fatalf("stored large raw payload mismatch: ok=%v len=%d want=%d", ok, len(entry.Data), len(largeRaw))
	}

	// 3. RawBinary offloads raw bytes when store present, falls back to base64 inline when store nil.
	rawBin := []byte{0, 1, 2, 253, 254, 255}
	binTrigger, err := ipc.FormatResolveJSWithStore(core.NewInvokeResponse("req_bin", ipc.NewRawBinary(rawBin, "")), store)
	if err != nil {
		t.Fatalf("RawBinary fast-path error: %v", err)
	}
	binTok := extractTokenFromTrigger(t, binTrigger)
	binEntry, ok := store.Take(binTok)
	if !ok || !binEntry.IsBinary || binEntry.ContentType != "application/octet-stream" || !bytes.Equal(binEntry.Data, rawBin) {
		t.Fatalf("stored RawBinary mismatch: %+v", binEntry)
	}

	inlineBinJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_bin_inline", ipc.NewRawBinary(rawBin, "")))
	if err != nil {
		t.Fatalf("RawBinary inline fallback error: %v", err)
	}
	if !strings.Contains(inlineBinJS, ipc.BinaryResponseKey) {
		t.Fatalf("expected inline RawBinary fallback to contain %s, got %s", ipc.BinaryResponseKey, inlineBinJS)
	}

	// 4. MaybeOffloadResolveJS upgrades legacy large FormatResolveJS output.
	legacyLargeJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_legacy", largeRaw))
	if err != nil {
		t.Fatalf("legacy FormatResolveJS error: %v", err)
	}
	offloaded := ipc.MaybeOffloadResolveJS(legacyLargeJS, store)
	if !strings.HasPrefix(offloaded, `window.__gouri_ipc_fetch("req_legacy","`) {
		t.Fatalf("MaybeOffloadResolveJS did not offload: %q", offloaded[:min(len(offloaded), 80)])
	}
	offTok := extractTokenFromTrigger(t, offloaded)
	offEntry, ok := store.Take(offTok)
	if !ok || !offEntry.IsEnvelope {
		t.Fatalf("expected envelope entry from MaybeOffloadResolveJS, got %+v ok=%v", offEntry, ok)
	}
}

func TestLargeIPCResponseEndToEndNode(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found in PATH")
	}

	store := ipc.NewResponseStore()
	largeRaw := makeLargeJSONPayload(48 * 1024)
	largeTrigger, err := ipc.FormatResolveJSWithStore(core.NewInvokeResponse("req_1", largeRaw), store)
	if err != nil {
		t.Fatal(err)
	}
	rawBytes := []byte{11, 22, 33, 44, 55, 66}
	binTrigger, err := ipc.FormatResolveJSWithStore(core.NewInvokeResponse("req_2", ipc.NewRawBinary(rawBytes, "")), store)
	if err != nil {
		t.Fatal(err)
	}
	bigErrMsg := strings.Repeat("E", 20*1024)
	errTrigger, err := ipc.FormatResolveJSWithStore(core.InvokeResponse{ID: "req_3", OK: false, Error: bigErrMsg}, store)
	if err != nil {
		t.Fatal(err)
	}
	legacyJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_4", largeRaw))
	if err != nil {
		t.Fatal(err)
	}
	envTrigger := ipc.MaybeOffloadResolveJS(legacyJS, store)

	// Collect the HTTP responses served by ResponseStore so Node can simulate WebView fetch.
	type mockResp struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
		Bytes   []int             `json:"bytes,omitempty"`
	}
	entries := map[string]mockResp{}
	for _, trig := range []string{largeTrigger, binTrigger, errTrigger, envTrigger} {
		tok := extractTokenFromTrigger(t, trig)
		status, hdrs, body, handled := store.ServeHTTPResponse(http.MethodPost, "gouri://__ipc_res__/"+tok, fromPage("gouri://localhost"))
		if !handled || status != http.StatusOK {
			t.Fatalf("ServeHTTPResponse(%s) failed: status=%d handled=%v", tok, status, handled)
		}
		mr := mockResp{Status: status, Headers: hdrs}
		if strings.Contains(hdrs["Content-Type"], "octet-stream") {
			mr.Bytes = make([]int, len(body))
			for i, b := range body {
				mr.Bytes[i] = int(b)
			}
		} else {
			mr.Body = string(body)
		}
		entries[tok] = mr
	}
	entriesJSON, _ := json.Marshal(entries)

	runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

const storeMap = new Map(Object.entries(JSON.parse(process.env.STORE_JSON)));
const fetched = [];

const windowObj = {
  location: { protocol: "gouri:", host: "localhost", hostname: "localhost", origin: "gouri://localhost" },
  webkit: {
    messageHandlers: {
      gouri: {
        postMessage() {},
      },
    },
  },
  async fetch(url) {
    fetched.push(url);
    const m = url.match(/__ipc_res__\/([^/?#]+)$/);
    const tok = m ? decodeURIComponent(m[1]) : "";
    const entry = storeMap.get(tok);
    if (!entry) {
      return { ok: false, status: 404, headers: new Headers(), async text() { return "not found"; } };
    }
    storeMap.delete(tok);
    return {
      ok: entry.status >= 200 && entry.status < 300,
      status: entry.status,
      headers: new Headers(entry.headers),
      async json() { return JSON.parse(entry.body); },
      async text() { return entry.body; },
      async arrayBuffer() { return new Uint8Array(entry.bytes).buffer; },
    };
  },
};

globalThis.window = windowObj;
vm.runInThisContext(process.env.BRIDGE_SCRIPT);

assert.equal(typeof window.__gouri_ipc_fetch, "function");
// Exercise the ResponseStore fallback path explicitly (used for >4 KiB args or hosts without /__ipc__/).
window.__GOURI_INTERNALS__.directIPC = false;

// 1. Large JSON on gouri://localhost -> same-origin URL.
const p1 = window.__GOURI_INTERNALS__.invoke("large_json");
vm.runInThisContext(process.env.LARGE_TRIGGER);
const r1 = await p1;
assert.equal(r1.kind, "large");
assert.ok(r1.blob.length > 32000);
assert.ok(fetched[0].startsWith("gouri://localhost/__ipc_res__/"), "got " + fetched[0]);

// 2. Binary on Windows virtual host http://gouri.localhost -> virtual host URL.
window.location = { protocol: "http:", host: "gouri.localhost", hostname: "gouri.localhost", origin: "http://gouri.localhost" };
const p2 = window.__GOURI_INTERNALS__.invoke("raw_bin");
vm.runInThisContext(process.env.BIN_TRIGGER);
const r2 = await p2;
assert.ok(r2 instanceof ArrayBuffer);
assert.deepEqual([...new Uint8Array(r2)], [11, 22, 33, 44, 55, 66]);
assert.ok(fetched[1].startsWith("http://gouri.localhost/__ipc_res__/"), "got " + fetched[1]);

// 3. Large error on dev server http://localhost:5173 -> gouri://__ipc_res__/ URL.
window.location = { protocol: "http:", host: "localhost:5173", hostname: "localhost", origin: "http://localhost:5173" };
const p3 = window.__GOURI_INTERNALS__.invoke("big_err");
vm.runInThisContext(process.env.ERR_TRIGGER);
await assert.rejects(p3, (e) => e instanceof Error && e.message.length === 20 * 1024);
assert.ok(fetched[2].startsWith("gouri://__ipc_res__/"), "got " + fetched[2]);

// 4. Legacy offloaded envelope.
const p4 = window.__GOURI_INTERNALS__.invoke("legacy_env");
vm.runInThisContext(process.env.ENV_TRIGGER);
const r4 = await p4;
assert.equal(r4.kind, "large");
assert.ok(r4.blob.length > 32000);
`
	cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
	cmd.Env = append(cmd.Environ(),
		"BRIDGE_SCRIPT="+ipc.BridgeScript(),
		"STORE_JSON="+string(entriesJSON),
		"LARGE_TRIGGER="+largeTrigger,
		"BIN_TRIGGER="+binTrigger,
		"ERR_TRIGGER="+errTrigger,
		"ENV_TRIGGER="+envTrigger,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Node large IPC end-to-end test failed: %v\n%s", err, string(out))
	}
}

func extractTokenFromTrigger(t *testing.T, trigger string) string {
	t.Helper()
	// window.__gouri_ipc_fetch("<id>","<token>");
	parts := strings.Split(trigger, `"`)
	if len(parts) < 5 {
		t.Fatalf("unexpected trigger format: %q", trigger)
	}
	return parts[3]
}

func makeLargeJSONPayload(targetBytes int) json.RawMessage {
	blob := strings.Repeat("abcdefghij", (targetBytes/10)+1)
	b, _ := json.Marshal(map[string]any{
		"kind": "large",
		"blob": blob,
	})
	return json.RawMessage(b)
}

// legacyFormatResolveJS reproduces the pre-upgrade allocation path for apples-to-apples benchmarking.
func legacyFormatResolveJS(resp core.InvokeResponse) (string, error) {
	b, err := json.Marshal(resp)
	if err != nil {
		return "", err
	}
	s := string(b)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return fmt.Sprintf("window.__GOURI_INTERNALS__.resolve(%s);", s), nil
}

func BenchmarkLargeIPCResponseAlloc(b *testing.B) {
	const payloadSize = 1 << 20 // 1 MiB
	raw1MiB := makeLargeJSONPayload(payloadSize)
	bin1MiB := bytes.Repeat([]byte{0x42}, payloadSize)
	type record struct {
		Kind string `json:"kind"`
		Blob string `json:"blob"`
	}
	struct1MiB := record{
		Kind: "large",
		Blob: strings.Repeat("abcdefghij", payloadSize/10),
	}

	b.Run("LegacyInline_RawMessage_1MiB", func(b *testing.B) {
		resp := core.NewInvokeResponse("req_1", raw1MiB)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			js, err := legacyFormatResolveJS(resp)
			if err != nil || len(js) == 0 {
				b.Fatal(err)
			}
		}
	})

	b.Run("FastPath_RawMessage_1MiB", func(b *testing.B) {
		store := ipc.NewResponseStore()
		resp := core.NewInvokeResponse("req_1", raw1MiB)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			js, err := ipc.FormatResolveJSWithStore(resp, store)
			if err != nil || len(js) == 0 {
				b.Fatal(err)
			}
			// Simulate one-shot retrieval so store stays steady-state.
			parts := strings.Split(js, `"`)
			_, _ = store.Take(parts[3])
		}
	})

	b.Run("LegacyInline_Struct_1MiB", func(b *testing.B) {
		resp := core.NewInvokeResponse("req_1", struct1MiB)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			js, err := legacyFormatResolveJS(resp)
			if err != nil || len(js) == 0 {
				b.Fatal(err)
			}
		}
	})

	b.Run("FastPath_Struct_1MiB", func(b *testing.B) {
		store := ipc.NewResponseStore()
		resp := core.NewInvokeResponse("req_1", struct1MiB)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			js, err := ipc.FormatResolveJSWithStore(resp, store)
			if err != nil || len(js) == 0 {
				b.Fatal(err)
			}
			parts := strings.Split(js, `"`)
			_, _ = store.Take(parts[3])
		}
	})

	b.Run("FastPath_RawBinary_1MiB", func(b *testing.B) {
		store := ipc.NewResponseStore()
		resp := core.NewInvokeResponse("req_1", ipc.NewRawBinary(bin1MiB, "application/octet-stream"))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			js, err := ipc.FormatResolveJSWithStore(resp, store)
			if err != nil || len(js) == 0 {
				b.Fatal(err)
			}
			parts := strings.Split(js, `"`)
			_, _ = store.Take(parts[3])
		}
	})
}
