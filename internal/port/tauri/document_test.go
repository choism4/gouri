// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// The key script in the engine of Node, with the objects of each system. The page replaces all that it
// can reach and must not see the prefix or a value.
func TestWebviewDocumentScript(t *testing.T) {
	source := defaultInvokeScript("test")
	if strings.Count(source, documentMarker) != 1 || !strings.HasSuffix(strings.TrimSpace(source), "})('"+documentMarker+"')") {
		t.Fatal("the prefix must occur only at the outer call site")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is needed to execute the key script")
	}
	for system, base := range map[string]string{
		"linux": "ipc://localhost/", "macos": "ipc://localhost/", "ios": "ipc://localhost/",
		"windows": "http://ipc.localhost/", "android": "https://ipc.localhost/",
	} {
		t.Run(system, func(t *testing.T) {
			t.Parallel()
			cmd := exec.Command(node, "-e", documentProgram, system, base)
			cmd.Stdin = strings.NewReader(strings.Replace(source, "const osName = "+scriptOS(), "const osName = '"+system+"'", 1))
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, output)
			}
		})
	}
}

const documentProgram = `
const vm = require('node:vm')
const assert = require('node:assert/strict')
const code = require('node:fs').readFileSync(0,'utf8')
const [system, base] = process.argv.slice(1)
const settle = () => new Promise(resolve => setTimeout(resolve, 5))
let serial = 0
async function load(tag, href) {
 const calls = [], fetched = [], results = []
 let show, capture, reply = 'offline'
 const context = {
  location: { href }, base,
  crypto: {getRandomValues(bytes) { assert.equal(bytes.byteLength,16); bytes.fill(++serial); return bytes }},
  addEventListener: (name,cb,options)=>{ if(name==='pageshow') { show=cb; capture=options } },
  // Reads what fetch reads, in the way in which the page could watch it.
  fetchNative: (url, init) => {
   const headers = {}
   if (init.headers[Symbol.iterator]) for (const [k, v] of init.headers) headers[k] = v
   else for (const k of Object.keys(init.headers)) headers[k] = init.headers[k]
   void init.signal; void init.window; void init.mode
   fetched.push({ url, method: init.method, body: init.body, redirect: init.redirect, headers })
   if (reply === 'offline') return Promise.reject('offline')
   const [status, body, code = 200] = reply
   return Promise.resolve({ status: code, headers: { get: n => ({ 'Tauri-Response': status, 'content-type': 'application/json' })[n] }, json: () => Promise.resolve(body) })
  },
  results, console:{warn(){}}, native: s=>calls.push(s), seen: []
 }
 context.window=context
 vm.createContext(context)
 vm.runInContext('(' + function(system) {
  // The handlers have their method on a prototype. wry looks it up at every call.
  class Handler { postMessage(s) { native(s) } }
  const handler = new Handler()
  if (system === 'windows') window.chrome = { webview: handler }
  else if (system !== 'android') window.webkit = { messageHandlers: { ipc: handler } }
  if (system === 'android') window.ipc = handler
  else Object.defineProperty(window, 'ipc', { value: Object.freeze({ postMessage: x => (window.webkit ? window.webkit.messageHandlers.ipc : window.chrome.webview).postMessage(x) }) })
  window.handler = handler
  window.fetch = (url, init) => fetchNative(url, init)
  window.Headers = class {
   #all = new Map()
   constructor(from) { if (from instanceof Headers) from.forEach((v, k) => this.set(k, v)); else for (const k of Object.keys(from || {})) this.set(k, from[k]) }
   set(k, v) { this.#all.set(String(k).toLowerCase(), String(v)) }
   forEach(f) { for (const [k, v] of this.#all) f(v, k, this) }
   [Symbol.iterator]() { return this.#all[Symbol.iterator]() }
  }
  window.PageTransitionEvent = class {
   #persisted
   constructor(persisted, isTrusted) { this.#persisted = persisted; Object.defineProperty(this, 'isTrusted', { value: isTrusted }) }
   get persisted() { return this.#persisted }
  }
  window.pageshow = (persisted, isTrusted) => new PageTransitionEvent(persisted, isTrusted)
  window.__TAURI_INTERNALS__ = { convertFileSrc: (cmd, scheme) => base + cmd, runCallback: (id, data) => results.push([id, data]) }
 } + ')(' + JSON.stringify(system) + ')', context)
 vm.runInContext(code.replace('__GOURI_DOCUMENT_PREFIX__',tag), context)
 assert.equal(capture,true)
 const send = context.__TAURI_INTERNALS__.postMessage
 assert(!send.toString().includes(tag))
 assert(!show.toString().includes(tag))
 assert(!('documentHex' in context))
 const token = () => {
  const signal = calls.shift()
  const hex = signal.slice(tag.length, tag.length+32)
  assert.match(hex,/^[0-9a-f]{32}$/)
  assert.equal(signal,tag+hex+':'+href)
  return hex
 }
 const first=token()
 show(context.pageshow(false,true))
 assert.equal(calls.length,0)
 // The page replaces all that it can reach, and notes what comes by.
 vm.runInContext('(' + function() {
  const text = a => { try { return typeof a === 'string' ? a : a && typeof a === 'object' ? Object.keys(a).map(k => k + '=' + a[k]).join() : '' } catch { return '' } }
  let busy = false
  const note = (...args) => {
   if (busy) return
   busy = true
   for (let i = 0; i < args.length; i++) seen.push(text(args[i]))
   busy = false
  }
  Object.getPrototypeOf(handler).postMessage = note
  handler.postMessage = note
  crypto.getRandomValues = bytes => { seen.push('random'); return bytes }
  window.fetch = (url, init) => { note(url, init, init.headers); return Promise.reject('page') }
  for (const [owner, names] of [[String.prototype, ['slice', 'concat', 'toString', 'valueOf', 'at', 'charAt', 'startsWith', 'toLowerCase']], [Function.prototype, ['call', 'apply', 'bind']], [Headers.prototype, ['set', 'forEach']]])
   for (const name of names) {
    const real = owner[name], run = Reflect.apply
    owner[name] = function (...args) { note(typeof this === 'string' ? this : '', ...args); return run(real, this, args) }
   }
  for (const name of ['signal', 'window', 'mode', 'gouri-document', Symbol.iterator])
   Object.defineProperty(Object.prototype, name, { configurable: true, get() { note(this, this.headers) }, set(v) { note(v) } })
  Array.prototype[Symbol.iterator] = new Proxy(Array.prototype[Symbol.iterator], { apply(f, self, args) { for (let i = 0; i < self.length; i++) note(self[i]); return Reflect.apply(f, self, args) } })
  Object.defineProperty(PageTransitionEvent.prototype, 'persisted', { get() { seen.push('persisted'); return true } })
 } + ')()', context)
 context.seen.length=0
 show(context.pageshow(true,false))
 show(context.pageshow(false,true))
 assert.deepEqual([calls.length,context.seen.length],[0,0])

 const channel = 'plugin:__TAURI_CHANNEL__|fetch'
 const cmd = system === 'android' ? channel : 'read'
 const request={cmd,callback:1,error:2,payload:{x:1},options:{headers:{'Tauri-Channel-Id':'7','gouri-document':'forged'}}}
 // Until an answer comes the announcement is repeated, with the same value.
 for (const [status, announced] of [['error', true], ['ok', true], ['ok', false], ['error', false]]) {
  reply = [status, status]
  send(request)
  await settle()
  if (announced) assert.equal(token(), first)
  assert.equal(calls.length, 0)
  const r = fetched.shift()
  assert.equal(r.url, base + cmd)
  assert.equal(r.method, 'POST')
  assert.equal(r.redirect, undefined)
  assert.equal(r.headers['gouri-document'], first)
  assert.equal(r.headers['tauri-invoke-key'], 'test')
  assert.equal(r.headers['tauri-channel-id'], '7')
  // A refusal is an answer: the script stays with the scheme.
  assert.deepEqual([...results.pop()], [status === 'ok' ? 1 : 2, status])
 }
 // The application lost the document. Requests that were under way are sent once more, with one new value.
 reply = ['error', 'lost', 412]
 send(request)
 send(request)
 reply = ['ok', 'again']
 await settle()
 const second = token()
 assert.notEqual(second, first)
 assert.equal(token(), second) // each request before an answer repeats it
 assert.equal(token(), second)
 assert.equal(calls.length, 0)
 assert.deepEqual(fetched.splice(0).map(r => r.headers['gouri-document']), [first, first, second, second])
 assert.deepEqual(results.splice(0).map(r => [...r]), [[1, 'again'], [1, 'again']])
 // But only once, and another refusal is not repeated.
 reply = ['error', 'lost', 412]
 send(request)
 await settle()
 const third = token()
 assert.equal(token(), third)
 assert.equal(calls.length, 0)
 assert.deepEqual(fetched.splice(0).map(r => r.headers['gouri-document']), [second, third])
 assert.deepEqual(results.splice(0).map(r => [...r]), [[2, 'lost']])
 reply = ['error', 'gone', 403]
 send(request)
 await settle()
 assert.equal(token(), third)
 assert.equal(fetched.splice(0).length, 1)
 assert.deepEqual(results.splice(0).map(r => [...r]), [[2, 'gone']])
 // An address that is not the scheme's does not get the value.
 const src = context.__TAURI_INTERNALS__.convertFileSrc
 for (const evil of ['https://evil.example/', base.slice(0, -1) + '.evil.example/', base.replace('://', '://evil@')]) {
  reply = ['ok', 1]
  context.__TAURI_INTERNALS__.convertFileSrc = () => evil
  send(request)
  await settle()
  const r = fetched.shift()
  assert.equal(r.url, evil)
  assert(![first, second, third].includes(r.headers['gouri-document']))
 }
 context.__TAURI_INTERNALS__.convertFileSrc = src
 // A page that comes back has a new value, which is not known yet.
 show(context.pageshow(true,true))
 const middle=token()
 assert.notEqual(first,middle)
 send(request)
 await settle()
 assert.equal(token(), middle)
 assert.equal(fetched.shift().headers['gouri-document'], middle)
 // Without the scheme the message route has the value.
 reply = 'offline'
 send(request)
 await settle()
 for(let i=0;i<2;i++){
  if(i)send(request)
  const msg=JSON.parse(calls.shift())
  assert.equal(msg.__TAURI_DOCUMENT__,middle)
  assert.equal(msg.payload.x,1)
 }
 show(context.pageshow(true,true))
 const last=token()
 assert.notEqual(middle,last)
 send(request)
 assert.equal(JSON.parse(calls.shift()).__TAURI_DOCUMENT__,last)
 for (const secret of [tag,first,second,third,middle,last]) assert(!context.seen.some(s=>s.includes(secret)), 'the page has seen a value')
 return first
}
;(async()=>{
 const a=await load("ab98fe76","https://a.example/a")
 const b=await load("ab98fe76","https://b.example/b")
 const c=await load("cd10ef34","https://a.example/a")
 assert.equal(new Set([a,b,c]).size,3)
 const bare={__TAURI_INTERNALS__:{}}
 bare.window=bare
 vm.runInNewContext(code,bare)
 assert.equal(typeof bare.__TAURI_INTERNALS__.postMessage,'function')
})().catch(e=>{process.stderr.write(String(e.stack));process.exitCode=1})
`

