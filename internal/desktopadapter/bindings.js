// Inserted into the marked transport closure before user scripts.
const gouriFetch = window.fetch.bind(window)
const gouriBase = __DESKTOP_BASE__
let gouriSequence = 0

function gouriUnwrap(reply, id) {
  if (!reply || reply.id !== id) throw new Error("Invalid IPC response")
  if (!reply.ok) throw new Error(reply.error)
  const data = reply.data
  if (data && typeof data.__gouri_binary_b64__ === 'string') {
    return Uint8Array.from(atob(data.__gouri_binary_b64__), c => c.charCodeAt(0)).buffer
  }
  return data
}

async function gouriRequest(path, body, id, stored) {
  const headers = { 'Tauri-Invoke-Key': __TAURI_INVOKE_KEY__ }
  if (stored) headers['X-Gouri-Response-Method'] = 'GET'
  const res = await gouriFetch(gouriBase + path, {
    method: 'POST', headers, body, redirect: 'error'
  })
  if (!res.ok || res.headers.get('X-Gouri-IPC-Status') !== 'ok') throw new Error(await res.text())
  if (res.headers.get('X-Gouri-IPC-Binary') === '1') return res.arrayBuffer()
  const result = await res.json()
  if (res.headers.get('X-Gouri-IPC-Envelope') === '1') return gouriUnwrap(result, id)
  return result
}

Object.defineProperty(window, '__GOURI_INVOKE__', {
  value: async function (cmd, args, options) {
    if (typeof cmd !== 'string' || !cmd) throw new Error('ERR_INVALID_ARGS: command must be a non-empty string')
    if (cmd.startsWith('plugin:')) return window.__TAURI_INTERNALS__.invoke(cmd, args, options)
    const id = 'req_' + (++gouriSequence)
    const binary = args instanceof ArrayBuffer || ArrayBuffer.isView(args)
    const body = binary ? undefined : JSON.stringify(args)
    const path = '/__ipc__/' + encodeURIComponent(cmd) + '?id=' + id
    if (!binary && !options && !cmd.includes('/') && cmd !== '.' && cmd !== '..' &&
        (gouriBase + path + '&a=' + encodeURIComponent(body || '')).length <= __DIRECT_LIMIT__) {
      return gouriRequest(path, body, id, false)
    }
    const headers = new Headers(options && options.headers)
    headers.set('X-Gouri-Req-Id', id)
    const result = await window.__TAURI_INTERNALS__.invoke(cmd, args, { ...options, headers: Object.fromEntries(headers) })
    if (result && result.id === id && typeof result.token === 'string') {
      return gouriRequest('/__ipc_res__/' + encodeURIComponent(result.token), undefined, id, true)
    }
    return gouriUnwrap(result, id)
  }
})
