package linux

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/internal/transporttest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// These tests check that every way a page can send a command asks the policy
// that is installed. They open no window.

const removeCmd = "plugin:fs|remove"

type policyFixture struct {
	app *App
	win *Window
	log *bytes.Buffer
	ran map[string]int
	r   *ipc.Router
}

func newPolicyFixture(t *testing.T) *policyFixture {
	t.Helper()
	t.Setenv("GOURI_DEV", "")
	t.Setenv("GOURI_DEV_URL", "")
	f := &policyFixture{log: &bytes.Buffer{}, ran: map[string]int{}, r: ipc.NewRouter()}
	f.app = &App{
		logger:       slog.New(slog.NewTextHandler(f.log, nil)),
		handlers:     map[string]core.InvokeHandler{},
		ipcResponses: ipc.NewResponseStore(),
	}
	f.win = &Window{id: "main", app: f.app, closed: true}
	for _, cmd := range []string{removeCmd, "own_command"} {
		h := func(context.Context, json.RawMessage) (any, error) { f.ran[cmd]++; return nil, nil }
		f.r.Bind(cmd, h)
		f.app.Bind(cmd, h)
	}
	return f
}

func grantRemove(t *testing.T) *ipc.IPCPolicy {
	t.Helper()
	files := fstest.MapFS{"d.json": {Data: []byte(`{"identifier":"d","windows":["main"],"permissions":["fs:allow-remove"]}`)}}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	return pol
}

// routes sends cmd over every transport and reports how often it ran.
func (f *policyFixture) routes(page, cmd string) map[string]int {
	call := ipc.PageCall{Window: "main", Origin: ipc.OriginFromURL(page), PageURL: page}
	out := map[string]int{}
	send := func(name string, fn func()) {
		f.ran[cmd] = 0
		fn()
		out[name] = f.ran[cmd]
	}
	send("message", func() {
		raw, _ := json.Marshal(map[string]any{"id": "1", "cmd": cmd, "windowLabel": "trusted", invokekey.Field: invokekey.Value()})
		f.win.handleNativeIPCMessage(raw, call)
	})
	u := "gouri://localhost/__ipc__/" + strings.ReplaceAll(cmd, "|", "%7C")
	send("request", func() {
		f.win.handleDirectIPCEntry(context.Background(), u, nil, []byte("{}"), ipc.DirectIPCCaller{Origin: call.Origin, PageURL: call.PageURL})
	})
	send("request with bytes", func() {
		f.win.handleDirectIPCEntry(context.Background(), u, nil, []byte(`{"__gouri_raw_b64__":"AAEC"}`), ipc.DirectIPCCaller{Origin: call.Origin, PageURL: call.PageURL})
	})
	send("request of a window the runtime no longer knows", func() {
		f.app.handleDirectIPCEntry(context.Background(), "main", u, nil, []byte("{}"), ipc.DirectIPCCaller{Origin: call.Origin, PageURL: call.PageURL})
	})
	return out
}

func (f *policyFixture) expect(t *testing.T, name, page, cmd string, want int) {
	t.Helper()
	for route, got := range f.routes(page, cmd) {
		if got != want {
			t.Errorf("%s: %s from %q by %s ran %d times, want %d", name, cmd, page, route, got, want)
		}
	}
}

func TestEveryTransportAsksThePolicy(t *testing.T) {
	const own = "gouri://localhost/index.html"
	for name, connect := range map[string]func(*policyFixture){
		"bound in the runtime": func(*policyFixture) {},
		"router, messages": func(f *policyFixture) {
			f.app.router = func(ctx context.Context, raw []byte) (string, error) {
				return ipc.FormatResolveJSContext(ctx, f.r.HandleRaw(ctx, raw))
			}
		},
		"router, direct": func(f *policyFixture) { f.app.directIPC = f.r.DirectIPCHandler() },
	} {
		f := newPolicyFixture(t)
		connect(f)
		f.expect(t, name+", no policy", own, removeCmd, 0)
		if !strings.Contains(f.log.String(), "capabilities/default.json") {
			t.Errorf("%s: the log does not say which file to add: %s", name, f.log)
		}
		f.expect(t, name+", no policy", own, "own_command", 1)

		f.app.SetIPCPolicy(grantRemove(t))
		f.expect(t, name+", policy in the runtime", own, removeCmd, 1)
		for _, page := range []string{"https://evil.example/", "http://localhost:3000/", "http://localhost:1@evil.example/", "about:blank", ""} {
			f.expect(t, name+", policy in the runtime", page, removeCmd, 0)
			f.expect(t, name+", policy in the runtime", page, "own_command", 0)
		}
		f.app.SetIPCPolicy(nil)
		f.expect(t, name+", policy removed", own, removeCmd, 0)

		if name == "bound in the runtime" {
			continue
		}
		f.r.SetPolicy(grantRemove(t))
		f.expect(t, name+", policy on the router", own, removeCmd, 1)
		f.app.SetIPCPolicy(&ipc.IPCPolicy{DefaultDeny: true})
		f.expect(t, name+", both, one refuses", own, removeCmd, 0)
		f.app.SetIPCPolicy(nil)
		f.r.SetPolicy(nil)
		f.expect(t, name+", both removed", own, removeCmd, 0)
	}
}