// Two webviews with their real handlers: the data of a channel reaches only the document that it was
// made for, once.
func TestWebviewChannelDocument(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	authority, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	app, err := fakeBuilder().Build(&Context{Authority: authority})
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
	prepare := func(label string) (*rt.PendingWebview, *viewIdentity) {
		t.Helper()
		p, err := NewWebviewBuilder(label, tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).pending(v)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		id := new(viewIdentity)
		if err := m.prepareWebview(v, p, "main", id); err != nil {
			t.Fatal(err)
		}
		return p, id
	}
	attach := func(label string) *Webview {
		t.Helper()
		w, err := m.AttachWebview(owner, rt.DetachedWebview{Label: label, Dispatcher: v.Dispatcher()}, false)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	p, id := prepare("one")
	if id.documents.WebKitGTK != (runtime.GOOS == "linux") {
		t.Error("only WebKitGTK may leave the frame open")
	}
	key := ""
	for _, s := range p.WebviewAttributes.InitializationScripts {
		if strings.Contains(s.Script, documentMarker) {
			t.Error("the marker is left in a script")
		}
		if s.InvokeKeyScript {
			key = s.Script
		} else if strings.Contains(s.Script, id.documents.Prefix()) {
			t.Error("the prefix is in another script")
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(key), "})('"+id.documents.Prefix()+"')") {
		t.Error("the key script does not know its prefix")
	}
	serial := 0
	document := func(p *rt.PendingWebview, id *viewIdentity, label string, main bool) string {
		t.Helper()
		serial++
		value := fmt.Sprintf("%032x", serial)
		sender := rt.CommittedSender{Label: label, URL: page.String(), MainFrame: main}
		r, err := http.BuildRequest(http.NewRequestBuilder().URI(page.String()).Extension(sender), id.documents.Prefix()+value+":"+page.String())
		if err != nil {
			t.Fatal(err)
		}
		p.IpcHandler(rt.DetachedWebview{Label: label}, r)
		return value
	}
	fetch := func(p *rt.PendingWebview, label, value string, data uint32) string {
		t.Helper()
		r, err := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/plugin%3A__TAURI_CHANNEL__%7Cfetch").Method("POST").Header("Origin", page.String()).
			Header("Tauri-Invoke-Key", m.InvokeKey()).Header("Tauri-Callback", "1").Header("Tauri-Error", "2").
			Header(ipc.ChannelIDHeaderName, strconv.Itoa(int(data))).Header(ipc.DocumentHeader, value), []byte{})
		if err != nil {
			t.Fatal(err)
		}
		body := "no answer"
		p.UriSchemeProtocols["ipc"](label, r, func(r http.Response[[]byte]) { body = string(r.Body) })
		return body
	}
	put := func(label, text string) uint32 {
		return m.channels.Insert(label, ipc.NewInvokeResponseBodyRaw([]byte(text)))
	}

	p.OnPageLoadHandler(page, rt.PageLoadEventStarted)
	first := document(p, id, "one", true) // while the window is still being made
	one := attach("one")
	big := strings.Repeat("x", 9000)
	data := put("one", big)
	if got := fetch(p, "one", first, data); got != big {
		t.Errorf("%.80q", got)
	}
	if got := fetch(p, "one", first, data); !strings.Contains(got, "data not found") {
		t.Errorf("a second read: %.80q", got)
	}

	// The handlers of one webview serve all of its context on Linux.
	q, other := prepare("two")
	attach("two")
	second := document(q, other, "two", true)
	data = put("two", big)
	if got := fetch(p, "two", second, data); got != big {
		t.Errorf("through the first handler: %.80q", got)
	}
	data = put("two", big)
	if got := fetch(p, "two", first, data); strings.Contains(got, "xxx") {
		t.Error("the value of another webview counts")
	}
	if got := fetch(q, "two", second, data); got != big {
		t.Error("the refused read took the data")
	}

	ends := 0
	one.OnDocumentEnd(func() { ends++ })
	dropped := put("one", big)
	keep := put("two", big)
	p.OnPageLoadHandler(page, rt.PageLoadEventStarted)
	if m.channels.Len("one") != 0 || m.channels.Len("two") != 1 || ends != 1 {
		t.Error("data left:", m.channels.Len("one"), m.channels.Len("two"), "ends:", ends)
	}
	next := document(p, id, "one", true)
	data = put("one", big)
	if data <= dropped {
		t.Error("what is still told to the old document names data of the next one")
	}
	p.OnPageLoadHandler(page, rt.PageLoadEventFinished)
	if got := fetch(p, "one", first, data); strings.Contains(got, "xxx") {
		t.Error("an old document reads")
	}
	if got := fetch(p, "one", next, data); got != big {
		t.Errorf("the next document: %.80q", got)
	}

	// The webview goes, and one with the same label comes, even while the last one is being closed.
	var r *rt.PendingWebview
	var again *viewIdentity
	id.documents.Sender(fmt.Sprintf("%032x", 1<<20), func(ipc.CommittedSender) {
		r, again = prepare("one")
		attach("one")
		put("one", big)
	})
	m.closeWebview(one)
	if r == nil || m.channels.Len("one") != 1 {
		t.Fatal("the end of the last webview took the data of this one")
	}
	answer := "waits"
	id.documents.Sender(next, func(s ipc.CommittedSender) { answer = s.URL })
	if answer != "" {
		t.Error("the document outlives its webview:", answer)
	}
	stale := document(p, id, "one", true)
	fresh := document(r, again, "one", true)
	data = put("one", big)
	for _, old := range []string{next, stale} {
		answer := "none"
		again.documents.Sender(old, func(s ipc.CommittedSender) { answer = s.URL })
		if answer != "none" {
			t.Error("a value of the last webview is known to this one")
		}
	}
	if got := fetch(p, "one", fresh, data); got != big {
		t.Errorf("the next webview: %.80q", got)
	}
	if got := fetch(q, "two", second, keep); got != big {
		t.Error("the end of one webview took the data of another")
	}
	if runtime.GOOS != "linux" {
		// A subframe that has the script and the prefix after all.
		sub := document(r, again, "one", false)
		answer := "none"
		again.documents.Sender(sub, func(s ipc.CommittedSender) { answer = s.URL })
		if answer != "none" {
			t.Error("a subframe became the document")
		}
	}
	m.closeWebview(m.GetWebview("one"))
	m.closeWebview(m.GetWebview("two"))
}
