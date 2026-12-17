package ipc_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestParseDirectIPCRequest(t *testing.T) {
	t.Run("valid URL forms and argument sources", func(t *testing.T) {
		argsJSON := `{"count":42,"label":"alpha"}`
		qArgs := url.QueryEscape(argsJSON)
		b64Args := base64.StdEncoding.EncodeToString([]byte(argsJSON))

		cases := []struct {
			name    string
			method  string
			rawURL  string
			headers map[string]string
			body    []byte
			wantCmd string
			wantID  string
			wantWin string
			wantArg string
		}{
			{
				name:    "gouri host query args",
				method:  http.MethodGet,
				rawURL:  "gouri://__ipc__/get_status?id=gouri_7&w=inspector&a=" + qArgs,
				wantCmd: "get_status",
				wantID:  "gouri_7",
				wantWin: "inspector",
				wantArg: argsJSON,
			},
			{
				name:    "gouri localhost path encoded plugin cmd",
				method:  http.MethodGet,
				rawURL:  "gouri://localhost/__ipc__/plugin%3Awindow%7Cis_fullscreen?id=req_2&w=main",
				wantCmd: "plugin:window|is_fullscreen",
				wantID:  "req_2",
				wantWin: "main",
				wantArg: "",
			},
			{
				name:    "windows virtual host http",
				method:  http.MethodGet,
				rawURL:  "http://gouri.localhost/__ipc__/compute?a=%5B1%2C2%5D",
				wantCmd: "compute",
				wantID:  "direct",
				wantWin: "",
				wantArg: "[1,2]",
			},
			{
				name:   "windows virtual host https with header args",
				method: http.MethodGet,
				rawURL: "https://gouri.localhost/__ipc__/from_header",
				headers: map[string]string{
					ipc.HeaderIPCArgs:   url.PathEscape(argsJSON),
					ipc.HeaderIPCWindow: "settings",
					ipc.HeaderIPCReqID:  "hdr_9",
				},
				wantCmd: "from_header",
				wantID:  "hdr_9",
				wantWin: "settings",
				wantArg: argsJSON,
			},
			{
				name:   "relative path with base64 header args",
				method: http.MethodGet,
				rawURL: "/__ipc__/from_b64",
				headers: map[string]string{
					"x-gouri-args-b64": b64Args,
				},
				wantCmd: "from_b64",
				wantID:  "direct",
				wantArg: argsJSON,
			},
			{
				name:    "post body fallback",
				method:  http.MethodPost,
				rawURL:  "gouri://localhost/__ipc__/from_body",
				body:    []byte(argsJSON),
				wantCmd: "from_body",
				wantID:  "direct",
				wantArg: argsJSON,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req, matched, err := ipc.ParseDirectIPCRequest(tc.method, tc.rawURL, tc.headers, tc.body)
				if err != nil || !matched {
					t.Fatalf("ParseDirectIPCRequest(%q) = (%+v, matched=%v, err=%v)", tc.rawURL, req, matched, err)
				}
				if req.Cmd != tc.wantCmd || req.ID != tc.wantID || req.WindowLabel != tc.wantWin || string(req.Args) != tc.wantArg {
					t.Fatalf("got (%q, %q, %q, %q), want (%q, %q, %q, %q)",
						req.Cmd, req.ID, req.WindowLabel, string(req.Args),
						tc.wantCmd, tc.wantID, tc.wantWin, tc.wantArg)
				}
			})
		}
	})

	t.Run("non-direct URLs do not match", func(t *testing.T) {
		nonMatches := []string{
			"",
			"gouri://localhost/index.html",
			"gouri://__ipc_res__/abc123",
			"gouri://localhost/__ipc_res__/abc123",
			"https://example.com/__ipc__/ping",
			"http://gouri.localhost:5173/__ipc__/ping",
			"asset://localhost/__ipc__/ping",
		}
		for _, raw := range nonMatches {
			if ipc.IsDirectIPCURL(raw) {
				t.Errorf("IsDirectIPCURL(%q) = true, want false", raw)
			}
			if _, matched, err := ipc.ParseDirectIPCRequest(http.MethodGet, raw, nil, nil); matched || err != nil {
				t.Errorf("ParseDirectIPCRequest(%q) = (matched=%v, err=%v), want (false, nil)", raw, matched, err)
			}
		}
	})

	t.Run("malformed direct IPC URLs match and return error", func(t *testing.T) {
		malformed := []struct {
			raw     string
			headers map[string]string
		}{
			{raw: "gouri://__ipc__/"},
			{raw: "gouri://localhost/__ipc__/"},
			{raw: "gouri://__ipc__/a/b"},
			{raw: "gouri://__ipc__/.."},
			{raw: "gouri://__ipc__/cmd?a=%7Bbroken"},
			{raw: "gouri://__ipc__/cmd", headers: map[string]string{ipc.HeaderIPCArgsB64: "%%%not-b64%%%"}},
		}
		for _, tc := range malformed {
			_, matched, err := ipc.ParseDirectIPCRequest(http.MethodGet, tc.raw, tc.headers, nil)
			if !matched || err == nil {
				t.Errorf("ParseDirectIPCRequest(%q) = (matched=%v, err=%v), want (true, non-nil)", tc.raw, matched, err)
			}
		}
	})
}

