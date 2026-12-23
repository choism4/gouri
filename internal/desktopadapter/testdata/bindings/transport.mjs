// Headless execution of the SDK transport with synthetic native replies.
// Run with node transport.mjs from this directory.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'

const source = readFileSync(new URL('../../bindings.js', import.meta.url), 'utf8')
const key = randomUUID()
const calls = []
const base = 'gouri://localhost'
const window = {
  async fetch(url, { headers, method, body, redirect }) {
    assert.equal(headers['Tauri-Invoke-Key'] === key, true)
    assert.equal(method, 'POST')
    assert.equal(redirect, 'error')
    const u = new URL(url)
    assert.equal(u.host, 'localhost')
    calls.push(u.pathname)
    const ok = { 'X-Gouri-IPC-Status': 'ok' }
    if (u.pathname === '/__ipc_res__/ticket') {
      assert.equal(headers['X-Gouri-Response-Method'], 'GET')
      return new Response(new Uint8Array([0, 1, 255]), { headers: { ...ok, 'X-Gouri-IPC-Binary': '1' } })
    }
    if (u.pathname === '/__ipc__/fail') {
      return new Response('denied', { headers: { 'X-Gouri-IPC-Status': 'err' } })
    }
    return new Response(body, { headers: ok })
  },
  __TAURI_INTERNALS__: {
    async invoke(cmd, data, opts) {
      calls.push(cmd)
      const id = opts.headers['x-gouri-req-id']
      if (cmd === 'binary') return { id, token: 'ticket' }
      if (cmd === 'invalid') return { id: 'other', ok: true }
      return { id, ok: true, data: JSON.parse(data.json) }
    }
  }
}
// These two come from the port's key script, which the second half runs as a whole.
const prelude = `let documentKnown = false
const slice = (s, from) => s.slice(from)
const schemeFetch = (base, path, body, headers, redirect) => window.fetch(base + path, { method: 'POST', body, headers, redirect })
`
new Function('window', '__TAURI_INVOKE_KEY__', '__DESKTOP_BASE__', '__DIRECT_LIMIT__', prelude + source)(window, key, base, 4096)
const invoke = window.__GOURI_INVOKE__
assert.equal(String(invoke).includes(key), false)
assert.deepEqual(await invoke('echo', { x: '한' }), { x: '한' })
assert.deepEqual(await invoke('echo', [1, 2], { headers: { extra: 'value' } }), [1, 2])
await assert.rejects(invoke('fail', {}), /denied/)
await assert.rejects(invoke('invalid', {}, {}), /Invalid IPC response/)
assert.deepEqual([...new Uint8Array(await invoke('binary', new Uint8Array([1])))], [0, 1, 255])
const n = 4096 - (base + '/__ipc__/echo?id=req_6&a=%22%22').length
await invoke('echo', 'x'.repeat(n))
await invoke('echo', 'x'.repeat(n + 1))
assert.deepEqual(calls, ['/__ipc__/echo', 'echo', '/__ipc__/fail', 'invalid', 'binary', '/__ipc_res__/ticket', '/__ipc__/echo', 'echo'])

