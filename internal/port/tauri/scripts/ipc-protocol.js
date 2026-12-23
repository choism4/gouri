// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

;(function (readyPrefix) {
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
  let customProtocolIpcFailed = false

  // WebKitGTK does not identify the document that posted a message.
  // Bind this installation and all its messages to one private value.
  // Everything that sees the value is taken here, before the page can replace
  // it: the function of the native handler itself, not `window.ipc`, which
  // looks the native one up at every call. A web view without the handler has
  // no message route.
  let gtkPost, announceDocument, documentHex, slice
  const handlers = window.webkit && window.webkit.messageHandlers
  const handler = osName === 'linux' && handlers && handlers.ipc
  if (handler) {
    gtkPost = handler.postMessage.bind(handler)
    const call = Function.prototype.call
    slice = call.bind(String.prototype.slice)
    const persisted = call.bind(
      Object.getOwnPropertyDescriptor(
        PageTransitionEvent.prototype,
        'persisted'
      ).get
    )
    const fill = crypto.getRandomValues.bind(crypto)
    const bytes = new Uint8Array(16)
    const hex = '0123456789abcdef'
    const address = window.location
    announceDocument = function () {
      fill(bytes)
      let value = ''
      for (let i = 0; i < 16; i++) {
        value += hex[bytes[i] >> 4] + hex[bytes[i] & 15]
      }
      documentHex = value
      gtkPost(readyPrefix + value + ':' + address.href)
    }
    // A page can dispatch a pageshow of its own, which is not trusted.
    // Neither isTrusted nor the address can be redefined by a page.
    window.addEventListener(
      'pageshow',
      function (event) {
        if (event.isTrusted && persisted(event)) announceDocument()
      },
      true
    )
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

      fetch(window.__TAURI_INTERNALS__.convertFileSrc(cmd, 'ipc'), {
        method: 'POST',
        body: data,
        headers
      })
        .then((response) => {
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
      if (gtkPost) {
        // Keep the private value out of page-provided JSON serializers.
        gtkPost('{"__TAURI_DOCUMENT__":"' + documentHex + '",' + slice(data, 1))
      } else {
        window.ipc.postMessage(data)
      }
    }
  }

  Object.defineProperty(window.__TAURI_INTERNALS__, 'postMessage', {
    value: sendIpcMessage
  })
  if (announceDocument) announceDocument()
})('__GOURI_GTK_READY_PREFIX__')
