package desktopadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func newSecurityTestApp(t *testing.T, pol *ipc.IPCPolicy, s Settings) (*App, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	app := &App{
		opts: Options{
			Settings: s,
			Logger:   slog.New(slog.NewTextHandler(&buf, nil)),
			Policy:   pol,
		},
	}
	return app, &buf
}

func TestAdapterConfigurationWithAnUnusedCapabilityList(t *testing.T) {
	files := fstest.MapFS{
		"main.json": {Data: []byte(`{"identifier":"main","windows":["main"],"permissions":["fs:allow-remove"]}`)},
	}
	unrelated, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sec  core.SecurityConfig
	}{
		{"capabilities", core.SecurityConfig{Capabilities: []json.RawMessage{json.RawMessage(`"main"`)}}},
		{"declaredCommands", core.SecurityConfig{DeclaredCommands: []string{"own_cmd"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := core.Config{App: core.AppConfig{Security: tc.sec}}
			aNoPol, logNoPol := newSecurityTestApp(t, nil, Settings{GOOS: "darwin"})
			if err := aNoPol.Configure(cfg); err != nil || !strings.Contains(logNoPol.String(), "security_config_not_applied") {
				t.Errorf("no policy: err=%v log=%s", err, logNoPol.String())
			}

			aUnrelated, _ := newSecurityTestApp(t, unrelated, Settings{GOOS: "darwin"})
			if err := aUnrelated.Configure(cfg); err == nil {
				t.Error("a policy that ignores app.security was accepted")
			}

			loaded, err := ipc.LoadCapabilities(files, ".", tc.sec)
			if err != nil {
				t.Fatal(err)
			}
			aLoaded, _ := newSecurityTestApp(t, loaded, Settings{GOOS: "darwin"})
			if err := aLoaded.Configure(cfg); err != nil {
				t.Errorf("a policy built from LoadCapabilities was refused: %v", err)
			}

			aAllowAll, _ := newSecurityTestApp(t, ipc.AllowAll(), Settings{GOOS: "darwin"})
			if err := aAllowAll.Configure(cfg); err != nil {
				t.Errorf("AllowAll was refused: %v", err)
			}
		})
	}
}

