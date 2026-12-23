// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Adapted from wry 0.57.4 Ipc.kt. Only the provider can attest frame and origin.
package {{package}}

import android.net.Uri
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import java.util.concurrent.Executors

class Ipc(val webView: RustWebView, val webViewClient: RustWebViewClient) {
    init {
        val key = webView.id
        val allowed = ipcOrigin(key)
        if (allowed != null && WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            WebViewCompat.addWebMessageListener(webView, "ipc", setOf(allowed)) { _, message, origin, main, _ ->
                if (!main || origin.host == null || origin.toString().removeSuffix("/") != allowed)
                    return@addWebMessageListener
                val body = try { message.data } catch (_: IllegalStateException) { null }
                if (body != null) {
                    val page = webView.url?.let(Uri::parse)
                    val url = if (page != null && page.scheme == origin.scheme &&
                        page.host == origin.host && page.port == origin.port) page.toString() else "$allowed/"
                    dispatcher.execute { Rust.ipc(key, url, body, origin.toString(), main) }
                }
            }
        }
    }

    companion object {
        @JvmStatic external fun ipcOrigin(key: String): String?
        private val dispatcher = Executors.newSingleThreadExecutor()
    }

    {{class-extension}}
}
