package publicassets_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

// announce tells the app what the key script of a new document says, and returns its value.
func announce(t *testing.T, p *rt.PendingWebview, sender rt.CommittedSender) string {
	t.Helper()
	var prefix string
	for _, s := range p.WebviewAttributes.InitializationScripts {
		if s.InvokeKeyScript {
			prefix = s.Script[strings.LastIndex(s.Script, "})('")+4:]
			prefix, _, _ = strings.Cut(prefix, "'")
		}
	}
	if len(prefix) != 32 {
		t.Fatal("no prefix")
	}
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	value := hex.EncodeToString(raw)
	r, err := http.BuildRequest(http.NewRequestBuilder().URI(sender.URL).Extension(sender), prefix+value+":"+sender.URL)
	if err != nil {
		t.Fatal(err)
	}
	p.IpcHandler(rt.DetachedWebview{Label: sender.Label}, r)
	return value
}

func TestAdapterManagerPolicy(t *testing.T) {

	app, e := d.ConvertConfig(core.Config{}, d.Settings{})
	if e != nil {
		t.Fatal(e)
	}
	authority, e := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if e != nil {
		t.Fatal(e)
	}
	authority.AllowCommand("read", acl.LocalContext())
	c := &tauri.Context{Config: app.Config, PackageInfo: app.Package, Authority: authority}
	b, e := publicassets.Connect(publicassets.Options{Handler: func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, nil
	}})(tauri.AdapterBuilderForTest(&runtimetest.Fake{}), c, app)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	policy := &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{Windows: []string{"main"}, Local: true, AllowedCommands: []string{"read"}}}}
	b, e = d.ConnectIPC(d.IPCOptions{Policy: policy, InitScripts: []string{"user"}, DocumentContext: func(string, string) context.Context { return ctx }})(b, c, app)
	if e != nil {
		t.Fatal(e)
	}
	var calls []port.Invoke
	b, e = b.InvokeHandler(func(i port.Invoke) bool { calls = append(calls, i); return true })
	if e != nil {
		t.Fatal(e)
	}
	a, e := b.Build(c)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	attrs := rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: "gouri://localhost/"})
	dir := t.TempDir()
	attrs.DataDirectory = &dir
	pending, e := rt.NewPendingWebview(attrs, "view")
	if e != nil {
		t.Fatal(e)
	}
	defer pending.Close()
	w, e := tauri.AdapterPairForTest(a, pending)
	if e != nil {
		t.Fatal(e)
	}
	key := tauri.AdapterManagerForTest(a).InvokeKey()
	scripts := pending.WebviewAttributes.InitializationScripts
	marked := 0
	for _, s := range scripts {
		if s.InvokeKeyScript {
			marked++
			if !s.ForMainFrameOnly || !strings.Contains(s.Script, key) {
				t.Fatal("wrong key script")
			}
		} else if strings.Contains(s.Script, key) {
			t.Fatal("unmarked key script")
		}
	}
	if marked != 1 || scripts[len(scripts)-1].Script != "user" {
		t.Fatal("missing bootstrap")
	}
	origin := "gouri://localhost"
	if runtime.GOOS == "windows" {
		origin = "http://gouri.localhost"
	}
	u, _ := url.Parse(origin)
	sender := rt.CommittedSender{MainFrame: true, Label: "view", URL: origin + "/page", IsCurrent: func() bool { return true }}
	r := port.InvokeRequest{Sender: sender, URL: u, InvokeKey: key, Command: "read", Headers: http.NewHeaderMap()}
	document := announce(t, pending, sender)
	replies := 0
	reply := func(_ port.Webview, _ string, _ port.InvokeResponse, _, _ port.CallbackFn) { replies++ }
	var last http.Response[[]byte]
	send := func() {
		w.OnMessage(r, reply)
		req, err := http.BuildRequest(http.NewRequestBuilder().Method("POST").URI("ipc://localhost/read").Extension(sender).Header(port.DocumentHeader, document).Header("Origin", origin).Header("Tauri-Invoke-Key", key).Header("Tauri-Callback", "1").Header("Tauri-Error", "2"), []byte(nil))
		if err != nil {
			t.Fatal(err)
		}
		pending.UriSchemeProtocols["ipc"]("view", req, func(r http.Response[[]byte]) { last = r; replies++ })
	}
	send()
	if len(calls) != 2 || calls[0].Context == nil || ipc.PageURLFromContext(calls[0].Context) != sender.URL {
		t.Fatalf("handler context or calls (%d)", len(calls))
	}
	if err := d.SetIPCPolicy(c, &ipc.IPCPolicy{DefaultDeny: true}); err != nil {
		t.Fatal(err)
	}
	send()
	if len(calls) != 2 || replies != 2 {
		t.Fatalf("policy replacement: calls %d replies %d", len(calls), replies)
	}
	cancel()
	for _, call := range calls {
		_ = call.Resolver.ResolveAny(true)
	}
	// Only the request of the system gets an answer, and not the one of the command.
	if replies != 3 || last.Status.Uint16() != 403 {
		t.Fatal("cancelled document received a reply")
	}
}