func TestAdapterCapabilitiesAndDeclaredCommandsConverted(t *testing.T) {
	cfg := core.Config{
		App: core.AppConfig{
			Security: core.SecurityConfig{
				Capabilities: []json.RawMessage{
					json.RawMessage(`"main"`),
					json.RawMessage(`{"identifier":"inline","windows":["main"],"permissions":["core:default"]}`),
				},
				DeclaredCommands: []string{"save_doc"},
			},
		},
	}
	app, err := ConvertConfig(cfg, Settings{GOOS: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(app.Config.App.Security.Capabilities) != 2 {
		t.Fatalf("capabilities count = %d, want 2", len(app.Config.App.Security.Capabilities))
	}
	if app.Config.App.Security.Capabilities[0].Reference != "main" || !app.Config.App.Security.Capabilities[1].IsInlined {
		t.Fatalf("unexpected converted capabilities: %+v", app.Config.App.Security.Capabilities)
	}
	if len(app.DeclaredCommands) != 1 || app.DeclaredCommands[0] != "save_doc" {
		t.Fatalf("declaredCommands = %v, want [save_doc]", app.DeclaredCommands)
	}
	if refused := lateRefusals(app, Application{Config: app.Config, DeclaredCommands: []string{"other"}}, Settings{}); len(refused) != 1 || refused[0] != "app.security" {
		t.Fatalf("lateRefusals(declaredCommands) = %v, want [app.security]", refused)
	}

	bad := core.Config{App: core.AppConfig{Security: core.SecurityConfig{Capabilities: []json.RawMessage{json.RawMessage(`123`)}}}}
	if _, err := ConvertConfig(bad, Settings{GOOS: "darwin"}); err == nil {
		t.Error("invalid capability entry was accepted")
	}
}

func TestAdapterProductionMarkIgnoresDevSignals(t *testing.T) {
	cfg := core.Config{Build: core.BuildConfig{DevURL: "http://192.168.0.10:1420"}}
	devSettings := Settings{GOOS: "darwin", DevMode: true, EnvDev: "1", EnvDevURL: "http://localhost:5173"}

	devApp, err := ConvertConfig(cfg, devSettings)
	if err != nil {
		t.Fatal(err)
	}
	if devApp.DevURL != "http://localhost:5173" {
		t.Fatalf("unmarked build DevURL = %q, want http://localhost:5173", devApp.DevURL)
	}

	defer buildmode.SetProductionForTest(true)()
	prodApp, err := ConvertConfig(cfg, devSettings)
	if err != nil {
		t.Fatal(err)
	}
	if prodApp.DevURL != "" {
		t.Fatalf("production build DevURL = %q, want empty", prodApp.DevURL)
	}
	if (Settings{DevMode: true, EnvDev: "1"}).readsDevURL() {
		t.Error("production build readsDevURL() = true")
	}
	win, err := ConvertWindow(&cfg, core.WindowOptions{}, devSettings)
	if err != nil {
		t.Fatal(err)
	}
	if win.Config.URL.Kind != tauriutils.WebviewUrlCustomProtocol || win.Config.URL.Value != appBaseURL {
		t.Fatalf("production build opened %+v, want %s", win.Config.URL, appBaseURL)
	}
}

func TestAdapterDevelopmentServerAndLocalOrigins(t *testing.T) {
	const devPage = "http://192.168.0.10:1420/"
	const removeCmd = "plugin:fs|remove"
	files := fstest.MapFS{"d.json": {Data: []byte(`{"identifier":"d","windows":["main"],"permissions":["fs:allow-remove"]}`)}}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	authorize := func(t *testing.T, cfg core.Config, s Settings, localOrigins []string, page string) error {
		t.Helper()
		app, err := ConvertConfig(cfg, s)
		if err != nil {
			t.Fatal(err)
		}
		ctx := &tauri.Context{Authority: auth}
		_, err = ConnectIPC(IPCOptions{Policy: pol, LocalOrigins: localOrigins})(nil, ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = ctx.DocumentPolicy.Authorize("main", "main", page, removeCmd)
		return err
	}
	cfg := core.Config{Build: core.BuildConfig{DevURL: "http://192.168.0.10:1420"}}
	release := cfg
	release.App.UseTauriOrigin = true
	release.Build.FrontendDist = "https://example.org/root/"
	if err := authorize(t, release, Settings{}, nil, "https://example.org/root/subdir/index.html"); err != nil {
		t.Errorf("production frontend refused: %v", err)
	}
	if err := authorize(t, release, Settings{}, nil, "https://example.org:8443/root/"); err == nil {
		t.Error("different port should remain remote")
	}
	if err := authorize(t, release, Settings{DevMode: true}, nil, "https://example.org/root/"); err == nil {
		t.Error("production URL should remain remote with the development server active")
	}

	if err := authorize(t, cfg, Settings{GOOS: "darwin"}, nil, devPage); err == nil {
		t.Error("no signal: devUrl was trusted")
	}
	if err := authorize(t, cfg, Settings{GOOS: "darwin", DevMode: true}, nil, devPage); err != nil {
		t.Errorf("WithDevMode: devUrl refused: %v", err)
	}
	if err := authorize(t, cfg, Settings{GOOS: "darwin", DevMode: true}, nil, "http://192.168.0.10:1421/"); err == nil {
		t.Error("WithDevMode, other port: trusted")
	}
	if err := authorize(t, cfg, Settings{GOOS: "darwin", EnvDev: "1"}, nil, devPage); err != nil {
		t.Errorf("EnvDev: devUrl refused: %v", err)
	}
	if err := authorize(t, cfg, Settings{GOOS: "darwin", EnvDevURL: "http://localhost:5173"}, nil, "http://localhost:5173/x"); err != nil {
		t.Errorf("EnvDevURL: refused: %v", err)
	}
	if err := authorize(t, cfg, Settings{GOOS: "darwin", EnvDevURL: "http://localhost:5173"}, nil, devPage); err == nil {
		t.Error("EnvDevURL did not replace devUrl")
	}
	for _, bad := range []string{"http://localhost:3000/", "http://localhost:1@evil.example/", "https://evil.example/", "about:blank"} {
		if err := authorize(t, cfg, Settings{GOOS: "darwin", DevMode: true}, nil, bad); err == nil {
			t.Errorf("untrusted page %q was allowed", bad)
		}
	}

	// WithLocalOrigins accepts exact origin only and rejects wildcards.
	if err := authorize(t, cfg, Settings{GOOS: "darwin"}, []string{"http://127.0.0.1:8080"}, "http://127.0.0.1:8080/ui"); err != nil {
		t.Errorf("WithLocalOrigins refused: %v", err)
	}
	if err := authorize(t, cfg, Settings{GOOS: "darwin"}, []string{"http://127.0.0.1:8080"}, "http://127.0.0.1:8081/ui"); err == nil {
		t.Error("WithLocalOrigins other port was trusted")
	}
	app, _ := ConvertConfig(cfg, Settings{GOOS: "darwin"})
	ctx := &tauri.Context{Authority: auth}
	if _, err := ConnectIPC(IPCOptions{Policy: pol, LocalOrigins: []string{"http://localhost:*"}})(nil, ctx, app); err == nil {
		t.Error("wildcard LocalOrigins was accepted")
	}

	// Production mark ignores all dev signals, while WithLocalOrigins still works.
	defer buildmode.SetProductionForTest(true)()
	prodSettings := Settings{GOOS: "darwin", DevMode: true, EnvDev: "1", EnvDevURL: "http://localhost:5173"}
	if err := authorize(t, cfg, prodSettings, nil, devPage); err == nil {
		t.Error("production: devUrl trusted")
	}
	if err := authorize(t, cfg, prodSettings, nil, "http://localhost:5173/x"); err == nil {
		t.Error("production: EnvDevURL trusted")
	}
	if err := authorize(t, cfg, prodSettings, nil, "gouri://localhost/"); err != nil {
		t.Errorf("production: own origin refused: %v", err)
	}
	if err := authorize(t, cfg, prodSettings, []string{"http://127.0.0.1:8080"}, "http://127.0.0.1:8080/ui"); err != nil {
		t.Errorf("production: WithLocalOrigins refused: %v", err)
	}
}

func TestAdapterSchemeContextAndEvents(t *testing.T) {
	files := fstest.MapFS{
		"d.json": {Data: []byte(`{"identifier":"d","windows":["main"],"permissions":["fs:allow-remove"]}`)},
	}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	app, logBuf := newSecurityTestApp(t, pol, Settings{GOOS: "darwin"})
	app.opts.LocalOrigins = []string{"http://127.0.0.1:8080"}
	slot := new(policySlot)
	slot.current.Store(&documentPolicy{
		IPCOptions: IPCOptions{Policy: pol, LocalOrigins: app.opts.LocalOrigins},
		goos:       "darwin",
	})
	slot.owner.Store(app)

	reqWithSender := func(s rt.CommittedSender) http.Request[[]byte] {
		r, err := http.BuildRequest(http.NewRequestBuilder().URI("gouri://localhost/data").Extension(s), []byte(nil))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// LocalOrigins and policy are attached by the adapter without caller RequestContext.
	ctx, err := app.schemeRequestContext(nil, "main", http.NewRequest([]byte(nil)), slot)
	if err != nil {
		t.Fatal(err)
	}
	if !ipc.IsAppOrigin(ctx, "http://127.0.0.1:8080") || ipc.IsAppOrigin(ctx, "http://127.0.0.1:8081") {
		t.Error("adapter scheme context did not carry LocalOrigins")
	}

	// CommittedSender drives page identity; mismatched view label fails closed.
	foreignReq := reqWithSender(rt.CommittedSender{Label: "main", URL: "https://evil.example/", MainFrame: true})
	foreignCtx, err := app.schemeRequestContext(nil, "main", foreignReq, slot)
	if err != nil {
		t.Fatal(err)
	}
	if ipc.CheckAppResource(foreignCtx, nil) == nil {
		t.Error("foreign CommittedSender was allowed to read app resource")
	}

	mismatchReq := reqWithSender(rt.CommittedSender{Label: "other", URL: "gouri://localhost/", MainFrame: true})
	mismatchCtx, err := app.schemeRequestContext(nil, "main", mismatchReq, slot)
	if err != nil {
		t.Fatal(err)
	}
	if ipc.CheckAppResource(mismatchCtx, nil) == nil {
		t.Error("mismatched CommittedSender label was allowed to read app resource")
	}

	// Subframe with foreign origin header is refused even on an own top-level page.
	subReq := reqWithSender(rt.CommittedSender{Label: "main", URL: "https://evil.example/frame", MainFrame: false})
	subCtx, err := app.schemeRequestContext(nil, "main", subReq, slot)
	if err != nil {
		t.Fatal(err)
	}
	if ipc.CheckAppResource(subCtx, nil) == nil {
		t.Error("foreign subframe was allowed to read app resource")
	}

	// Tracked shown page gates both content and events.
	guard := app.ipcGuard("main")
	if guard.MayReceiveEvents(app.shownPage("main")) {
		t.Error("events allowed before first page")
	}
	app.setShownPage("main", &ipc.PageCall{Window: "main", Origin: "gouri://localhost", PageURL: "gouri://localhost/"})
	if !guard.MayReceiveEvents(app.shownPage("main")) {
		t.Error("events refused on own page")
	}
	// Provisional page (still loading) clears trust.
	app.setShownPage("main", &ipc.PageCall{Window: "main"})
	if guard.MayReceiveEvents(app.shownPage("main")) {
		t.Error("events allowed while page is still loading")
	}
	// Foreign page refuses content and events, warning once per page.
	evil := &ipc.PageCall{Window: "main", Origin: "https://evil.example", PageURL: "https://evil.example/"}
	app.setShownPage("main", evil)
	if guard.MayReceiveEvents(app.shownPage("main")) {
		t.Error("events allowed on foreign page")
	}
	if !app.shouldWarnEvents("main", evil) || app.shouldWarnEvents("main", evil) {
		t.Error("expected events_not_sent warning exactly once per page")
	}
	_ = logBuf
	evilCtx, err := app.schemeRequestContext(nil, "main", http.NewRequest([]byte(nil)), slot)
	if err != nil {
		t.Fatal(err)
	}
	if ipc.CheckAppResource(evilCtx, nil) == nil {
		t.Error("foreign shown page was allowed to read app resource")
	}

	// Foreign page with remote + core:event:allow-listen may receive events, still not app resources.
	listenFS := fstest.MapFS{
		"r.json": {Data: []byte(`{"identifier":"r","windows":["main"],"remote":{"urls":["https://evil.example"]},"permissions":["core:event:allow-listen"]}`)},
	}
	listenPol, err := ipc.ParseTauriCapabilitiesFS(listenFS, ".")
	if err != nil {
		t.Fatal(err)
	}
	app.opts.Policy = listenPol
	if !app.ipcGuard("main").MayReceiveEvents(evil) {
		t.Error("remote page with core:event:allow-listen was denied events")
	}
	if ipc.CheckAppResource(evilCtx, nil) == nil {
		t.Error("remote page with event permission was allowed app resources")
	}

	// Disabled window may not call binary handlers.
	app.opts.Policy = &ipc.IPCPolicy{DisableIPCWindows: []string{"main"}}
	slot.current.Store(&documentPolicy{IPCOptions: IPCOptions{Policy: app.opts.Policy}, goos: "darwin"})
	disCtx, err := app.schemeRequestContext(nil, "main", http.NewRequest([]byte(nil)), slot)
	if err != nil {
		t.Fatal(err)
	}
	if ipc.CheckBinaryRequest(disCtx, map[string]string{"Origin": "gouri://localhost"}) == nil {
		t.Error("window with IPC disabled was allowed to call binary handlers")
	}
}

// Mirrors pkg/protocol/asset_test.go: TestAssetUsesResolvedFile and
// internal/scopedfile/parent_test.go: TestOpenRequiresResolvedName.
func TestAdapterAssetFilesUseScopedFile(t *testing.T) {
	allowedDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outsideDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secretPath := outsideDir + "/secret.txt"
	okPath := allowedDir + "/ok.txt"
	linkOut := allowedDir + "/escape.txt"
	if err := os.WriteFile(secretPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(okPath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, linkOut); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cfg := core.Config{}
	cfg.App.Security.AssetProtocol = &core.AssetProtocolConfig{
		Enable: true,
		Scope:  core.FsScopeConfig{Allow: []string{allowedDir + "/**"}},
	}
	app, err := ConvertConfig(cfg, Settings{GOOS: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &tauri.Context{Config: app.Config, PackageInfo: app.Package}
	if err := configureFiles(ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	fsScope := ctx.AssetProtocol.Scope.(fileScope)
	if _, ok := fsScope.ResolveAllowedPath(linkOut); ok {
		t.Error("ResolveAllowedPath allowed symlink escaping scope")
	}
	if _, ok := fsScope.ResolveAllowedPath(allowedDir + "/missing.txt"); !ok {
		t.Error("ResolveAllowedPath did not preserve 404 for missing file inside allowed dir")
	}
	resolved, ok := fsScope.ResolveAllowedPath(okPath)
	if !ok {
		t.Fatal("ResolveAllowedPath refused valid file inside allowed dir")
	}
	f, err := ctx.AssetProtocol.FS.Open(resolved)
	if err != nil {
		t.Fatalf("Open(valid) failed: %v", err)
	}
	f.Close()
	if f, err := ctx.AssetProtocol.FS.Open(linkOut); err == nil {
		f.Close()
		t.Error("assetFiles.Open allowed symlink escaping scope")
	}
}

// Mirrors CheckDirectIPCCaller checks (Origin header, null origin, invalid
// origin, empty JSON body, non-POST, and non-wildcard OPTIONS headers) when
// useTauriOrigin is off.
func TestAdapterCheckDirectOriginAndCORS(t *testing.T) {
	f := fixture8(t, BindingOptions{Direct: func(context.Context, core.InvokeRequest) core.InvokeResponse {
		return core.InvokeResponse{OK: true, Data: json.RawMessage(`"ok"`)}
	}})
	send := func(method, rawURL string, hdrs map[string]string, body []byte) http.Response[[]byte] {
		t.Helper()
		b := http.NewRequestBuilder().Method(method).URI(rawURL).Extension(f.req.Sender)
		if f.value != "" {
			b.Header(port.DocumentHeader, f.value)
		}
		if f.req.InvokeKey != "" {
			b.Header("Tauri-Invoke-Key", f.req.InvokeKey)
		}
		for k, v := range hdrs {
			b.Header(k, v)
		}
		r, err := http.BuildRequest(b, body)
		if err != nil {
			t.Fatal(err)
		}
		var out http.Response[[]byte]
		f.Scheme(f.p, func(string, http.Request[[]byte], func(http.Response[[]byte])) { t.Error("reached assets") })(f.v.label, r, func(res http.Response[[]byte]) { out = res })
		return out
	}

	opt := send("OPTIONS", appBaseURL+"__ipc__/read", map[string]string{"Origin": "gouri://localhost"}, nil)
	if opt.Status.Uint16() != 204 {
		t.Fatalf("OPTIONS status = %d, want 204", opt.Status.Uint16())
	}
	if v, ok := opt.Headers.GetStr("access-control-allow-headers"); !ok || string(v.Bytes()) == "*" {
		t.Fatalf("OPTIONS Access-Control-Allow-Headers must not be wildcard: ok=%v val=%q", ok, string(v.Bytes()))
	}

	for _, tc := range []struct {
		name string
		hdrs map[string]string
		body []byte
	}{
		{"null origin", map[string]string{"Origin": "null"}, []byte(`{}`)},
		{"invalid origin", map[string]string{"Origin": "not-an-origin"}, []byte(`{}`)},
		{"foreign referer without origin", map[string]string{"Referer": "https://evil.example/"}, []byte(`{}`)},
		{"empty json body", map[string]string{"Origin": "gouri://localhost", "Content-Type": "application/json"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := send("POST", appBaseURL+"__ipc__/read", tc.hdrs, tc.body)
			if res.Status.Uint16() != 403 {
				t.Errorf("%s: status = %d, want 403 (body=%q)", tc.name, res.Status.Uint16(), res.Body)
			}
		})
	}

	if res := send("GET", appBaseURL+"__ipc__/read?a=1", map[string]string{"Origin": "gouri://localhost"}, nil); res.Status.Uint16() != 405 {
		t.Errorf("GET direct IPC status = %d, want 405", res.Status.Uint16())
	}
}

// Mirrors DirectInflightTracker deduplication in darwin/policy_routes_test.go:
// TestOnlyTheInjectedScriptMakesCalls (a stopped direct request falling back to
// message transport must return the first answer without running twice).
func TestAdapterDirectInflightDeduplicatesFallback(t *testing.T) {
	runs := 0
	f := fixture8(t, BindingOptions{Direct: func(_ context.Context, req core.InvokeRequest) core.InvokeResponse {
		runs++
		return core.InvokeResponse{ID: req.ID, OK: true, Data: json.RawMessage(`"once"`)}
	}})
	res := f.requestBody(t, "POST", "__ipc__/read?id=req_dup", []byte(`{}`))
	if res.Status.Uint16() != 200 || string(res.Body) != `"once"` || runs != 1 {
		t.Fatalf("direct call: status=%d body=%q runs=%d", res.Status.Uint16(), res.Body, runs)
	}

	// Same window, id, cmd, origin claims the finished answer without re-running.
	call, claimed := f.claimHandoff(f.d, "req_dup")
	if !claimed {
		t.Fatal("same-origin fallback did not claim finished direct IPC call")
	}
	entry, ok := call.Wait(context.Background())
	if !ok || !entry.OK || string(entry.Data) != `"once"` || runs != 1 {
		t.Fatalf("claimed answer mismatch: ok=%v entry=%+v runs=%d", ok, entry, runs)
	}

	// A foreign origin or different command cannot claim an active entry.
	res2 := f.requestBody(t, "POST", "__ipc__/read?id=req_dup", []byte(`{}`))
	if res2.Status.Uint16() != 200 || runs != 2 {
		t.Fatalf("second direct call: status=%d runs=%d", res2.Status.Uint16(), runs)
	}
	foreign := f.d
	foreign.origin = "https://evil.example"
	if _, claimed := f.claimHandoff(foreign, "req_dup"); claimed {
		t.Error("foreign origin claimed another origin's direct IPC answer")
	}
	other := f.d
	other.command = "other"
	if _, claimed := f.claimHandoff(other, "req_dup"); claimed {
		t.Error("different command claimed direct IPC answer")
	}
	other = f.d
	other.view = &boundView{policyView: f.v.policyView}
	if _, claimed := f.claimHandoff(other, "req_dup"); claimed {
		t.Error("another view claimed direct IPC answer")
	}
	if _, claimed := f.claimHandoff(f.d, "req_dup"); !claimed {
		t.Error("the matching call no longer has its answer")
	}
}

func TestAdapterOwnHTMLDocument(t *testing.T) {
	const removeCmd = "plugin:fs|remove"
	files := fstest.MapFS{"d.json": {Data: []byte(`{"identifier":"d","windows":["main"],"permissions":["fs:allow-remove"]}`)}}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	app, _ := newSecurityTestApp(t, pol, Settings{GOOS: "darwin"})
	slot := new(policySlot)
	slot.current.Store(&documentPolicy{IPCOptions: IPCOptions{Policy: pol}, goos: "darwin"})
	slot.owner.Store(app)

	// Plain about:blank (not loaded by the app) is refused for commands, resources, and events.
	if _, _, err := slot.Authorize("main", "main", "about:blank", removeCmd); err == nil {
		t.Error("untracked about:blank ran command")
	}
	// data: URL never counts as an announced app HTML document.
	app.expectHTMLDocument("main")
	app.navigationStarted("main", 1, false)
	app.navigationCommitted("main", 1)
	if app.isAppHTMLDocument("main") {
		t.Error("data: URL counted as app HTML document")
	}
	// Cancelled LoadHTML before start cannot authorize about:blank.
	app.cancelHTMLDocument("main")
	app.navigationStarted("main", 2, true)
	app.navigationCommitted("main", 2)
	if app.isAppHTMLDocument("main") {
		t.Error("cancelled LoadHTML counted as app HTML document")
	}

	// Announced LoadHTML without base that starts and commits as about:blank is allowed.
	app.expectHTMLDocument("main")
	app.navigationStarted("main", 3, true)
	app.navigationCommitted("main", 3)
	if !app.isAppHTMLDocument("main") {
		t.Fatal("committed LoadHTML was not marked as app document")
	}
	if _, _, err := slot.Authorize("main", "main", "about:blank", removeCmd); err != nil {
		t.Errorf("committed LoadHTML refused command: %v", err)
	}
	// LocalOrigins override without about:blank still refuses own HTML document,
	// while extra origins (LocalOrigins option / devUrl) do not break it.
	slotExtra := new(policySlot)
	slotExtra.current.Store(&documentPolicy{IPCOptions: IPCOptions{Policy: pol, LocalOrigins: []string{"http://127.0.0.1:8080"}}, goos: "darwin"})
	slotExtra.owner.Store(app)
	if _, _, err := slotExtra.Authorize("main", "main", "about:blank", removeCmd); err != nil {
		t.Errorf("committed LoadHTML refused when LocalOrigins option set: %v", err)
	}
	restrictedPol := pol.Clone()
	restrictedPol.LocalOrigins = []string{"gouri://localhost"}
	slotRestricted := new(policySlot)
	slotRestricted.current.Store(&documentPolicy{IPCOptions: IPCOptions{Policy: restrictedPol}, goos: "darwin"})
	slotRestricted.owner.Store(app)
	if _, _, err := slotRestricted.Authorize("main", "main", "about:blank", removeCmd); err == nil {
		t.Error("explicit LocalOrigins override without about:blank allowed LoadHTML document")
	}
	// Subframe about:blank does NOT inherit AppDocument.
	subReq, err := http.BuildRequest(http.NewRequestBuilder().URI("gouri://localhost/data").Extension(rt.CommittedSender{
		Label:     "main",
		URL:       "about:blank",
		MainFrame: false,
	}), []byte(nil))
	if err != nil {
		t.Fatal(err)
	}
	subCtx, err := app.schemeRequestContext(nil, "main", subReq, slot)
	if err != nil {
		t.Fatal(err)
	}
	if ipc.CheckAppResource(subCtx, nil) == nil {
		t.Error("subframe about:blank inherited AppDocument for app resource")
	}
	// Main-frame about:blank with AppDocument is allowed for app resources and events.
	mainReq, err := http.BuildRequest(http.NewRequestBuilder().URI("gouri://localhost/data").Extension(rt.CommittedSender{
		Label:     "main",
		URL:       "about:blank",
		MainFrame: true,
	}), []byte(nil))
	if err != nil {
		t.Fatal(err)
	}
	mainCtx, err := app.schemeRequestContext(nil, "main", mainReq, slot)
	if err != nil {
		t.Fatal(err)
	}
	if err := ipc.CheckAppResource(mainCtx, nil); err != nil {
		t.Errorf("main-frame app HTML document refused app resource: %v", err)
	}
	page := app.schemePage("main", "main", mainReq)
	if !app.ipcGuard("main").MayReceiveEvents(page) {
		t.Error("main-frame app HTML document refused events")
	}

	// Navigating away clears AppDocument.
	app.navigationStarted("main", 4, false)
	app.navigationCommitted("main", 4)
	if app.isAppHTMLDocument("main") {
		t.Error("AppDocument survived navigation to another page")
	}
}

// A page gets events and resources as soon as it is there, not when its last image is.
func TestPageIsShownFromItsCommit(t *testing.T) {
	app, _ := newSecurityTestApp(t, nil, Settings{GOOS: "linux"})
	v := &browser{app: app, label: "main", view: func() *tauri.Webview { return nil }}
	var p rt.PendingWebview
	v.connect(&p)
	load := func(address string, e rt.PageLoadEvent) {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		p.OnPageLoadHandler(u, e)
	}
	receives := func() bool { return app.ipcGuard("main").MayReceiveEvents(app.shownPage("main")) }

	load("gouri://localhost/", rt.PageLoadEventStarted)
	if !receives() {
		t.Error("the page of the application gets no events while it loads")
	}
	load("https://elsewhere.example/", rt.PageLoadEventStarted)
	if receives() {
		t.Error("another page gets events")
	}
	// WebKitGTK reports the address that the application asked for when the other page comes in after that.
	app.askLoad("main", true)
	load("gouri://localhost/", rt.PageLoadEventStarted)
	if receives() {
		t.Error("a page gets events under the address of the next one")
	}
	u, _ := url.Parse("gouri://localhost/")
	p.NavigationHandler(u)
	load("gouri://localhost/", rt.PageLoadEventStarted)
	if !receives() {
		t.Error("the page that the application asked for gets no events")
	}

	app.expectHTMLDocument("main")
	p.Extension.NavigationStarted(0, "")
	p.Extension.NavigationCommitted(0)
	load("about:blank", rt.PageLoadEventStarted)
	if !receives() {
		t.Error("a document of LoadHTML gets no events")
	}
	p.Extension.NavigationStarted(0, "about:blank")
	p.Extension.NavigationCommitted(0)
	load("about:blank", rt.PageLoadEventStarted)
	if receives() {
		t.Error("another blank document counts as the application's")
	}
}

// The engine can tell of the first document after LoadHTML has announced the second.
func TestSecondDocumentOfLoadHTML(t *testing.T) {
	app, _ := newSecurityTestApp(t, nil, Settings{GOOS: "linux"})
	v := &browser{app: app, label: "main", view: func() *tauri.Webview { return nil }}
	var p rt.PendingWebview
	v.connect(&p)
	blank, _ := url.Parse("about:blank")
	commit := func(id uint64) {
		p.Extension.NavigationCommitted(id)
		p.OnPageLoadHandler(blank, rt.PageLoadEventStarted)
	}

	app.expectHTMLDocument("main")
	p.Extension.NavigationStarted(1, "data:text/html;charset=utf-8;base64,")
	app.expectHTMLDocument("main")
	commit(1)
	if !app.isAppHTMLDocument("main") {
		t.Error("the first document is not the application's")
	}
	p.Extension.NavigationStarted(2, "data:text/html;charset=utf-8;base64,")
	commit(2)
	if !app.isAppHTMLDocument("main") {
		t.Error("the second document is not the application's")
	}
	p.Extension.NavigationStarted(3, "about:blank")
	commit(3)
	if app.isAppHTMLDocument("main") {
		t.Error("a blank document that nobody loaded with LoadHTML is the application's")
	}
}
