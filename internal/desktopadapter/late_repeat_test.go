package desktopadapter_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	d "github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// latePage is a webview with its real handlers. Its page runs the key script in Node.
type latePage struct {
	t        *testing.T
	bindings *d.Bindings
	pending  *rt.PendingWebview
	script   string
	runs     int
}

const lateOrigin = "gouri://localhost"

func newLatePage(t *testing.T) *latePage {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is needed to execute the key script")
	}
	app, err := d.ConvertConfig(core.Config{}, d.Settings{AppScheme: true})
	if err != nil {
		t.Fatal(err)
	}
	authority, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	authority.AllowCommand("save", acl.LocalContext())
	authority.AllowCommand("dialog", acl.LocalContext())
	c := &tauri.Context{Config: app.Config, PackageInfo: app.Package, Authority: authority}
	policy := &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{Local: true, Windows: []string{"main"}, AllowedCommands: []string{"save", "dialog"}}}}
	// The page is the application's own because something answers for its scheme.
	b, err := d.Schemes{Handlers: map[string]d.SchemeHandler{"gouri": func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 404, nil, nil
	}}}.Connect(tauri.AdapterBuilderForTest(&runtimetest.Fake{}), c, app)
	if err != nil {
		t.Fatal(err)
	}
	if b, err = d.ConnectIPC(d.IPCOptions{Policy: policy})(b, c, app); err != nil {
		t.Fatal(err)
	}
	p := &latePage{t: t, bindings: d.NewBindings(d.BindingOptions{})}
	if b, err = p.bindings.Connect(b, c, app); err != nil {
		t.Fatal(err)
	}
	a, err := b.Build(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	dir := t.TempDir()
	attrs := rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: lateOrigin + "/"})
	attrs.DataDirectory = &dir
	if p.pending, err = rt.NewPendingWebview(attrs, "view"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.pending.Close)
	if _, err := tauri.AdapterPairForTest(a, p.pending); err != nil {
		t.Fatal(err)
	}
	for _, s := range p.pending.WebviewAttributes.InitializationScripts {
		if s.InvokeKeyScript {
			p.script = s.Script
		}
	}
	p.bindings.Bind("save", func(context.Context, json.RawMessage) (any, error) {
		p.runs++
		return p.runs, nil
	})
	return p
}

// call loads a document that calls save once with __GOURI_INVOKE__, and returns how that ended. lost runs when the
// command has answered the direct request, whose answer the page then loses. It is nil if the page gets every answer.
func (p *latePage) call(options string, lost func()) string {
	p.t.Helper()
	cmd := exec.Command("node", "-e", latePageProgram, p.script, lateOrigin+"/page", options)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		p.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		p.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	defer func() { _ = in.Close() }()
	result := ""
	for lines := bufio.NewScanner(out); lines.Scan(); {
		var sent struct {
			URL, Body, Result string
			Headers           map[string]string
		}
		if err := json.Unmarshal(lines.Bytes(), &sent); err != nil {
			p.t.Fatal(err)
		}
		switch {
		case sent.Result != "":
			result = sent.Result
		case sent.URL == "":
			sender := rt.CommittedSender{Label: "view", URL: lateOrigin + "/page", MainFrame: true}
			r, err := http.BuildRequest(http.NewRequestBuilder().URI(sender.URL).Extension(sender), sent.Body)
			if err != nil {
				p.t.Fatal(err)
			}
			p.pending.IpcHandler(rt.DetachedWebview{Label: "view"}, r)
		default:
			b := http.NewRequestBuilder().URI(sent.URL).Method("POST").Header("Origin", lateOrigin)
			for k, v := range sent.Headers {
				b = b.Header(k, v)
			}
			r, err := http.BuildRequest(b, []byte(sent.Body))
			if err != nil {
				p.t.Fatal(err)
			}
			scheme, _, _ := strings.Cut(sent.URL, ":")
			got := make(chan http.Response[[]byte], 1)
			p.pending.UriSchemeProtocols[scheme]("view", r, func(r http.Response[[]byte]) { got <- r })
			var res http.Response[[]byte]
			select {
			case res = <-got:
			case <-time.After(10 * time.Second):
				p.t.Fatal("no answer to", sent.URL)
			}
			answer := map[string]any{"url": sent.URL, "status": res.Status.Uint16(), "body": string(res.Body)}
			if strings.Contains(sent.URL, "/__ipc__/") && lost != nil {
				lost()
				answer = map[string]any{"url": sent.URL, "lost": true}
			} else {
				headers := map[string]string{}
				for _, h := range res.Headers.Iter() {
					headers[h.Name.String()] = string(h.Value.Bytes())
				}
				answer["headers"] = headers
			}
			if err := json.NewEncoder(in).Encode(answer); err != nil {
				p.t.Fatal(err)
			}
		}
	}
	return result
}

