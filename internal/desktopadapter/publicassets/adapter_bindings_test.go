package publicassets_test

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	d "github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestAdapterBoundApp(t *testing.T) {

	app, err := d.ConvertConfig(core.Config{}, d.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	authority, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	authority.AllowCommand("echo", acl.LocalContext())
	c := &tauri.Context{Config: app.Config, PackageInfo: app.Package, Authority: authority}
	b, err := publicassets.Connect(publicassets.Options{Handler: func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, []byte("asset")
	}})(tauri.AdapterBuilderForTest(&runtimetest.Fake{}), c, app)
	if err != nil {
		t.Fatal(err)
	}
	policy := &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{Local: true, Windows: []string{"main"}, AllowedCommands: []string{"echo"}}}}
	b, err = d.ConnectIPC(d.IPCOptions{Policy: policy})(b, c, app)
	if err != nil {
		t.Fatal(err)
	}
	bindings := d.NewBindings(d.BindingOptions{Store: ipc.ResponseStoreConfig{Threshold: 4, MaxBytes: 8}})
	b, err = bindings.Connect(b, c, app)
	if err != nil {
		t.Fatal(err)
	}
	a, err := b.Build(c)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	dir := t.TempDir()
	attrs := rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: "gouri://localhost/"})
	attrs.DataDirectory = &dir
	pending, err := rt.NewPendingWebview(attrs, "view")
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close()
	w, err := tauri.AdapterPairForTest(a, pending)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, script := range pending.WebviewAttributes.InitializationScripts {
		if strings.Contains(script.Script, "function gouriRequest") {
			if !script.InvokeKeyScript || !script.ForMainFrameOnly || strings.Contains(script.Script, "__DIRECT_LIMIT__") {
				t.Fatal("unbound script")
			}
			count++
		}
	}
	if count != 1 {
		t.Fatal("missing transport")
	}
	origin := "gouri://localhost"
	if runtime.GOOS == "windows" {
		origin = "http://gouri.localhost"
	}
	u, _ := url.Parse(origin)
	key := tauri.AdapterManagerForTest(a).InvokeKey()
	generation := 1
	sender := func() rt.CommittedSender {
		n := generation
		return rt.CommittedSender{Label: "view", URL: origin + "/page", MainFrame: true, IsCurrent: func() bool { return n == generation }}
	}
	ask := func(path, method string) http.Response[[]byte] {
		t.Helper()
		builder := http.NewRequestBuilder().URI("gouri://localhost/"+path).Method(method).Extension(sender()).Header("Origin", origin).Header("Tauri-Invoke-Key", key)
		if method == "POST" {
			builder.Header("X-Gouri-Response-Method", "GET")
		}
		req, e := http.BuildRequest(builder, []byte(nil))
		if e != nil {
			t.Fatal(e)
		}
		var result http.Response[[]byte]
		pending.UriSchemeProtocols["gouri"]("view", req, func(r http.Response[[]byte]) { result = r })
		return result
	}
	invoke := func(data string, wrapped ...bool) string {
		t.Helper()
		h := http.NewHeaderMap()
		h.Insert(http.MustParseHeaderName(ipc.HeaderIPCReqID), http.MustHeaderValue("id"))
		if len(wrapped) > 0 {
			h.Insert(http.MustParseHeaderName("X-Gouri-Args"), http.MustHeaderValue("json"))
		}
		r := port.InvokeRequest{Command: "echo", Sender: sender(), URL: u, InvokeKey: key, Headers: h, Body: port.ProtocolBody{Data: []byte(data)}}
		var result string
		w.OnMessage(r, func(_ port.Webview, _ string, res port.InvokeResponse, _, _ port.CallbackFn) { result = res.Ok.JSON })
		if result == "" {
			t.Fatal("no response")
		}
		return result
	}
	bindings.Bind("echo", func(ctx context.Context, a json.RawMessage) (any, error) {
		if ipc.NativeWindowLabelFromContext(ctx) != "main" {
			t.Error("wrong window")
		}
		return a, nil
	})
	if got := ask("file", "GET"); string(got.Body) != "asset" {
		t.Fatal("asset")
	}
	if got := ask("__ipc__/echo?a=42", "GET"); string(got.Body) != "42" {
		t.Fatal("direct")
	}
	for _, data := range []string{"1234", "123456789"} {
		if invoke(data) != `{"id":"id","ok":true,"data":`+data+"}" {
			t.Fatal("inline envelope")
		}
	}
	for _, text := range []string{`["a","b"]`, `{"d":{"0":1},"m":{}}`, ""} {
		bindings.Bind("echo", func(ctx context.Context, a json.RawMessage) (any, error) {
			if string(a) != text {
				t.Errorf("wrong arguments %q", a)
			}
			if _, ok := ipc.HeaderFromContext(ctx, "X-Gouri-Args"); ok {
				t.Error("internal header leaked")
			}
			return 1, nil
		})
		body := "{}"
		if text != "" {
			v, _ := json.Marshal(map[string]string{"json": text})
			body = string(v)
		}
		if invoke(body, true) != `{"id":"id","ok":true,"data":1}` {
			t.Fatal("wrapped arguments")
		}
	}
	bindings.Bind("echo", func(_ context.Context, a json.RawMessage) (any, error) { return a, nil })
	getToken := func() string {
		var r struct{ ID, Token string }
		if json.Unmarshal([]byte(invoke("12345")), &r) != nil || r.ID != "id" || r.Token == "" {
			t.Fatal("ticket")
		}
		return "__ipc_res__/" + r.Token
	}
	path := getToken()
	if got := ask(path, "POST"); string(got.Body) != "12345" {
		t.Fatalf("stored response status %d", got.Status.Uint16())
	}
	if got := ask(path, "GET"); got.Status.Uint16() != 404 {
		t.Fatal("replay")
	}
	path = getToken()
	generation++
	if got := ask(path, "GET"); got.Status.Uint16() != 403 {
		t.Fatal("another document")
	}
	bindings.Bind("echo", func(context.Context, json.RawMessage) (any, error) { return nil, context.Canceled })
	if got := ask("__ipc__/echo", "GET"); string(got.Body) != context.Canceled.Error() {
		t.Fatal("error text")
	}
}
