// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// One call of a page runs its command once, also if the page loses the answer. An engine breaks off the requests of a
// page when a navigation begins or the page calls window.stop(), and the command may have run by then.
//
// The key script runs in Node and its requests and messages go to the real handlers of a webview.
func TestACallRunsOnceWhenItsAnswerIsLost(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is needed to execute the key script")
	}
	for _, tc := range []struct {
		name, fate string
		finished   bool // the command has returned before the page loses the request
	}{
		{"the answer arrives", "ok", true},
		{"lost after the command", "lost", true},
		{"lost during the command", "lost", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			authority, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetLinux)
			if err != nil {
				t.Fatal(err)
			}
			runs := 0
			var running []ipc.InvokeResolver
			b, err := fakeBuilder().InvokeHandler(func(i ipc.Invoke) bool {
				runs++
				if tc.finished {
					_ = i.Resolver.ResolveJSON([]byte("1"))
				} else {
					running = append(running, i.Resolver)
				}
				return true
			})
			if err != nil {
				t.Fatal(err)
			}
			app, err := b.Build(&Context{Authority: authority})
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			owner, v, err := fakePair(app, "main", "main")
			if err != nil {
				t.Fatal(err)
			}
			m := v.manager()
			page, err := m.AppURL(false)
			if err != nil {
				t.Fatal(err)
			}
			p, err := NewWebviewBuilder("one", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).pending(v)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if err := m.prepareWebview(v, p, "main", new(viewIdentity)); err != nil {
				t.Fatal(err)
			}
			p.OnPageLoadHandler(page, rt.PageLoadEventStarted)
			if _, err := m.AttachWebview(owner, rt.DetachedWebview{Label: "one", Dispatcher: v.Dispatcher()}, false); err != nil {
				t.Fatal(err)
			}
			script := ""
			for _, s := range p.WebviewAttributes.InitializationScripts {
				if s.InvokeKeyScript {
					script = s.Script
				}
			}

			cmd := exec.Command(node, "-e", lostAnswerProgram, script, page.String())
			cmd.Stderr = os.Stderr
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var roads []string
			lines := bufio.NewScanner(out)
			for lines.Scan() {
				var sent struct {
					URL, Body string // no URL: a message
					Headers   map[string]string
				}
				if err := json.Unmarshal(lines.Bytes(), &sent); err != nil {
					t.Fatal(err)
				}
				if sent.URL == "" {
					if strings.HasPrefix(sent.Body, "{") {
						roads = append(roads, "message")
					}
					sender := rt.CommittedSender{Label: "one", URL: page.String(), MainFrame: true}
					r, err := http.BuildRequest(http.NewRequestBuilder().URI(page.String()).Extension(sender), sent.Body)
					if err != nil {
						t.Fatal(err)
					}
					p.IpcHandler(rt.DetachedWebview{Label: "one"}, r)
					continue
				}
				roads = append(roads, "request")
				request := http.NewRequestBuilder().URI(sent.URL).Method("POST").Header("Origin", page.String())
				for k, v := range sent.Headers {
					request = request.Header(k, v)
				}
				r, err := http.BuildRequest(request, []byte(sent.Body))
				if err != nil {
					t.Fatal(err)
				}
				p.UriSchemeProtocols["ipc"]("one", r, func(http.Response[[]byte]) {})
				if runs != 1 {
					t.Fatalf("the request ran the command %d times", runs)
				}
				if _, err := fmt.Fprintln(in, tc.fate); err != nil {
					t.Fatal(err)
				}
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			for _, r := range running {
				_ = r.ResolveJSON([]byte("1"))
			}
			if runs != 1 {
				t.Errorf("one call ran its command %d times, sent as %v", runs, roads)
			}
		})
	}
}

const lostAnswerProgram = `
const vm = require('node:vm')
const [code, href] = process.argv.slice(1)
const say = value => process.stdout.write(JSON.stringify(value) + '\n')
const handler = { postMessage: body => say({ body }) }
const context = {
 location: { href }, crypto, Headers, PageTransitionEvent: class { get persisted() { return false } }, console: { warn() {} }, addEventListener() {},
 webkit: { messageHandlers: { ipc: handler } }, ipc: handler,
 fetch: (url, init) => new Promise((resolve, reject) => {
  say({ url, body: init.body, headers: { ...init.headers } })
  process.stdin.once('data', fate => {
   process.stdin.unref()
   if (String(fate).trim() === 'ok') resolve(new Response('1', { headers: { 'Tauri-Response': 'ok', 'Content-Type': 'application/json' } }))
   else reject(new TypeError('Load failed'))
  })
 }),
 __TAURI_INTERNALS__: { convertFileSrc: cmd => 'ipc://localhost/' + cmd, runCallback() {} }
}
context.window = context
vm.runInNewContext(code, context)
context.__TAURI_INTERNALS__.postMessage({ cmd: 'save', callback: 1, error: 2, payload: {} })
`