// Exercise the same core, callback registry and payload encoder as the page.
// Only fetch and the native message endpoint are simulated.
const script = name => readFileSync(new URL('../../../port/tauri/scripts/' + name + '.js', import.meta.url), 'utf8')
const seen = []
const prefix = 'f'.repeat(32)
let announced, announcements = 0
globalThis.PageTransitionEvent = class { get persisted() { return false } }
const page = {
  crypto: globalThis.crypto,
  Headers,
  addEventListener() {},
  location: new URL(base),
  __TAURI_INTERNALS__: {},
  ipc: { postMessage(text) {
    if (text.startsWith(prefix)) {
      announced = text.slice(32, 64)
      announcements++
      assert.equal(text, prefix + announced + ':' + page.location.href)
      return
    }
    const request = JSON.parse(text)
    assert.equal(request.__TAURI_DOCUMENT__, announced)
    seen.push(['message', request.payload.json])
    const id = request.options.headers['x-gouri-req-id']
    page.__TAURI_INTERNALS__.runCallback(request.callback, { id, ok: true, data: 'posted' })
  }},
  async fetch(url, init) {
    assert.match(announced, /^[0-9a-f]{32}$/)
    assert.equal(new Headers(init.headers).get('gouri-document'), announced)
    if (blocked) throw new TypeError('network unavailable')
    if (unknown > 0) {
      unknown--
      refused.push(announced)
      return new Response(null, { status: 412 })
    }
    if (url.startsWith('ipc:')) {
      const h = new Headers(init.headers)
      assert.equal(h.get('x-gouri-args'), 'json')
      assert.equal(h.get('content-type'), 'application/json')
      seen.push(['scheme', JSON.parse(init.body).json])
      const denied = url.endsWith('/deny')
      return new Response(JSON.stringify(denied ? 'Command deny not allowed by ACL' :
        { id: h.get('x-gouri-req-id'), ok: true, data: 'sent' }),
        { headers: { 'Tauri-Response': denied ? 'error' : 'ok', 'content-type': 'application/json' } })
    }
    if (bare) return new Response('from somebody else')
    if (url.includes('/deny?')) return new Response('Command deny not allowed by ACL', { headers: { 'X-Gouri-IPC-Status': 'err' } })
    if (url.includes('/legacy?')) return new Response('{"__gouri_binary_b64__":"AQI="}', { headers: { 'X-Gouri-IPC-Status': 'ok' } })
    seen.push(['direct', init.body])
    return new Response('"sent"', { headers: { 'X-Gouri-IPC-Status': 'ok' } })
  }
}
let blocked = false, unknown = 0, bare = false
const refused = []
function load(text) {
  new Function('window', 'globalThis', 'fetch', 'console', text)(page, page, page.fetch, { warn() {} })
}
load(script('core').replaceAll('__TEMPLATE_os_name__', '"macos"').replaceAll('__TEMPLATE_protocol_scheme__', '"http"'))
load(script('ipc-protocol')
  .replace('__GOURI_DOCUMENT_PREFIX__', prefix)
  .replace('__TEMPLATE_invoke_key__', JSON.stringify(key))
  .replace('__TEMPLATE_os_name__', '"macos"')
  .replace('__TEMPLATE_fetch_channel_data_command__', '"channel"')
  .replace('__RAW_process_ipc_message_fn__', () => script('process-ipc-message-fn').replace(/^\/\/.*$/gm, '').trim())
  .replace('const processIpcMessage =', () => source.replaceAll('__DIRECT_LIMIT__', '4096')
    .replaceAll('__DESKTOP_BASE__', JSON.stringify(base)) + '\nconst processIpcMessage ='))
page.__TAURI_INTERNALS__.ipc = page.__TAURI_INTERNALS__.postMessage
const call = page.__GOURI_INVOKE__
// An answer without the status of the application says nothing about the document.
bare = true
for (const count of [2, 3]) {
  await assert.rejects(call('echo', 1), { name: 'Error', message: 'from somebody else' })
  assert.equal(announcements, count)
}
bare = false
// Direct requests alone also show that the document is known, so it is not announced any more.
for (const count of [4, 4]) {
  await call('echo', 1)
  assert.equal(announcements, count)
  seen.pop()
}
for (const args of [['a', 'b'], { bytes: new Uint8Array([2]), map: new Map([['a', 1]]) }, undefined]) {
  for (const options of [undefined, { headers: { test: '1' } }]) {
    assert.equal(await call('echo', args, options), 'sent')
    assert.deepEqual(seen.pop(), [options ? 'scheme' : 'direct', JSON.stringify(args)])
  }
}
// An unknown document gets one more try with a new value, and no message for the same call.
unknown = 1
assert.equal(await call('echo', 1), 'sent')
assert.deepEqual(seen.splice(0), [['direct', '1']])
assert.notEqual(announced, refused[0])
unknown = 2
await assert.rejects(call('echo', 1), { name: 'Error', message: 'IPC request refused' })
assert.deepEqual([seen.length, unknown, refused.length], [0, 0, 3])
const big = ['one', 'x'.repeat(5000)]
await call('echo', big)
assert.deepEqual(seen.pop(), ['scheme', JSON.stringify(big)])
for (const args of [[], big]) await assert.rejects(call('deny', args), { name: 'Error', message: 'Command deny not allowed by ACL' })
assert.deepEqual([...new Uint8Array(await call('legacy'))], [1, 2])
assert.deepEqual(seen.pop(), ["scheme", JSON.stringify(big)])
blocked = true
assert.equal(await call('echo', ['a', 'b']), 'posted')
assert.deepEqual(seen, [['message', '["a","b"]']])
