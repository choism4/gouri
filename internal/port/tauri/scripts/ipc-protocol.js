// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

;(function (documentPrefix) {
  'use strict'
  /**
   * A runtime generated key to ensure an IPC call comes from an initialized frame.
   *
   * This is declared outside the `window.__TAURI_INVOKE__` definition to prevent
   * the key from being leaked by `window.__TAURI_INVOKE__.toString()`.
   */
  const __TAURI_INVOKE_KEY__ = __TEMPLATE_invoke_key__

  const processIpcMessage = __RAW_process_ipc_message_fn__
  const osName = __TEMPLATE_os_name__
  const fetchChannelDataCommand = __TEMPLATE_fetch_channel_data_command__
  // Not in Tauri: a document without an origin of its own, such as about:blank,
  // sends "Origin: null", which the protocol refuses. A message names its sender.
  let customProtocolIpcFailed = window.origin === 'null'
  const ipcBases = [
    'ipc://localhost/',
    'http://ipc.localhost/',
    'https://ipc.localhost/'
  ]

  // Not in Tauri: no system names the frame that sends a request to a custom
  // scheme, and WebKitGTK does not even name the one that posts a message.
  // This script runs in the main frame alone. It makes a private value for its
  // document, announces it over the message route, and adds it to what it sends
  // from then on.
  // Everything that sees the value is taken here, before the page can replace
  // it: the function of the native handler itself, not `window.ipc`, which
  // looks the native one up at every call.
  const create = Object.create
  const call = Function.prototype.call
  const slice = call.bind(String.prototype.slice)
  const address = window.location
  const nativeFetch = window.fetch && window.fetch.bind(window)
  const NativeHeaders = window.Headers
  const eachHeader = NativeHeaders && call.bind(NativeHeaders.prototype.forEach)
  let post, documentHex, announce, renew
  let documentKnown = false
  const handler =
    (window.webkit
      && window.webkit.messageHandlers
      && window.webkit.messageHandlers.ipc)
    || (window.chrome && window.chrome.webview)
    || window.ipc
  if (handler) {
    post = handler.postMessage.bind(handler)
    const persisted = call.bind(
      Object.getOwnPropertyDescriptor(
        PageTransitionEvent.prototype,
        'persisted'
      ).get
    )
    const fill = crypto.getRandomValues.bind(crypto)
    const bytes = new Uint8Array(16)
    const hex = '0123456789abcdef'
    renew = function () {
      fill(bytes)
      let value = ''
      for (let i = 0; i < 16; i++) {
        value += hex[bytes[i] >> 4] + hex[bytes[i] & 15]
      }
      documentHex = value
      documentKnown = false
      announce()
    }
    announce = function () {
      post(documentPrefix + documentHex + ':' + address.href)
    }
    // A document that comes back from the page cache has lost its value.
    // A page can dispatch a pageshow of its own, which is not trusted.
    // Neither isTrusted nor the address can be redefined by a page.
    window.addEventListener(
      'pageshow',
      function (event) {
        if (event.isTrusted && persisted(event)) renew()
      },
      true
    )
    renew()
  }

  // Sends a POST request to a custom scheme of the application, with the value
  // of the document. `base` must come from a script of the application and end
  // with a slash. The objects for fetch have no prototype, since the page could
  // give one a getter or an iterator that sees the value.
  function schemeFetch(base, path, body, headers, redirect, again) {
    const all = create(null)
    eachHeader(new NativeHeaders(headers), function (value, name) {
      all[name] = value
    })
    if (documentHex) {
      // The announcement can be refused while the navigation is not finished.
      if (!documentKnown) announce()
      all['gouri-document'] = documentHex
    }
    const init = create(null)
    init.method = 'POST'
    init.body = body
    init.headers = all
    if (redirect) init.redirect = redirect
    const sent = documentHex
    return nativeFetch(base + path, init).then(function (response) {
      // The application does not know this document, for example because it
      // was told about the navigation too late. Nothing has run, so the
      // request can be sent once more, with a value that is surely newer.
      if (response.status !== 412 || !sent || again) return response
      if (sent === documentHex) renew()
      return schemeFetch(base, path, body, headers, redirect, true)
    })
  }

  function ipcFetch(cmd, body, headers) {
    const url = window.__TAURI_INTERNALS__.convertFileSrc(cmd, 'ipc')
    for (let i = 0; i < 3; i++) {
      const base = ipcBases[i]
      if (slice(url, 0, base.length) === base) {
        return schemeFetch(base, slice(url, base.length), body, headers)
      }
    }
    // Not the address of this protocol, so it does not get the value.
    return nativeFetch(url, { method: 'POST', body, headers })
  }

  // on Android we never use it because Android does not have support to reading the request body
  const canUseCustomProtocol = osName !== 'android'

  function sendIpcMessage(message) {
    const { cmd, callback, error, payload, options } = message

    if (
      !customProtocolIpcFailed
      && (canUseCustomProtocol || cmd === fetchChannelDataCommand)
    ) {
      const { contentType, data } = processIpcMessage(payload)

      const headers = new Headers((options && options.headers) || {})
      headers.set('Content-Type', contentType)
      headers.set('Tauri-Callback', callback)
      headers.set('Tauri-Error', error)
      headers.set('Tauri-Invoke-Key', __TAURI_INVOKE_KEY__)

      ipcFetch(cmd, data, headers)
        .then((response) => {
          if (response.headers.get('Tauri-Response') === 'ok') {
            documentKnown = true
          }
          const callbackId =
            response.headers.get('Tauri-Response') === 'ok' ? callback : error
          // we need to split here because on Android the content-type gets duplicated
          switch ((response.headers.get('content-type') || '').split(',')[0]) {
            case 'application/json':
              return response.json().then((r) => [callbackId, r])
            case 'text/plain':
              return response.text().then((r) => [callbackId, r])
            default:
              return response.arrayBuffer().then((r) => [callbackId, r])
          }
        })
        .then(
          ([callbackId, data]) => {
            window.__TAURI_INTERNALS__.runCallback(callbackId, data)
          },
          (e) => {
            console.warn(
              'IPC custom protocol failed, Tauri will now use the postMessage interface instead',
              e
            )
            // failed to use the custom protocol IPC (either the webview blocked a custom protocol or it was a CSP error)
            // so we need to fallback to the postMessage interface
            customProtocolIpcFailed = true
            sendIpcMessage(message)
          }
        )
    } else {
      // otherwise use the postMessage interface
      const { data } = processIpcMessage({
        cmd,
        callback,
        error,
        options: {
          ...options,
          customProtocolIpcBlocked: customProtocolIpcFailed
        },
        payload,
        __TAURI_INVOKE_KEY__
      })
      // `window.ipc.postMessage` came from `tauri-runtime-wry` > `wry` [`with_ipc_handler`](https://github.com/tauri-apps/wry/blob/a0403b9e2f1ff9d73be7dce1184f058afcaa1d82/src/lib.rs#L1130)
      if (post) {
        // Keep the private value out of page-provided JSON serializers.
        post('{"__TAURI_DOCUMENT__":"' + documentHex + '",' + slice(data, 1))
      } else {
        window.ipc.postMessage(data)
      }
    }
  }

  Object.defineProperty(window.__TAURI_INTERNALS__, 'postMessage', {
    value: sendIpcMessage
  })
})('__GOURI_DOCUMENT_PREFIX__')
