// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Adapted from wry 0.57.4 Ipc.kt. Only the provider can attest frame and origin.
package {{package}}

import android.net.Uri
import android.util.Log
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

class Ipc(val webView: RustWebView, val webViewClient: RustWebViewClient) {
    init {
        val key = webView.id
        val allowed = ipcOrigin(key)?.lines()?.toSet().orEmpty()
        val unavailable = when {
            allowed.isEmpty() -> "no IPC handler or allowed origins"
            !WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER) ->
                "provider lacks WEB_MESSAGE_LISTENER"
            else -> null
        }
        if (unavailable != null) {
            if (warned.compareAndSet(false, true)) Log.w("wry", "window.ipc unavailable: $unavailable")
        } else {
            WebViewCompat.addWebMessageListener(webView, "ipc", allowed) { sourceView, message, origin, main, _ ->
                val sender = origin.toString().removeSuffix("/")
                if (sourceView !== webView || !main || origin.host == null || sender !in allowed) {
                    Log.w("wry", "IPC refused for frame or sender")
                    return@addWebMessageListener
                }
                val body = try { message.data } catch (_: IllegalStateException) { null }
                if (body != null) {
                    // The visible URL alone may describe a pending load. Take
                    // the committed history entry on the UI thread, before
                    // handing the immutable snapshot to the worker.
                    val url = webView.copyBackForwardList().currentItem?.url
                    val page = url?.let(Uri::parse)
                    if (url == null || page == null || webView.url != url ||
                        page.scheme != origin.scheme || page.host != origin.host || page.port != origin.port) {
                        Log.w("wry", "IPC refused for uncertain document")
                        return@addWebMessageListener
                    }
                    dispatcher.execute { Rust.ipc(key, url, body, origin.toString(), main) }
                } else Log.w("wry", "IPC refused for non-text message")
            }
        }
    }

    companion object {
        @JvmStatic external fun ipcOrigin(key: String): String?
        private val warned = AtomicBoolean(false)
        private val dispatcher = Executors.newSingleThreadExecutor()
    }

    {{class-extension}}
}