func TestResolveSchemeCallerOrigin(t *testing.T) {
	cases := []struct {
		name         string
		headers      map[string]string
		fallbackPage string
		wantOrigin   string
		wantPage     string
	}{
		{
			name:         "same-origin GET uses fallback page URL",
			fallbackPage: "gouri://localhost/index.html",
			wantOrigin:   "gouri://localhost",
			wantPage:     "gouri://localhost/index.html",
		},
		{
			name:         "dev server cross-origin GET uses Origin header",
			headers:      map[string]string{"Origin": "http://localhost:5173"},
			fallbackPage: "http://localhost:5173/dashboard",
			wantOrigin:   "http://localhost:5173",
			wantPage:     "http://localhost:5173/dashboard",
		},
		{
			name:         "sandboxed iframe Origin null never inherits local fallback page",
			headers:      map[string]string{"Origin": "null"},
			fallbackPage: "gouri://localhost/index.html",
			wantOrigin:   "null",
			wantPage:     "null",
		},
		{
			name:         "remote iframe Origin overrides local main-frame fallback",
			headers:      map[string]string{"Origin": "https://untrusted.example", "Referer": "https://untrusted.example/embed"},
			fallbackPage: "gouri://localhost/index.html",
			wantOrigin:   "https://untrusted.example",
			wantPage:     "https://untrusted.example/embed",
		},
		{
			name:         "Referer used when Origin absent",
			headers:      map[string]string{"Referer": "http://gouri.localhost/sub/page"},
			fallbackPage: "http://gouri.localhost/",
			wantOrigin:   "http://gouri.localhost",
			wantPage:     "http://gouri.localhost/sub/page",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotOrigin, gotPage := ipc.ResolveSchemeCallerOrigin(tc.headers, tc.fallbackPage)
			if gotOrigin != tc.wantOrigin || gotPage != tc.wantPage {
				t.Fatalf("ResolveSchemeCallerOrigin = (%q, %q), want (%q, %q)", gotOrigin, gotPage, tc.wantOrigin, tc.wantPage)
			}
		})
	}
}

