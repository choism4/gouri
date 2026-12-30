package publicassets_test

import (
	"context"
	"encoding/json"
	"fmt"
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
	fake := &runtimetest.Fake{}
	b, err := publicassets.Connect(publicassets.Options{Handler: func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, []byte("asset")
	}})(tauri.AdapterBuilderForTest(fake), c, app)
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
	u, _ := url.Parse(origin)
	key := tauri.AdapterManagerForTest(a).InvokeKey()
	generation := 1
	sender := func() rt.CommittedSender {
		n := generation
		return rt.CommittedSender{Label: "view", URL: origin + "/page", MainFrame: true, IsCurrent: func() bool { return n == generation }}
	}
	document := announce(t, pending, sender())
	// A blocked message must get the bytes inline. Stay on the fake runtime’s main thread.
	{
		called := false
		bindings.Bind("echo", func(context.Context, json.RawMessage) (any, error) {
			called = true
			return ipc.NewRawBinary([]byte{1, 2}, ""), nil
		})
		raw, err := json.Marshal(map[string]any{
			"cmd": "echo", "callback": 1, "error": 2, "payload": map[string]any{},
			"__TAURI_INVOKE_KEY__": key, "__TAURI_DOCUMENT__": document,
			"options": map[string]any{"customProtocolIpcBlocked": true,
				"headers": map[string]string{"X-Gouri-Req-Id": "req_1", "X-Gouri-Args": "json"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.BuildRequest(http.NewRequestBuilder().URI(sender().URL).Extension(sender()), string(raw))
		if err != nil {
			t.Fatal(err)
		}
		fake.TakeLog()
		pending.IpcHandler(rt.DetachedWebview{Label: "view"}, req)
		if !called {
			t.Fatalf("command missing: %v", fake.TakeLog())
		}
		if got := strings.Join(fake.TakeLog(), "\n"); !strings.Contains(got, "AQI=") {
			t.Fatalf("blocked transport did not receive the bytes inline: %s", got)
		}
	}
	var none http.StatusCode // of a request that has no answer yet
	ask := func(path, method string, body ...string) http.Response[[]byte] {
		t.Helper()
		result := http.NewResponse([]byte(nil))
		result.Status = none
		builder := http.NewRequestBuilder().URI("gouri://localhost/"+path).Method(method).Extension(sender()).Header(port.DocumentHeader, document).Header("Origin", origin).Header("Tauri-Invoke-Key", key)
		if method == "POST" && strings.HasPrefix(path, "__ipc_res__/") {
			builder.Header("X-Gouri-Response-Method", "GET")
		}
		var payload []byte
		if len(body) > 0 {
			payload = []byte(body[0])
		}
		req, e := http.BuildRequest(builder, payload)
		if e != nil {
			t.Fatal(e)
		}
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
	if got := ask("__ipc__/echo?a=999", "GET"); got.Status.Uint16() != 405 {
		t.Fatalf("expected 405 for GET direct IPC, got %d", got.Status.Uint16())
	}
	if got := ask("__ipc__/echo?a=999", "POST", "42"); string(got.Body) != "42" {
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
	fetch := func(id string) http.Response[[]byte] {
		t.Helper()
		result := http.NewResponse([]byte(nil))
		result.Status = none
		req, e := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/plugin%3A__TAURI_CHANNEL__%7Cfetch").Method("POST").
			Header("Origin", origin).Header("Tauri-Invoke-Key", key).Header("Tauri-Callback", "1").Header("Tauri-Error", "2").
			Header(port.ChannelIDHeaderName, id).Header(port.DocumentHeader, document), []byte{})
		if e != nil {
			t.Fatal(e)
		}
		pending.UriSchemeProtocols["ipc"]("view", req, func(r http.Response[[]byte]) { result = r })
		return result
	}
	big := `"` + strings.Repeat("x", port.MaxJSONDirectExecuteThreshold) + `"`
	channel := func() string {
		t.Helper()
		fake.TakeLog()
		ch := port.JavaScriptChannelID{Callback: 7}.ChannelOn(w)
		defer ch.Close()
		if err := ch.Send(port.NewInvokeResponseBodyJSON(big)); err != nil {
			t.Fatal(err)
		}
		_, id, ok := strings.Cut(strings.Join(fake.TakeLog(), "\n"), port.ChannelIDHeaderName+"': '")
		if id, _, _ = strings.Cut(id, "'"); !ok || id == "" {
			t.Fatal("the message does not go over the scheme")
		}
		return id
	}
	// A large message of a channel arrives once, although the policy does not list the command.
	id := channel()
	if got := fetch(id); string(got.Body) != big {
		t.Fatalf("channel: %v %.80s", got.Status, got.Body)
	}
	if got := fetch(id); string(got.Body) == big {
		t.Fatal("second read of the channel")
	}
	// The value of a subframe never counts. Its requests take nothing away from the page.
	path, id = getToken(), channel()
	page := document
	frame := sender()
	frame.MainFrame = false
	calls := 0
	bindings.Bind("echo", func(_ context.Context, a json.RawMessage) (any, error) { calls++; return a, nil })
	document = announce(t, pending, frame)
	for _, got := range []http.Response[[]byte]{ask(path, "POST"), ask("__ipc__/echo", "POST", "1"), fetch(id)} {
		if got.Status != none || calls != 0 {
			t.Fatalf("subframe: %v %.80s", got.Status, got.Body)
		}
	}
	document = page
	if got := ask(path, "POST"); string(got.Body) != "12345" {
		t.Fatal("the subframe took the stored response")
	}
	if got := fetch(id); string(got.Body) != big {
		t.Fatal("the subframe took the message of the channel")
	}
	// On Linux another view of the context gets its requests through the handlers of the first one.
	attrs = rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: "gouri://localhost/"})
	attrs.DataDirectory = &dir
	other, err := rt.NewPendingWebview(attrs, "other")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = tauri.AdapterPairForTest(a, other); err != nil {
		t.Fatal(err)
	}
	second := sender()
	second.Label = "other"
	request, err := http.BuildRequest(http.NewRequestBuilder().URI("gouri://localhost/__ipc__/echo?a=999").Method("POST").
		Header("Origin", origin).Header("Tauri-Invoke-Key", key).Header(port.DocumentHeader, announce(t, other, second)), []byte("5"))
	if err != nil {
		t.Fatal(err)
	}
	var shared string
	pending.UriSchemeProtocols["gouri"]("other", request, func(r http.Response[[]byte]) { shared = string(r.Body) })
	if shared != "5" {
		t.Fatalf("request of the second view: %q", shared)
	}
	calls = 0
	// Another document of the same view: the old one gets nothing, and nothing of it is left for the new one.
	path, id = getToken(), channel()
	generation++
	next := announce(t, pending, sender())
	for _, got := range []http.Response[[]byte]{ask(path, "POST"), ask("__ipc__/echo", "POST", "1"), fetch(id)} {
		if text := string(got.Body); got.Status == none || text == "12345" || text == big || calls != 1 {
			t.Fatalf("old document: %v %.80s, %d calls", got.Status, got.Body, calls)
		}
	}
	document = next
	if got := ask(path, "POST"); got.Status.Uint16() != 404 {
		t.Fatal("a stored response outlives its document")
	}
	if got := fetch(id); string(got.Body) == big {
		t.Fatal("a message of a channel outlives its document")
	}
	// What happens to the page while its command runs. Every request over the scheme gets an answer.
	during := func(change func(), answer any) (scheme http.Response[[]byte], message *port.InvokeResponse) {
		t.Helper()
		bindings.Bind("echo", func(context.Context, json.RawMessage) (any, error) { change(); return answer, nil })
		request, e := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/echo").Method("POST").Header("Origin", origin).
			Header("Tauri-Invoke-Key", key).Header("Tauri-Callback", "1").Header("Tauri-Error", "2").Header(ipc.HeaderIPCReqID, "id").
			Header("Content-Type", "application/json").Header(port.DocumentHeader, document), []byte("{}"))
		if e != nil {
			t.Fatal(e)
		}
		scheme.Status = none
		tauri.AdapterMoveForTest(w, "main")
		pending.UriSchemeProtocols["ipc"]("view", request, func(r http.Response[[]byte]) { scheme = r })
		h := http.NewHeaderMap()
		h.Insert(http.MustParseHeaderName(ipc.HeaderIPCReqID), http.MustHeaderValue("id"))
		tauri.AdapterMoveForTest(w, "main")
		w.OnMessage(port.InvokeRequest{Command: "echo", Sender: sender(), URL: u, InvokeKey: key, Headers: h, Body: port.ProtocolBody{Data: []byte("{}")}},
			func(_ port.Webview, _ string, r port.InvokeResponse, _, _ port.CallbackFn) { message = &r })
		return scheme, message
	}
	move := func() { tauri.AdapterMoveForTest(w, "next") }
	got, message := during(move, 1)
	if want := `{"id":"id","ok":true,"data":1}`; string(got.Body) != want || message == nil || message.Ok.JSON != want {
		t.Fatalf("the view moved to another window: %v %s, %+v", got.Status, got.Body, message)
	}
	if err := d.SetIPCPolicy(c, &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{Local: true, Windows: []string{"main", "next"}, AllowedCommands: []string{"echo"}}}}); err != nil {
		t.Fatal(err)
	}
	// The store has room for one of the two. It is read from the new window.
	_, message = during(move, json.RawMessage("12345"))
	var stored struct{ Token string }
	if err := json.Unmarshal([]byte(message.Ok.JSON), &stored); err != nil || stored.Token == "" {
		t.Fatalf("not stored: %s", message.Ok.JSON)
	}
	if got := ask("__ipc_res__/"+stored.Token, "POST"); string(got.Body) != "12345" {
		t.Fatalf("stored reply after the move: %v %s", got.Status, got.Body)
	}
	tauri.AdapterMoveForTest(w, "main")
	if got, message = during(func() { generation++ }, 1); got.Status.Uint16() != 403 || strings.Contains(string(got.Body), `"ok"`) || message != nil {
		t.Fatalf("the document ended: %v %s, %+v", got.Status, got.Body, message)
	}
	document = announce(t, pending, sender())
	bindings.Bind("echo", func(context.Context, json.RawMessage) (any, error) { return nil, context.Canceled })
	if got := ask("__ipc__/echo", "POST"); string(got.Body) != context.Canceled.Error() {
		t.Fatal("error text")
	}

	// What the bridge of Gouri does not send to __ipc__ takes the road of Tauri: calls with options or bytes, and large
	// ones. If the page loses the answer there, the repeat does not run the command again.
	for i, kind := range []string{"json", "bytes"} {
		runs := 0
		bindings.Bind("echo", func(context.Context, json.RawMessage) (any, error) { runs++; return runs, nil })
		id, callback := fmt.Sprintf("again_%d", i), 100+i
		body, contentType, payload := []byte(`{"json":"7"}`), "application/json", any(map[string]string{"json": "7"})
		if kind == "bytes" {
			body, contentType, payload = []byte{7}, "application/octet-stream", []int{7}
		}
		req, err := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/echo").Method("POST").Header("Origin", origin).
			Header("Content-Type", contentType).Header("Tauri-Invoke-Key", key).Header("Tauri-Callback", fmt.Sprint(callback)).Header("Tauri-Error", "2").
			Header(port.DocumentHeader, document).Header(ipc.HeaderIPCReqID, id).Header("X-Gouri-Args", kind), body)
		if err != nil {
			t.Fatal(err)
		}
		pending.UriSchemeProtocols["ipc"]("view", req, func(http.Response[[]byte]) {})
		raw, err := json.Marshal(map[string]any{
			"cmd": "echo", "callback": callback, "error": 2, "payload": payload, "__TAURI_INVOKE_KEY__": key, "__TAURI_DOCUMENT__": document,
			"options": map[string]any{"customProtocolIpcBlocked": true, "headers": map[string]string{ipc.HeaderIPCReqID: id, "X-Gouri-Args": kind}},
		})
		if err != nil {
			t.Fatal(err)
		}
		message, err := http.BuildRequest(http.NewRequestBuilder().URI(sender().URL).Extension(sender()), string(raw))
		if err != nil {
			t.Fatal(err)
		}
		fake.TakeLog()
		pending.IpcHandler(rt.DetachedWebview{Label: "view"}, message)
		if log := strings.Join(fake.TakeLog(), "\n"); runs != 1 || !strings.Contains(log, id) {
			t.Fatalf("%s: the command ran %d times, and the page heard %s", kind, runs, log)
		}
	}
}
