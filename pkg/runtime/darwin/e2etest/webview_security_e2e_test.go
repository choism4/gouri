//go:build darwin && !ios

package e2etest

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

func TestE2EWebViewSecurityAndCapabilities(t *testing.T) {
	runE2EChildTest(t, "webview_security", `"e2e_webview_security_verified"`)
}

type securitySchemeHandler struct {
	mu           sync.Mutex
	mainHTML     []byte
	secretCalled int
	isolatedCh   chan string
	secondaryCh  chan string
}

func (h *securitySchemeHandler) StartURLSchemeTask(task darwin.SchemeTask) {
	switch task.URL() {
	case "gouri://localhost/", "gouri://localhost/index.html":
		_ = task.Respond(200, map[string]string{
			"Content-Type": "text/html; charset=utf-8",
		}, h.mainHTML)
	case "gouri://localhost/download.txt":
		_ = task.Respond(200, map[string]string{
			"Content-Type":        "application/octet-stream",
			"Content-Disposition": `attachment; filename="report.txt"`,
		}, []byte("GOURI_DOWNLOAD_OK_V040"))
	case "gouri://localhost/cancel.bin":
		_ = task.Respond(200, map[string]string{
			"Content-Type":        "application/octet-stream",
			"Content-Disposition": `attachment; filename="cancel.bin"`,
		}, []byte("SHOULD_NOT_BE_SAVED"))
	default:
		_ = task.Respond(404, map[string]string{
			"Content-Type": "text/plain; charset=utf-8",
		}, []byte("not found"))
	}
}

func (h *securitySchemeHandler) StopURLSchemeTask(darwin.SchemeTask) {}

func runE2EWebViewSecurityChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	tmpDir, err := os.MkdirTemp("", "gouri-v040-e2e-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "mkdtemp error: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmpDir)

	dlDestPath := filepath.Join(tmpDir, "saved-report.txt")
	cancelDestPath := filepath.Join(tmpDir, "cancelled.bin")

	handler := &securitySchemeHandler{
		isolatedCh:  make(chan string, 2),
		secondaryCh: make(chan string, 2),
	}

	var secondarySecretCalls int
	var mu sync.Mutex
	var navBlocked []core.NavigationRequest
	var navNewWin []core.NavigationRequest
	var loadEvents []core.PageLoadEvent
	var dlEvents []core.DownloadEvent
	dlDoneCh := make(chan core.DownloadEvent, 4)
	dlCancelReqCh := make(chan core.DownloadEvent, 4)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/isolated.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(invokekey.Script(`<!doctype html><html><body><script>
// The object of the engine is there, as in Tauri, but nothing that the page sends to it does anything.
const handler = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.ipc;
for (const cmd of ["ping", "secretCmd"]) {
  if (handler) handler.postMessage(JSON.stringify({ cmd, callback: 1, error: 2, payload: {}, options: {}, __TAURI_INVOKE_KEY__: "__GOURI_INVOKE_KEY_VALUE__" }));
}
const report = {
  hasTauri: typeof window.__TAURI_INTERNALS__ !== "undefined",
  hasGouri: typeof window.__GOURI_INTERNALS__ !== "undefined",
  rawPosted: Boolean(handler)
};
setTimeout(function() { fetch("/isolated-report?ok=" + encodeURIComponent(JSON.stringify(report))); }, 150);
</script></body></html>`)))
		case "/isolated-report":
			select {
			case handler.isolatedCh <- r.URL.Query().Get("ok"):
			default:
			}
			w.WriteHeader(204)
		case "/secondary.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(invokekey.Script(`<!doctype html><html><body><script>