func TestDevelopmentServerIsOwnOnlyDuringDevelopment(t *testing.T) {
	const page = "http://192.168.0.10:1420/"
	f := newPolicyFixture(t)
	f.app.SetIPCPolicy(grantRemove(t))
	f.app.cfg.Build.DevURL = "http://192.168.0.10:1420"
	f.app.hasCfg = true

	f.expect(t, "no signal", page, removeCmd, 0)
	f.app.devMode = true
	f.expect(t, "WithDevMode", page, removeCmd, 1)
	f.expect(t, "WithDevMode, other port", "http://192.168.0.10:1421/", removeCmd, 0)
	f.app.devMode = false
	t.Setenv("GOURI_DEV", "1")
	f.expect(t, "GOURI_DEV", page, removeCmd, 1)
	t.Setenv("GOURI_DEV", "")
	t.Setenv("GOURI_DEV_URL", "http://localhost:5173")
	f.expect(t, "GOURI_DEV_URL", "http://localhost:5173/x", removeCmd, 1)
	f.expect(t, "GOURI_DEV_URL replaces devUrl", page, removeCmd, 0)

	defer buildmode.SetProductionForTest(true)()
	t.Setenv("GOURI_DEV", "1")
	f.app.devMode = true
	f.expect(t, "production", page, removeCmd, 0)
	f.expect(t, "production", "http://localhost:5173/x", removeCmd, 0)
	f.expect(t, "production", "gouri://localhost/", removeCmd, 1)
	if got := f.app.resolveInitialURL(core.WindowOptions{}); got != defaultGouriEntryURL {
		t.Errorf("a production build opens %q", got)
	}

	WithLocalOrigins("http://127.0.0.1:8080")(f.app)
	f.expect(t, "WithLocalOrigins", "http://127.0.0.1:8080/ui", removeCmd, 1)
	f.expect(t, "WithLocalOrigins, other port", "http://127.0.0.1:8081/ui", removeCmd, 0)
	if WithLocalOrigins("http://localhost:*")(f.app); f.app.optionErr == nil {
		t.Error("a wildcard is accepted")
	}
}

func TestOwnHTMLDocument(t *testing.T) {
	f := newPolicyFixture(t)
	f.app.SetIPCPolicy(grantRemove(t))
	raw := invokekey.Message(`{"id":"1","cmd":"plugin:fs|remove"}`)
	call := ipc.PageCall{Window: "main", Origin: "about:blank", PageURL: "about:blank"}
	f.win.handleNativeIPCMessage(raw, call)
	if f.ran[removeCmd] != 0 {
		t.Error("a blank page ran the command")
	}
	call.AppDocument = true
	f.win.handleNativeIPCMessage(raw, call)
	if f.ran[removeCmd] != 1 {
		t.Error("a document the application loaded was refused")
	}
}

func TestConfigurationWithAnUnusedCapabilityList(t *testing.T) {
	cfg := core.Config{App: core.AppConfig{Security: core.SecurityConfig{Capabilities: []json.RawMessage{json.RawMessage(`"main"`)}}}}
	f := newPolicyFixture(t)
	if err := f.app.checkSecurityConfig(cfg); err != nil || !strings.Contains(f.log.String(), "security_config_not_applied") {
		t.Errorf("no policy: err=%v log=%s", err, f.log)
	}
	f.app.SetIPCPolicy(grantRemove(t))
	if err := f.app.checkSecurityConfig(cfg); err == nil {
		t.Error("a policy that ignores the list is accepted")
	}
	if err := f.app.Configure(cfg); err == nil {
		t.Error("Configure accepts it")
	}
}

func TestCustomProtocolRequestsCarryTheRuntimeSettings(t *testing.T) {
	f := newPolicyFixture(t)
	f.app.SetIPCPolicy(grantRemove(t))
	WithLocalOrigins("http://127.0.0.1:8080")(f.app)
	ctx := SchemeTaskContext(&linuxSchemeTask{win: f.win})
	if !ipc.IsAppOrigin(ctx, "http://127.0.0.1:8080") || ipc.IsAppOrigin(ctx, "http://127.0.0.1:8081") {
		t.Error("the application's own origins are not on the context")
	}
	ipc.ServeDirectIPCHTTP(ctx, f.r.DirectIPCHandler(), http.MethodPost, "gouri://localhost/__ipc__/plugin:fs%7Cremove", map[string]string{"Origin": "gouri://localhost", ipc.HeaderIPCInvokeKey: invokekey.Value()}, []byte("{}"))
	if f.ran[removeCmd] != 1 {
		t.Error("the policy of the runtime is not on the context")
	}
}