const latePageProgram = `
const vm = require('node:vm')
const [code, href, options, first] = process.argv.slice(1)
const say = value => process.stdout.write(JSON.stringify(value) + '\n')
const handler = { postMessage: body => say({ body }) }
const waiting = new Map()
require('node:readline').createInterface({ input: process.stdin }).on('line', line => {
 const a = JSON.parse(line)
 waiting.get(a.url)(a)
})
let callback = 0
const callbacks = new Map()
const register = f => { callbacks.set(++callback, f); return callback }
const internals = {
 convertFileSrc: cmd => 'ipc://localhost/' + cmd,
 runCallback: (id, data) => callbacks.get(id)(data),
 invoke: (cmd, payload = {}, options) => new Promise((resolve, reject) =>
  internals.postMessage({ cmd, callback: register(resolve), error: register(reject), payload, options }))
}
const context = {
 location: { href, protocol: 'gouri:', host: 'localhost', hostname: 'localhost', port: '', origin: 'gouri://localhost', pathname: '/page' }, URL, crypto, Headers, PageTransitionEvent: class { get persisted() { return false } }, console: { warn() {} }, addEventListener() {},
 webkit: { messageHandlers: { ipc: handler } }, ipc: handler, atob, Uint8Array, ArrayBuffer, Error, Object,
 fetch: async (url, init) => {
  const answer = new Promise(resolve => waiting.set(url, resolve))
  say({ url, body: init.body, headers: { ...init.headers } })
  const a = await answer
  if (a.lost) throw new TypeError('Load failed')
  return new Response(a.body, { status: a.status, headers: a.headers })
 },
 __TAURI_INTERNALS__: internals
}
context.window = context.self = context.top = context
vm.runInNewContext(code, context)
const firstDone = first ? context.__GOURI_INVOKE__(first).catch(() => {}) : Promise.resolve()
context.__GOURI_INVOKE__('save', { a: 1 }, options ? JSON.parse(options) : undefined)
 .then(v => 'ok ' + JSON.stringify(v), e => 'error ' + e.message)
 .then(async result => { await firstDone; say({ result }); process.exit() })
`

func (p *latePage) afterTheGracePeriod() {
	for deadline := time.Now().Add(30 * time.Second); p.bindings.HandoffsForTest(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Fatal("the call is still kept")
		}
	}
}

func TestALateRepeatDoesNotRunTheCommandAgain(t *testing.T) {
	p := newLatePage(t)
	if got := p.call("", nil); got != "ok 1" {
		t.Fatal(got)
	}
	if got := p.call("", func() {}); got != "ok 2" || p.runs != 2 {
		t.Fatalf("a repeat in time: %s, %d runs", got, p.runs)
	}
	got := p.call("", p.afterTheGracePeriod)
	if p.runs != 3 || !strings.HasPrefix(got, "error ") || !strings.Contains(got, "cannot be given again") {
		t.Fatalf("a late repeat: %s, %d runs instead of 3", got, p.runs)
	}

	// The next document counts its calls from one again. With options the call takes the road of the repeat.
	for i, options := range []string{"{}", ""} {
		if got, want := p.call(options, nil), fmt.Sprint("ok ", 4+i); got != want {
			t.Fatalf("a new call of the next document: %s, want %s", got, want)
		}
	}
}
