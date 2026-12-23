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
      return { id, ok: true, data }
    }
  }
}
new Function('window', '__TAURI_INVOKE_KEY__', '__DESKTOP_BASE__', '__DIRECT_LIMIT__', source)(window, key, base, 4096)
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