// Only the injected script can make a call: not a navigation, a picture, a frame
// or a page with an old copy of the script.
func TestOnlyTheInjectedScriptMakesCalls(t *testing.T) {
	f := newPolicyFixture(t)
	f.app.SetIPCPolicy(ipc.AllowAll())
	// The address of the window is the application's; a navigation there may
	// only have started. It must not matter.
	f.win.committedURI = "gouri://localhost/"
	f.app.windows = []*Window{f.win}
	h := newAppIPCSchemeHandler(f.app, nil)
	ran := func() int {
		n := f.ran["own_command"]
		f.ran["own_command"] = 0
		return n
	}
	f.app.directInflight = ipc.NewDirectInflightTracker(0)
	number := uintptr(0)
	routes := transporttest.Routes{
		Send: func(r transporttest.Request) transporttest.Answer {
			number++
			task := &waitingSchemeTask{number: number, mockSchemeTask: mockSchemeTask{url: r.URL, method: r.Method, headers: r.Headers, body: []byte(r.Body), windowLabel: "main"}, done: make(chan struct{})}
			h.StartURLSchemeTask(task)
			<-task.done
			h.StopURLSchemeTask(task)
			return transporttest.Answer{Status: task.statusCode, Headers: task.respHeaders, Body: string(task.respBody)}
		},
		Ran: ran,
		Store: func() string {
			token, _ := f.app.ipcResponses.Put(ipc.ResponseEntry{Data: []byte(`"stored"`), OK: true})
			return token
		},
		Begin: func() func() bool {
			running := f.app.directInflight.Begin("main", "1", "own_command", transporttest.OwnPage, func() {})
			return func() bool {
				got, ok := f.app.directInflight.Claim("main", "1", "own_command", transporttest.OwnPage)
				return ok && got == running
			}
		},
	}
	transporttest.CheckRequests(t, routes)
	transporttest.CheckMessages(t, routes, func(raw []byte) string {
		f.log.Reset()
		f.win.handleNativeIPCMessage(raw, ipc.PageCall{Window: "main", Origin: "gouri://localhost", PageURL: "gouri://localhost/"})
		return f.log.String()
	})
}

type waitingSchemeTask struct {
	mockSchemeTask
	number uintptr
	done   chan struct{}
}

func (w *waitingSchemeTask) Raw() uintptr { return w.number }

func (w *waitingSchemeTask) Respond(status int, headers map[string]string, body []byte) error {
	defer close(w.done)
	return w.mockSchemeTask.Respond(status, headers, body)
}

// WebKitGTK reports the address of the next page as soon as a navigation starts.
// Messages still come from the page that is shown.
func TestMessagesAreJudgedByTheCommittedPage(t *testing.T) {
	uri := ""
	w := &Window{id: "main", libs: &nativeLibs{webkitWebViewGetURI: func(uintptr) string { return uri }}}
	expect := func(when, want string) {
		t.Helper()
		if call := w.scriptMessageCall(); call.PageURL != want || call.Origin != ipc.OriginFromURL(want) {
			t.Errorf("%s: %+v, want %q", when, call, want)
		}
	}
	const own, other = "gouri://localhost/", "https://example.com/"
	expect("before the first page", "")
	w.loadRequested, uri = true, own
	w.trackDocument(1, webkitLoadStarted)
	expect("first page on its way", "")
	w.trackDocument(1, webkitLoadCommitted)
	expect("first page", own)

	uri = other
	w.trackDocument(1, webkitLoadStarted)
	expect("navigation to another site started", own)
	w.trackDocument(1, webkitLoadCommitted)
	expect("another site", other)

	uri = own
	w.trackDocument(1, webkitLoadStarted)
	expect("the other site started a navigation to the application", other)

	// The application asks for its page while the other site is committed again.
	w.loadRequested = true
	w.trackDocument(1, webkitLoadCommitted)
	expect("committed while a requested load has not started", "")
	w.trackDocument(1, webkitLoadStarted)
	w.trackDocument(1, webkitLoadCommitted)
	expect("the requested page", own)
}

// Events and content follow the page the window shows.
func TestThePageShownDecidesAboutEventsAndContent(t *testing.T) {
	f := newPolicyFixture(t)
	task := &linuxSchemeTask{win: f.win}
	expect := func(when string, events, content bool) {
		t.Helper()
		f.log.Reset()
		if got := f.win.mayReceiveEvents(); got != events {
			t.Errorf("%s: events %v, want %v", when, got, events)
		}
		if got := ipc.CheckAppResource(SchemeTaskContext(task), nil) == nil; got != content {
			t.Errorf("%s: content %v, want %v", when, got, content)
		}
	}
	expect("before the first page", false, true)
	show := func(u string) {
		f.win.shown.Store(&ipc.PageCall{Window: "main", Origin: ipc.OriginFromURL(u), PageURL: u})
	}
	show("gouri://localhost/")
	expect("own page", true, true)
	show("https://example.com/")
	expect("another site", false, false)
	if !strings.Contains(f.log.String(), "events_not_sent") {
		t.Error("the log does not say that events are held back")
	}
	expect("another site", false, false)
	if f.log.Len() != 0 {
		t.Error("the log repeats itself")
	}
	f.win.disableIPC = true
	if ipc.CheckBinaryRequest(SchemeTaskContext(task), map[string]string{"Origin": "gouri://localhost"}) == nil {
		t.Error("a window without IPC may call binary handlers")
	}
}