const hasTauri = typeof window.__TAURI_INTERNALS__ !== "undefined";
const hasGouri = typeof window.__GOURI_INTERNALS__ !== "undefined";
let rawPosted = false;
if (window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.ipc) {
  for (const cmd of ["ping", "secretCmd"]) {
    window.webkit.messageHandlers.ipc.postMessage(JSON.stringify({ cmd, callback: 1, error: 2, payload: {}, options: {}, __TAURI_INVOKE_KEY__: "__GOURI_INVOKE_KEY_VALUE__" }));
  }
  rawPosted = true;
}
setTimeout(function() {
  fetch("/secondary-report?ok=" + encodeURIComponent(JSON.stringify({
    hasTauri: hasTauri,
    hasGouri: hasGouri,
    rawPosted: rawPosted
  })));
}, 150);
</script></body></html>`)))
		case "/download.txt":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="report.txt"`)
			_, _ = w.Write([]byte("GOURI_DOWNLOAD_OK_V040"))
		case "/cancel.bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="cancel.bin"`)
			_, _ = w.Write([]byte("SHOULD_NOT_BE_SAVED"))
		case "/secondary-report":
			select {
			case handler.secondaryCh <- r.URL.Query().Get("ok"):
			default:
			}
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	mainHTML := `<!doctype html>
<html>
<head><meta charset="utf-8"><title>WebView Security E2E</title></head>
<body>
<a id="dlLink" href="` + srv.URL + `/download.txt" download="report.txt">dl</a>
<a id="cancelLink" href="` + srv.URL + `/cancel.bin" download="cancel.bin">cancel</a>
<script>
(async function() {
  const G = window.__GOURI_INTERNALS__;
  async function report(ok, reason) {
    try { await G.invoke("reportSecurity", { ok: !!ok, reason: reason || "" }); } catch (_) {}
  }
  try {
    if (!G || !window.__TAURI_INTERNALS__) {
      throw new Error("missing Gouri internals on main window");
    }
    if (navigator.userAgent !== "GouriWebViewTest/0.4.0 CustomAgent") {
      throw new Error("unexpected navigator.userAgent: " + navigator.userAgent);
    }

    const pingRes = await G.invoke("ping", { msg: "hello" });
    if (!pingRes || pingRes.pong !== "hello") {
      throw new Error("unexpected ping result: " + JSON.stringify(pingRes));
    }

    // Disallowed command must fail with ERR_PERMISSION_DENIED
    let blockedErr = "";
    try {
      await G.invoke("secretCmd", {});
    } catch (e) {
      blockedErr = e && e.message ? e.message : String(e);
    }
    if (!blockedErr.includes("ERR_PERMISSION_DENIED")) {
      throw new Error("expected ERR_PERMISSION_DENIED for secretCmd, got: " + blockedErr);
    }

    // Trigger blocked main navigation + blocked window.open popup
    window.location.href = "https://blocked.example.com/auth";
    await new Promise((r) => setTimeout(r, 80));
    window.open("https://popup.example.com/oauth", "_blank");
    await new Promise((r) => setTimeout(r, 80));

    // Confirm we are still on gouri://localhost/
    if (!window.location.href.startsWith("gouri://localhost/")) {
      throw new Error("blocked navigation leaked to " + window.location.href);
    }

    // Trigger allowed download first and wait deterministically for DownloadFinished
    // before triggering the canceled download (avoids main-frame load races on slow CI runners).
    document.getElementById("dlLink").click();
    await G.invoke("waitAllowedDownload", {});
    document.getElementById("cancelLink").click();
    await G.invoke("waitCanceledDownload", {});

    await report(true, "main checks done");
  } catch (err) {
    await report(false, (err && err.message ? err.message : String(err)));
  }
})();
</script>
</body>
</html>`
	handler.mainHTML = []byte(mainHTML)

	policy := &ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				ID:              "main-cap",
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://localhost"},
				AllowedCommands: []string{"ping", "waitAllowedDownload", "waitCanceledDownload", "reportSecurity"},
				DeniedCommands:  []string{"secretCmd"},
			},
			{
				ID:              "secondary-cap",
				Windows:         []string{"secondary"},
				AllowedOrigins:  []string{"https://trusted.example.com"},
				AllowedCommands: []string{"ping"},
			},
		},
	}

	router := ipc.NewRouter()
	router.SetPolicy(policy)
	router.Bind("ping", func(ctx context.Context, args json.RawMessage) (any, error) {
		win := ipc.NativeWindowLabelFromContext(ctx)
		if win == "secondary" {
			mu.Lock()
			secondarySecretCalls++
			mu.Unlock()
		}
		var in struct {
			Msg string `json:"msg"`
		}
		_ = json.Unmarshal(args, &in)
		return map[string]any{"pong": in.Msg, "win": win}, nil
	})
	router.Bind("secretCmd", func(ctx context.Context, _ json.RawMessage) (any, error) {
		handler.mu.Lock()
		handler.secretCalled++
		handler.mu.Unlock()
		return "top-secret", nil
	})

	mainDoneCh := make(chan struct {
		ok     bool
		reason string
	}, 1)
	router.Bind("waitAllowedDownload", func(ctx context.Context, _ json.RawMessage) (any, error) {
		select {
		case ev := <-dlDoneCh:
			return ev, nil
		case <-time.After(10 * time.Second):
			mu.Lock()
			defer mu.Unlock()
			return nil, fmt.Errorf("timed out waiting for allowed download finished, there are %+v", dlEvents)
		}
	})
	router.Bind("waitCanceledDownload", func(ctx context.Context, _ json.RawMessage) (any, error) {
		select {
		case ev := <-dlCancelReqCh:
			return ev, nil
		case <-time.After(10 * time.Second):
			mu.Lock()
			defer mu.Unlock()
			return nil, fmt.Errorf("timed out waiting for canceled download request, there are %+v", dlEvents)
		}
	})
	router.Bind("reportSecurity", func(ctx context.Context, args json.RawMessage) (any, error) {
		var in struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(args, &in)
		select {
		case mainDoneCh <- struct {
			ok     bool
			reason string
		}{ok: in.OK, reason: in.Reason}:
		default:
		}
		return true, nil
	})

	var app *darwin.App
	app, err = darwin.NewApp(
		darwin.WithLogger(logger),
		darwin.WithSmokeTest(30*time.Second),
		darwin.WithSchemeHandler("gouri", handler),
		darwin.WithUserAgent("GouriWebViewTest/0.4.0 CustomAgent"),
		darwin.WithIPCPolicy(policy),
		darwin.WithOnNavigation(func(req core.NavigationRequest) bool {
			if strings.Contains(req.URL, "blocked.example.com") {
				mu.Lock()
				navBlocked = append(navBlocked, req)
				mu.Unlock()
				return false
			}
			if strings.Contains(req.URL, "popup.example.com") {
				mu.Lock()
				navNewWin = append(navNewWin, req)
				mu.Unlock()
				return false
			}
			return true
		}),
		darwin.WithOnPageLoad(func(ev core.PageLoadEvent) {
			mu.Lock()
			loadEvents = append(loadEvents, ev)
			mu.Unlock()
		}),
		darwin.WithOnDownload(func(ev core.DownloadEvent) core.DownloadDecision {
			mu.Lock()
			dlEvents = append(dlEvents, ev)
			mu.Unlock()
			if ev.Kind == core.DownloadFinished {
				dlDoneCh <- ev
				return core.DownloadDecision{}
			}
			if strings.Contains(ev.URL, "cancel.bin") || ev.SuggestedFilename == "cancel.bin" {
				select {
				case dlCancelReqCh <- ev:
				default:
				}
				return core.DownloadDecision{Cancel: true, DestinationPath: cancelDestPath}
			}
			return core.DownloadDecision{DestinationPath: dlDestPath}
		}),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			return ipc.FormatResolveJS(router.HandleRaw(ctx, raw))
		}),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewApp error: %v\n", err)
		return 1
	}

	visFalse := false
	cfg := core.Config{
		ProductName: "GouriWebViewSecurityE2E",
		Identifier:  "io.github.choism4.gouri.e2e.security",
		Version:     "0.4.0",
		Assets:      emptyReadDirFS{},
		App: core.AppConfig{
			Windows: []core.WindowOptions{
				{
					Label:   "main",
					Title:   "Security E2E",
					Width:   640,
					Height:  480,
					Visible: &visFalse,
				},
			},
		},
	}
	if err := app.Configure(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Configure error: %v\n", err)
		return 1
	}

	verifyErrCh := make(chan error, 1)
	go func() {
		defer app.Quit()

		mainRes := <-mainDoneCh
		if !mainRes.ok {
			verifyErrCh <- fmt.Errorf("main JS check failed: %s", mainRes.reason)
			return
		}

		// Spawn isolated window (DisableIPC: true) loading local HTTP page.
		isoWin, err := app.NewWindow(core.WindowOptions{
			Label:      "isolated",
			Title:      "Isolated",
			Width:      400,
			Height:     300,
			Visible:    &visFalse,
			DisableIPC: true,
			URL:        srv.URL + "/isolated.html",
		})
		if err != nil {
			verifyErrCh <- fmt.Errorf("NewWindow(isolated) failed: %w", err)
			return
		}
		defer isoWin.Close()

		var isoReport string
		select {
		case isoReport = <-handler.isolatedCh:
		case <-time.After(10 * time.Second):
			verifyErrCh <- fmt.Errorf("timed out waiting for isolated window probe")
			return
		}
		var isoParsed struct {
			HasTauri  bool `json:"hasTauri"`
			HasGouri  bool `json:"hasGouri"`
			RawPosted bool `json:"rawPosted"`
		}
		if err := json.Unmarshal([]byte(isoReport), &isoParsed); err != nil {
			verifyErrCh <- fmt.Errorf("unmarshal isolated report %q: %w", isoReport, err)
			return
		}
		if isoParsed.HasTauri || isoParsed.HasGouri || !isoParsed.RawPosted {
			verifyErrCh <- fmt.Errorf("isolated window has a bridge, or sent nothing to test: %+v", isoParsed)
			return
		}

		// Spawn secondary window allowed ONLY for https://trusted.example.com,
		// but loaded from srv.URL (http://127.0.0.1:<port>) -> must fail both Layer 1 and Layer 2.
		secWin, err := app.NewWindow(core.WindowOptions{
			Label:   "secondary",
			Title:   "Secondary",
			Width:   400,
			Height:  300,
			Visible: &visFalse,
			URL:     srv.URL + "/secondary.html",
		})
		if err != nil {
			verifyErrCh <- fmt.Errorf("NewWindow(secondary) failed: %w", err)
			return
		}
		defer secWin.Close()

		var secReport string
		select {
		case secReport = <-handler.secondaryCh:
		case <-time.After(10 * time.Second):
			verifyErrCh <- fmt.Errorf("timed out waiting for secondary window probe")
			return
		}
		var secParsed struct {
			HasTauri  bool `json:"hasTauri"`
			HasGouri  bool `json:"hasGouri"`
			RawPosted bool `json:"rawPosted"`
		}
		if err := json.Unmarshal([]byte(secReport), &secParsed); err != nil {
			verifyErrCh <- fmt.Errorf("unmarshal secondary report %q: %w", secReport, err)
			return
		}
		if secParsed.HasTauri || secParsed.HasGouri {
			verifyErrCh <- fmt.Errorf("secondary wrong-origin window leaked Layer 1 bridge: %+v", secParsed)
			return
		}
		if !secParsed.RawPosted {
			verifyErrCh <- fmt.Errorf("secondary expected raw webkit messageHandler present to verify Layer 2 defense")
			return
		}

		// Assert all host callbacks & isolation counters.
		mu.Lock()
		gotBlocked := append([]core.NavigationRequest(nil), navBlocked...)
		gotNewWin := append([]core.NavigationRequest(nil), navNewWin...)
		gotLoads := append([]core.PageLoadEvent(nil), loadEvents...)
		gotDLs := append([]core.DownloadEvent(nil), dlEvents...)
		gotSecCalls := secondarySecretCalls
		mu.Unlock()

		handler.mu.Lock()
		gotSecretCalls := handler.secretCalled
		handler.mu.Unlock()

		if gotSecretCalls != 0 {
			verifyErrCh <- fmt.Errorf("secretCmd handler invoked %d times, want 0", gotSecretCalls)
			return
		}
		if gotSecCalls != 0 {
			verifyErrCh <- fmt.Errorf("the isolated or the wrong-origin window invoked ping %d times, want 0", gotSecCalls)
			return
		}
		if len(gotBlocked) == 0 {
			verifyErrCh <- fmt.Errorf("OnNavigation never received blocked URL request")
			return
		}
		if len(gotNewWin) == 0 || !gotNewWin[0].IsNewWindow {
			verifyErrCh <- fmt.Errorf("OnNavigation never received IsNewWindow=true popup request: %+v", gotNewWin)
			return
		}

		hasStarted, hasFinished, hasCancelledFail := false, false, false
		for _, le := range gotLoads {
			if le.WindowLabel == "main" && le.Event == core.PageLoadStarted {
				hasStarted = true
			}
			if le.WindowLabel == "main" && le.Event == core.PageLoadFinished {
				hasFinished = true
			}
			if le.Event == core.PageLoadFailed && strings.Contains(le.URL, "blocked.example.com") {
				hasCancelledFail = true
			}
		}
		if !hasStarted || !hasFinished {
			verifyErrCh <- fmt.Errorf("missing PageLoadStarted/PageLoadFinished on main window: %+v", gotLoads)
			return
		}
		if hasCancelledFail {
			verifyErrCh <- fmt.Errorf("policy-cancelled navigation unexpectedly emitted PageLoadFailed: %+v", gotLoads)
			return
		}

		var hasDLReq, hasDLFin bool
		for _, de := range gotDLs {
			if de.Kind == core.DownloadRequested && de.SuggestedFilename == "report.txt" {
				hasDLReq = true
			}
			if de.Kind == core.DownloadFinished && de.Success && de.DestinationPath == dlDestPath {
				hasDLFin = true
			}
		}
		if !hasDLReq || !hasDLFin {
			verifyErrCh <- fmt.Errorf("download lifecycle incomplete (req=%v fin=%v): %+v", hasDLReq, hasDLFin, gotDLs)
			return
		}
		savedBytes, readErr := os.ReadFile(dlDestPath)
		if readErr != nil || string(savedBytes) != "GOURI_DOWNLOAD_OK_V040" {
			verifyErrCh <- fmt.Errorf("downloaded file mismatch: err=%v body=%q", readErr, string(savedBytes))
			return
		}
		if _, statErr := os.Stat(cancelDestPath); !os.IsNotExist(statErr) {
			verifyErrCh <- fmt.Errorf("cancelled download unexpectedly created file at %s", cancelDestPath)
			return
		}

		verifyErrCh <- nil
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "app.Run error: %v\n", err)
		return 1
	}

	if vErr := <-verifyErrCh; vErr != nil {
		fmt.Fprintf(os.Stderr, "verification failed: %v\n", vErr)
		return 1
	}

	logger.Info("e2e_webview_security_verified",
		"ua", "GouriWebViewTest/0.4.0 CustomAgent",
		"downloads", len(dlEvents),
		"loads", len(loadEvents),
	)
	return 0
}

type emptyReadDirFS struct{}

func (emptyReadDirFS) Open(name string) (fs.File, error) {
	return nil, fs.ErrNotExist
}
