// Inserted into the marked transport closure before user scripts.
const gouriBase = __DESKTOP_BASE__
let gouriSequence = 0

function gouriUnwrap(reply, id) {
  if (!reply || reply.id !== id) throw new Error("Invalid IPC response")
  if (!reply.ok) throw new Error(reply.error)
  return gouriDecode(reply.data)
}

function gouriDecode(data) {
  if (data && typeof data.__gouri_binary_b64__ === 'string') {
    return Uint8Array.from(atob(data.__gouri_binary_b64__), c => c.charCodeAt(0)).buffer
  }
  return data
}

async function gouriRequest(path, body, id, stored, fallback) {
  const headers = { 'Tauri-Invoke-Key': __TAURI_INVOKE_KEY__ }
  if (stored) headers['X-Gouri-Response-Method'] = 'GET'
  let res
  try {
    res = await schemeFetch(gouriBase + '/', slice(path, 1), body, headers, 'error')
  } catch (error) {
    // As in the public bridge, retry transport failures only.
    if (fallback) return fallback()
    throw error
  }
  if (res.headers.get('X-Gouri-IPC-Status')) documentKnown = true
  if (!res.ok || res.headers.get('X-Gouri-IPC-Status') !== 'ok') throw new Error((await res.text()) || "IPC request refused")
  if (res.headers.get('X-Gouri-IPC-Binary') === '1') return res.arrayBuffer()
  const result = await res.json()
  if (res.headers.get('X-Gouri-IPC-Envelope') === '1') return gouriUnwrap(result, id)
  return gouriDecode(result)
}

Object.defineProperty(window, '__GOURI_INVOKE__', {
  value: async function (cmd, args, options) {
    if (typeof cmd !== 'string' || !cmd) throw new Error('ERR_INVALID_ARGS: command must be a non-empty string')
    if (ArrayBuffer.isView(args)) args = new Uint8Array(args.buffer, args.byteOffset, args.byteLength)
    if (cmd.startsWith('plugin:')) {
      const headers = new Headers(options && options.headers)
      headers.set('X-Gouri-Contract', '1')
      return window.__TAURI_INTERNALS__.invoke(cmd, args, { ...options, headers: Object.fromEntries(headers) })
        .catch(error => { throw error instanceof Error ? error : new Error(String(error)) })
    }
    const id = 'req_' + (++gouriSequence)
    const binary = args instanceof ArrayBuffer || ArrayBuffer.isView(args)
    const body = binary ? undefined : JSON.stringify(args)
    const path = '/__ipc__/' + encodeURIComponent(cmd) + '?id=' + id
    const message = async () => {
      const headers = new Headers(options && options.headers)
      headers.set('X-Gouri-Req-Id', id)
      // The native IPC encoder reserves top-level arrays for raw bytes.
      // Carry the public JSON text in a field so it is encoded only once.
      const payload = binary ? args : { json: body }
      headers.set('X-Gouri-Args', binary ? 'bytes' : 'json')
      let result
      try {
        result = await window.__TAURI_INTERNALS__.invoke(cmd, payload, { ...options, headers: Object.fromEntries(headers) })
      } catch (error) {
        throw error instanceof Error ? error : new Error(String(error))
      }
      if (result && result.id === id && typeof result.token === 'string') {
        return gouriRequest('/__ipc_res__/' + encodeURIComponent(result.token), undefined, id, true, async () => {
          const headers = { 'X-Gouri-Req-Id': id, 'X-Gouri-Args': 'receipt:' + result.token }
          return gouriUnwrap(await window.__TAURI_INTERNALS__.invoke(cmd, {}, { headers }), id)
        })
      }
      return gouriUnwrap(result, id)
    }
    if (!binary && !options && !cmd.includes('/') && cmd !== '.' && cmd !== '..' &&
        (gouriBase + path + '&a=' + encodeURIComponent(body || '')).length <= __DIRECT_LIMIT__) {
      return gouriRequest(path, body, id, false, message)
    }
    return message()
  }
})