func TestRouterServeDirectHTTP(t *testing.T) {
	router := ipc.NewRouter()
	router.SetPolicy(&ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				ID:              "main-rule",
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://localhost", "http://gouri.localhost", "http://localhost:*"},
				AllowedCommands: []string{"echo_raw", "echo_struct", "get_bin", "legacy_bin", "fail_cmd", "panic_cmd", "whoami"},
				DeniedCommands:  []string{"secret_cmd"},
			},
		},
	})

	rawPayload := json.RawMessage(`{"items":[1,2,3],"ok":true}`)
	binPayload := []byte{0x00, 0x11, 0x22, 0xFE, 0xFF}

	router.Bind("echo_raw", func(ctx context.Context, args json.RawMessage) (any, error) {
		return rawPayload, nil
	})
	router.Bind("echo_struct", func(ctx context.Context, args json.RawMessage) (any, error) {
		var in struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, err
		}
		return map[string]any{"hello": in.Name, "zero": 0, "flag": false}, nil
	})
	router.Bind("get_bin", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return ipc.NewRawBinary(binPayload, "application/octet-stream"), nil
	})
	router.Bind("legacy_bin", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return ipc.BinaryResponse(binPayload), nil
	})
	router.Bind("fail_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return nil, errors.New("ERR_NOT_FOUND: item missing")
	})
	router.Bind("panic_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		panic("boom")
	})
	router.Bind("secret_cmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return "secret", nil
	})
	router.Bind("whoami", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return map[string]string{
			"window": ipc.WindowLabelFromContext(ctx),
			"native": ipc.NativeWindowLabelFromContext(ctx),
			"origin": ipc.OriginFromContext(ctx),
		}, nil
	})

	baseCtx := ipc.WithNativeWindowLabel(context.Background(), "main")
	baseCtx = ipc.WithOrigin(baseCtx, "gouri://localhost")
	baseCtx = ipc.WithPageURL(baseCtx, "gouri://localhost/index.html")

	// 1. json.RawMessage zero-copy passthrough
	status, hdrs, body, handled := router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://localhost/__ipc__/echo_raw?id=r1&w=main", nil, nil)
	if !handled || status != http.StatusOK || !bytes.Equal(body, rawPayload) {
		t.Fatalf("echo_raw = (%d, %q, handled=%v)", status, string(body), handled)
	}
	if hdrs[ipc.HeaderIPCStatus] != "ok" || hdrs["Cache-Control"] != "no-store" || hdrs["Access-Control-Allow-Origin"] != "*" {
		t.Fatalf("unexpected echo_raw headers: %+v", hdrs)
	}

	// 2. Struct with query JSON args
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "http://gouri.localhost/__ipc__/echo_struct?a=%7B%22name%22%3A%22world%22%7D", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCStatus] != "ok" {
		t.Fatalf("echo_struct failed: status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil || decoded["hello"] != "world" || decoded["flag"] != false {
		t.Fatalf("echo_struct body mismatch: %q", string(body))
	}

	// 3. RawBinary -> zero base64 + X-Gouri-IPC-Binary: 1
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://__ipc__/get_bin", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCStatus] != "ok" || hdrs[ipc.HeaderIPCBinary] != "1" || !bytes.Equal(body, binPayload) {
		t.Fatalf("get_bin mismatch: status=%d hdrs=%+v body=%x", status, hdrs, body)
	}

	// 4. Legacy BinaryResponse decoded once to raw bytes
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://__ipc__/legacy_bin", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCBinary] != "1" || !bytes.Equal(body, binPayload) {
		t.Fatalf("legacy_bin mismatch: status=%d hdrs=%+v body=%x", status, hdrs, body)
	}

	// 5. Handler error and panic -> X-Gouri-IPC-Status: err
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://localhost/__ipc__/fail_cmd", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(body), "ERR_NOT_FOUND") {
		t.Fatalf("fail_cmd mismatch: status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://localhost/__ipc__/panic_cmd", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(body), ipc.ErrCodeHandlerPanic) {
		t.Fatalf("panic_cmd mismatch: status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}

	// 6. IPCPolicy denied command
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://localhost/__ipc__/secret_cmd", nil, nil)
	if !handled || hdrs[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(body), ipc.ErrCodePermissionDenied) {
		t.Fatalf("secret_cmd expected ERR_PERMISSION_DENIED, got status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}

	// 7. Native window label cannot be spoofed by ?w=other
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodGet, "gouri://localhost/__ipc__/whoami?w=spoofed", nil, nil)
	if !handled || hdrs[ipc.HeaderIPCStatus] != "ok" {
		t.Fatalf("whoami failed: %q", string(body))
	}
	var who map[string]string
	if err := json.Unmarshal(body, &who); err != nil || who["window"] != "main" || who["native"] != "main" {
		t.Fatalf("whoami window label spoofed: %+v", who)
	}

	// 8. Untrusted remote origin rejected even if ?w=main
	remoteCtx := ipc.WithNativeWindowLabel(context.Background(), "main")
	status, hdrs, body, handled = router.ServeDirectHTTP(remoteCtx, http.MethodGet, "gouri://__ipc__/whoami?w=main", map[string]string{
		"Origin": "https://untrusted.example",
	}, nil)
	if !handled || hdrs[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(body), ipc.ErrCodePermissionDenied) {
		t.Fatalf("remote origin expected ERR_PERMISSION_DENIED, got status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}

	// 9. OPTIONS preflight returns 204 with CORS headers
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodOptions, "gouri://__ipc__/echo_raw", nil, nil)
	if !handled || status != http.StatusNoContent || len(body) != 0 || hdrs["Access-Control-Allow-Origin"] != "*" {
		t.Fatalf("OPTIONS mismatch: status=%d hdrs=%+v len=%d", status, hdrs, len(body))
	}

	// 10. HEAD omits response body while keeping Content-Length
	status, hdrs, body, handled = router.ServeDirectHTTP(baseCtx, http.MethodHead, "gouri://localhost/__ipc__/echo_raw", nil, nil)
	if !handled || status != http.StatusOK || len(body) != 0 || hdrs["Content-Length"] != fmt.Sprintf("%d", len(rawPayload)) {
		t.Fatalf("HEAD mismatch: status=%d hdrs=%+v len=%d", status, hdrs, len(body))
	}
}

func TestRawIPCHandlerDirect(t *testing.T) {
	rawHandler := ipc.NewDirectIPCHandlerFromRaw(func(ctx context.Context, cmd string, args json.RawMessage) ipc.RawIPCResponse {
		switch cmd {
		case "status":
			return ipc.RawIPCResponse{OK: true, Data: []byte(`{"state":"ready","ticks":120}`)}
		case "bytes":
			return ipc.RawIPCResponse{OK: true, IsBinary: true, ContentType: "application/octet-stream", Data: []byte{9, 8, 7}}
		case "boom":
			panic("raw panic")
		default:
			return ipc.RawIPCResponse{OK: false, Error: "ERR_UNKNOWN_COMMAND: " + cmd}
		}
	})

	status, hdrs, body, handled := ipc.ServeDirectIPCHTTP(context.Background(), rawHandler, http.MethodGet, "gouri://__ipc__/status", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCStatus] != "ok" || string(body) != `{"state":"ready","ticks":120}` {
		t.Fatalf("raw status mismatch: status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}

	status, hdrs, body, handled = ipc.ServeDirectIPCHTTP(context.Background(), rawHandler, http.MethodGet, "gouri://__ipc__/bytes", nil, nil)
	if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCBinary] != "1" || !bytes.Equal(body, []byte{9, 8, 7}) {
		t.Fatalf("raw bytes mismatch: status=%d hdrs=%+v body=%x", status, hdrs, body)
	}

	status, hdrs, body, handled = ipc.ServeDirectIPCHTTP(context.Background(), rawHandler, http.MethodGet, "gouri://__ipc__/boom", nil, nil)
	if !handled || hdrs[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(body), ipc.ErrCodeHandlerPanic) {
		t.Fatalf("raw panic mismatch: status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}

	status, hdrs, body, handled = ipc.ServeDirectIPCHTTP(context.Background(), rawHandler, http.MethodGet, "gouri://__ipc__/nope", nil, nil)
	if !handled || hdrs[ipc.HeaderIPCStatus] != "err" || !strings.Contains(string(body), "ERR_UNKNOWN_COMMAND") {
		t.Fatalf("raw error mismatch: status=%d hdrs=%+v body=%q", status, hdrs, string(body))
	}
}

func TestFormatResolveJSContextDirectCaptureAndLegacyDecode(t *testing.T) {
	store := ipc.NewResponseStore()
	largeRaw := makeLargeJSONPayload(32 * 1024)

	// 1. Direct capture intercepts FormatResolveJSContext with 0 ResponseStore entries and empty evalJS.
	ctx := ipc.WithResponseStore(context.Background(), store)
	ctx, capture := ipc.WithDirectResponseCapture(ctx)
	js, err := ipc.FormatResolveJSContext(ctx, core.NewInvokeResponse("req_1", largeRaw))
	if err != nil {
		t.Fatalf("FormatResolveJSContext error: %v", err)
	}
	if js != "" {
		t.Fatalf("expected empty evalJS when captured directly, got len=%d", len(js))
	}
	if store.Len() != 0 {
		t.Fatalf("expected ResponseStore to remain unused on direct capture, got len=%d", store.Len())
	}
	entry, ok := capture()
	if !ok || !entry.OK || !bytes.Equal(entry.Data, largeRaw) {
		t.Fatalf("captured entry mismatch: ok=%v len=%d want=%d", ok, len(entry.Data), len(largeRaw))
	}

	// 2. DecodeEvalJSResponse unwraps legacy FormatResolveJS output.
	legacyJS, err := ipc.FormatResolveJS(core.NewInvokeResponse("req_2", map[string]int{"x": 7}))
	if err != nil {
		t.Fatal(err)
	}
	decEntry, ok := ipc.DecodeEvalJSResponse(legacyJS, store)
	if !ok || !decEntry.IsEnvelope || !strings.Contains(string(decEntry.Data), `"x":7`) {
		t.Fatalf("DecodeEvalJSResponse(legacy) mismatch: ok=%v entry=%+v", ok, decEntry)
	}

	// 3. DecodeEvalJSResponse consumes __gouri_ipc_fetch trigger from ResponseStore.
	trigJS, err := ipc.FormatResolveJSWithStore(core.NewInvokeResponse("req_3", ipc.NewRawBinary([]byte{4, 5, 6}, "")), store)
	if err != nil {
		t.Fatal(err)
	}
	trigEntry, ok := ipc.DecodeEvalJSResponse(trigJS, store)
	if !ok || !trigEntry.IsBinary || !bytes.Equal(trigEntry.Data, []byte{4, 5, 6}) {
		t.Fatalf("DecodeEvalJSResponse(fetch trigger) mismatch: ok=%v entry=%+v", ok, trigEntry)
	}
	if store.Len() != 0 {
		t.Fatalf("expected ResponseStore drained after DecodeEvalJSResponse, got %d", store.Len())
	}
}

func TestDirectIPCConcurrent(t *testing.T) {
	router := ipc.NewRouter()
	router.Bind("double", func(ctx context.Context, args json.RawMessage) (any, error) {
		var n int
		if err := json.Unmarshal(args, &n); err != nil {
			return nil, err
		}
		return n * 2, nil
	})

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 64; i++ {
				val := worker*100 + i
				u := fmt.Sprintf("gouri://localhost/__ipc__/double?id=w%d_%d&w=main&a=%d", worker, i, val)
				status, hdrs, body, handled := router.ServeDirectHTTP(context.Background(), http.MethodGet, u, nil, nil)
				if !handled || status != http.StatusOK || hdrs[ipc.HeaderIPCStatus] != "ok" {
					t.Errorf("concurrent direct IPC failed: status=%d hdrs=%+v", status, hdrs)
					return
				}
				var got int
				if err := json.Unmarshal(body, &got); err != nil || got != val*2 {
					t.Errorf("got %d (%q), want %d", got, string(body), val*2)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestDirectIPCEndToEndNode(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found in PATH")
	}

	runner := `
import assert from "node:assert/strict";
import vm from "node:vm";

const posted = [];
const fetched = [];

const windowObj = {
  location: { protocol: "gouri:", host: "localhost", hostname: "localhost", origin: "gouri://localhost" },
  webkit: {
    messageHandlers: {
      gouri: {
        postMessage(msg) {
          posted.push(JSON.parse(msg));
        },
      },
    },
  },
  async fetch(url, init) {
    fetched.push({ url, init });
    if (url.includes("/__ipc__/net_fail")) {
      throw new Error("simulated network error");
    }
    if (url.includes("/__ipc__/no_header_404")) {
      return { ok: false, status: 404, headers: new Headers() };
    }
    if (url.includes("/__ipc__/get_status")) {
      const u = new URL(url);
      const args = u.searchParams.get("a");
      return {
        ok: true,
        status: 200,
        headers: new Headers({
          "Content-Type": "application/json; charset=utf-8",
          "X-Gouri-IPC-Status": "ok",
        }),
        async json() { return { origin: u.origin, args: args ? JSON.parse(args) : null, w: u.searchParams.get("w"), id: u.searchParams.get("id") }; },
      };
    }
    if (url.includes("/__ipc__/get_bin")) {
      return {
        ok: true,
        status: 200,
        headers: new Headers({
          "Content-Type": "application/octet-stream",
          "X-Gouri-IPC-Status": "ok",
          "X-Gouri-IPC-Binary": "1",
        }),
        async arrayBuffer() { return new Uint8Array([42, 43, 44]).buffer; },
      };
    }
    if (url.includes("/__ipc__/denied_cmd")) {
      return {
        ok: true,
        status: 200,
        headers: new Headers({
          "Content-Type": "text/plain; charset=utf-8",
          "X-Gouri-IPC-Status": "err",
        }),
        async text() { return "ERR_PERMISSION_DENIED: blocked"; },
      };
    }
    return { ok: false, status: 404, headers: new Headers() };
  },
};

globalThis.window = windowObj;
vm.runInThisContext(process.env.BRIDGE_SCRIPT);

// 1. Same-origin gouri://localhost single-hop GET with zero custom headers.
const r1 = await window.__GOURI_INTERNALS__.invoke("get_status", { page: 1 });
assert.equal(posted.length, 0);
assert.equal(fetched.length, 1);
assert.equal(fetched[0].init, undefined, "simple GET must not pass fetch init options");
assert.ok(fetched[0].url.startsWith("gouri://localhost/__ipc__/get_status?"));
assert.deepEqual(r1.args, { page: 1 });
assert.equal(r1.w, "main");
assert.ok(r1.id.startsWith("req_"));

// 2. Windows virtual host http://gouri.localhost -> http://gouri.localhost/__ipc__/...
window.location = { protocol: "http:", host: "gouri.localhost", hostname: "gouri.localhost", origin: "http://gouri.localhost" };
const r2 = await window.__GOURI_INTERNALS__.invoke("get_bin");
assert.equal(posted.length, 0);
assert.ok(fetched[1].url.startsWith("http://gouri.localhost/__ipc__/get_bin?"));
assert.ok(r2 instanceof ArrayBuffer);
assert.deepEqual([...new Uint8Array(r2)], [42, 43, 44]);

// 3. Vite dev server http://localhost:5173 -> gouri://__ipc__/... with zero custom headers (zero OPTIONS preflight).
window.location = { protocol: "http:", host: "localhost:5173", hostname: "localhost", origin: "http://localhost:5173" };
const r3 = await window.__GOURI_INTERNALS__.invoke("get_status", { dev: true });
assert.equal(posted.length, 0);
assert.equal(fetched[2].init, undefined);
assert.ok(fetched[2].url.startsWith("gouri://__ipc__/get_status?"));
assert.deepEqual(r3.args, { dev: true });

// 4. Error response rejects without falling back to postMessage.
await assert.rejects(window.__GOURI_INTERNALS__.invoke("denied_cmd"), /ERR_PERMISSION_DENIED: blocked/);
assert.equal(posted.length, 0);

// 5. Large args (> 4 KiB) automatically fall back to postMessage.
const bigStr = "x".repeat(5000);
const pBig = window.__GOURI_INTERNALS__.invoke("large_args", { blob: bigStr });
assert.equal(posted.length, 1);
assert.equal(posted[0].cmd, "large_args");
window.__GOURI_INTERNALS__.resolve({ id: posted[0].id, ok: true, data: "posted_ok" });
assert.equal(await pBig, "posted_ok");

// 6. Main-thread drag command stays on postMessage.
const pDrag = window.__GOURI_INTERNALS__.invoke("plugin:window|start_dragging");
assert.equal(posted.length, 2);
assert.equal(posted[1].cmd, "plugin:window|start_dragging");
window.__GOURI_INTERNALS__.resolve({ id: posted[1].id, ok: true, data: null });
assert.equal(await pDrag, null);

// 7. options.headers and options.signal fall back to postMessage.
const pHdr = window.__GOURI_INTERNALS__.invoke("with_hdr", { a: 1 }, { headers: { "x-custom": "yes" } });
assert.equal(posted.length, 3);
assert.equal(posted[2].headers["x-custom"], "yes");
window.__GOURI_INTERNALS__.resolve({ id: posted[2].id, ok: true, data: 1 });
assert.equal(await pHdr, 1);

const ac = new AbortController();
const pSig = window.__GOURI_INTERNALS__.invoke("with_sig", { a: 2 }, { signal: ac.signal });
assert.equal(posted.length, 4);
window.__GOURI_INTERNALS__.resolve({ id: posted[3].id, ok: true, data: 2 });
assert.equal(await pSig, 2);

// 8. Network error and non-IPC 404 seamlessly fall back to postMessage.
const pNet = window.__GOURI_INTERNALS__.invoke("net_fail", { k: 1 });
await new Promise((r) => setTimeout(r, 10));
assert.equal(posted.length, 5);
assert.equal(posted[4].cmd, "net_fail");
window.__GOURI_INTERNALS__.resolve({ id: posted[4].id, ok: true, data: "recovered_net" });
assert.equal(await pNet, "recovered_net");

const p404 = window.__GOURI_INTERNALS__.invoke("no_header_404", { k: 2 });
await new Promise((r) => setTimeout(r, 10));
assert.equal(posted.length, 6);
assert.equal(posted[5].cmd, "no_header_404");
window.__GOURI_INTERNALS__.resolve({ id: posted[5].id, ok: true, data: "recovered_404" });
assert.equal(await p404, "recovered_404");

// 9. Opaque origins (about:blank, data:) stay on postMessage.
window.location = { protocol: "about:", host: "", hostname: "", origin: "null" };
const pOpaque = window.__GOURI_INTERNALS__.invoke("opaque_cmd");
assert.equal(posted.length, 7);
window.__GOURI_INTERNALS__.resolve({ id: posted[6].id, ok: true, data: "opaque_ok" });
assert.equal(await pOpaque, "opaque_ok");
`
	cmd := exec.Command(nodeBin, "--input-type=module", "-e", runner)
	cmd.Env = append(cmd.Environ(), "BRIDGE_SCRIPT="+ipc.BridgeScript())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Node direct IPC end-to-end test failed: %v\n%s", err, string(out))
	}
}

func BenchmarkDirectSchemeIPC_1MiB(b *testing.B) {
	const payloadSize = 1 << 20 // 1 MiB
	raw1MiB := makeLargeJSONPayload(payloadSize)
	bin1MiB := bytes.Repeat([]byte{0x42}, payloadSize)

	router := ipc.NewRouter()
	router.Bind("get_raw", func(_ context.Context, _ json.RawMessage) (any, error) {
		return raw1MiB, nil
	})
	router.Bind("get_bin", func(_ context.Context, _ json.RawMessage) (any, error) {
		return ipc.NewRawBinary(bin1MiB, "application/octet-stream"), nil
	})

	rawBridge := ipc.NewDirectIPCHandlerFromRaw(func(_ context.Context, cmd string, _ json.RawMessage) ipc.RawIPCResponse {
		if cmd == "get_bin" {
			return ipc.RawIPCResponse{OK: true, IsBinary: true, ContentType: "application/octet-stream", Data: bin1MiB}
		}
		return ipc.RawIPCResponse{OK: true, Data: raw1MiB}
	})

	ctx := ipc.WithNativeWindowLabel(context.Background(), "main")
	ctx = ipc.WithOrigin(ctx, "gouri://localhost")
	ctx = ipc.WithPageURL(ctx, "gouri://localhost/")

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

	b.Run("TwoHopResponseStore_RawMessage_1MiB", func(b *testing.B) {
		store := ipc.NewResponseStore()
		resp := core.NewInvokeResponse("req_1", raw1MiB)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			js, err := ipc.FormatResolveJSWithStore(resp, store)
			if err != nil || len(js) == 0 {
				b.Fatal(err)
			}
			parts := strings.Split(js, `"`)
			_, _, body, ok := store.ServeHTTPResponse(http.MethodGet, "gouri://__ipc_res__/"+parts[3])
			if !ok || len(body) == 0 {
				b.Fatal("ServeHTTPResponse failed")
			}
		}
	})

	b.Run("SingleHopDirect_RawMessage_1MiB", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			status, _, body, handled := router.ServeDirectHTTP(ctx, http.MethodGet, "gouri://localhost/__ipc__/get_raw?id=gouri_1&w=main", nil, nil)
			if !handled || status != http.StatusOK || len(body) == 0 {
				b.Fatalf("ServeDirectHTTP failed: status=%d handled=%v", status, handled)
			}
		}
	})

	b.Run("SingleHopDirect_RawBinary_1MiB", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			status, _, body, handled := router.ServeDirectHTTP(ctx, http.MethodGet, "gouri://localhost/__ipc__/get_bin?id=gouri_1&w=main", nil, nil)
			if !handled || status != http.StatusOK || len(body) != payloadSize {
				b.Fatalf("ServeDirectHTTP binary failed: status=%d len=%d", status, len(body))
			}
		}
	})

	b.Run("SingleHopDirect_WithRouterCapture_1MiB", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			cCtx, capture := ipc.WithDirectResponseCapture(ctx)
			rawReq := ipc.BuildRawRequestEnvelope("gouri_1", "get_raw", nil, "main")
			resp := router.HandleRaw(cCtx, rawReq)
			if _, err := ipc.FormatResolveJSContext(cCtx, resp); err != nil {
				b.Fatal(err)
			}
			entry, ok := capture()
			if !ok || len(entry.Data) == 0 {
				b.Fatal("capture failed")
			}
			status, _, body := ipc.FormatDirectIPCResponse(http.MethodGet, entry)
			if status != http.StatusOK || len(body) == 0 {
				b.Fatal("format failed")
			}
		}
	})

	b.Run("SingleHopDirect_RawIPCHandler_1MiB", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			status, _, body, handled := ipc.ServeDirectIPCHTTP(ctx, rawBridge, http.MethodGet, "gouri://localhost/__ipc__/get_raw?id=gouri_1&w=main", nil, nil)
			if !handled || status != http.StatusOK || len(body) == 0 {
				b.Fatalf("ServeDirectIPCHTTP raw failed: status=%d", status)
			}
		}
	})
}
