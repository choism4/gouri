package dev.gouri.android

import android.annotation.SuppressLint
import android.app.Activity
import android.graphics.Bitmap
import android.os.Bundle
import android.util.Log
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import java.io.FileNotFoundException
import org.json.JSONObject

/**
 * Minimal Gouri Android host: one Activity, one WebView, one Go core
 * child process.
 *
 * - Frontend assets are served from the APK at https://gouri.localhost/
 *   (an origin pkg/ipc already treats as local, like Tauri's
 *   http://tauri.localhost on Android).
 * - The JS bridge is the desktop bridge.js, unmodified. It postMessages to
 *   window.webkit.messageHandlers.gouri; [SHIM_JS] maps that onto the
 *   @JavascriptInterface below, which forwards to the Go core.
 * - The core sends its init scripts (bridge + user scripts) in the "ready"
 *   message; the frontend is only loaded after that arrives, so injection
 *   cannot lose the race against first paint. Injection happens in
 *   onPageStarted, which is still later than a true document-start script:
 *   frontend code must wait for window.__GOURI_INTERNALS__ before invoking
 *   (the bundled index.html shows the pattern). androidx.webkit's
 *   addDocumentStartJavaScript removes this caveat; see README.
 */
class MainActivity : Activity() {

    private lateinit var webView: WebView
    private var core: GoProcess? = null
    private var initScripts: List<String> = emptyList()
    private var frontendLoaded = false

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        webView = WebView(this)
        setContentView(webView)
        webView.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            // Assets come through shouldInterceptRequest, never file://.
            allowFileAccess = false
            allowContentAccess = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
        }
        webView.webViewClient = AssetWebViewClient()
        webView.addJavascriptInterface(Bridge(), JS_INTERFACE_NAME)

        core = try {
            GoProcess(
                context = this,
                onMessage = ::onCoreMessage,
                onExit = { code ->
                    // Scaffold policy: surface, don't auto-restart. A restart
                    // loop would hide a crashing core from the developer.
                    Log.e(TAG, "Go core exited (code $code); invoke calls will fail")
                },
            )
        } catch (e: Exception) {
            Log.e(TAG, "failed to start Go core", e)
            // Still load the frontend so the failure is visible in-app
            // instead of a blank screen; invoke will reject.
            loadFrontend()
            null
        }
    }

    override fun onResume() {
        super.onResume()
        core?.sendLifecycle("resume")
    }

    override fun onPause() {
        core?.sendLifecycle("pause")
        super.onPause()
    }

    override fun onDestroy() {
        core?.destroy()
        core = null
        webView.destroy()
        super.onDestroy()
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        if (webView.canGoBack()) webView.goBack() else super.onBackPressed()
    }

    // ---- core -> host ----------------------------------------------------

    private fun onCoreMessage(message: JSONObject) {
        when (message.optString("type")) {
            "ready" -> {
                val scripts = message.optJSONArray("initScripts")
                initScripts = buildList {
                    if (scripts != null) {
                        for (i in 0 until scripts.length()) add(scripts.optString(i))
                    }
                }
                runOnUiThread { loadFrontend() }
            }
            "eval" -> {
                val js = message.optString("js")
                if (js.isNotEmpty()) {
                    webView.post { webView.evaluateJavascript(js, null) }
                }
            }
            "window" -> runOnUiThread {
                when (message.optString("action")) {
                    "setTitle" -> title = message.optString("title")
                    "loadUrl" -> webView.loadUrl(message.optString("url"))
                    "close" -> finish()
                }
            }
            "pong" -> Log.d(TAG, "core pong")
            else -> Log.w(TAG, "unknown core message: $message")
        }
    }

    private fun loadFrontend() {
        if (frontendLoaded) return
        frontendLoaded = true
        webView.loadUrl("$ORIGIN/index.html")
    }

    // ---- JS -> core ------------------------------------------------------

    inner class Bridge {
        /**
         * The one JavascriptInterface method. Receives the exact JSON
         * string bridge.js postMessages on desktop and forwards it to the
         * Go core; the reply comes back as an "eval" resolve call.
         * Called on a WebView binder thread, not the UI thread.
         */
        @JavascriptInterface
        fun postMessage(payload: String) {
            val process = core
            if (process == null) {
                Log.e(TAG, "invoke dropped: Go core is not running")
                return
            }
            process.sendInvoke(payload)
        }
    }

    // ---- asset serving + script injection --------------------------------

    private inner class AssetWebViewClient : WebViewClient() {
        override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {
            super.onPageStarted(view, url, favicon)
            if (url.startsWith(ORIGIN)) {
                view.evaluateJavascript(SHIM_JS, null)
                for (script in initScripts) {
                    view.evaluateJavascript(script, null)
                }
            }
        }

        override fun shouldInterceptRequest(
            view: WebView,
            request: WebResourceRequest,
        ): WebResourceResponse? {
            val url = request.url
            if (url.host != ASSET_HOST) return null // let the WebView handle it
            var path = url.path?.removePrefix("/") ?: ""
            if (path.isEmpty()) path = "index.html"
            // No directory traversal out of assets/.
            if (path.contains("..")) return notFound()
            return try {
                val stream = assets.open(path)
                WebResourceResponse(mimeType(path), "utf-8", stream)
            } catch (e: FileNotFoundException) {
                // SPA fallback: unknown extensionless paths get index.html.
                if (!path.substringAfterLast('/').contains('.')) {
                    try {
                        return WebResourceResponse(
                            "text/html", "utf-8", assets.open("index.html")
                        )
                    } catch (ignored: FileNotFoundException) {
                        // fall through to 404
                    }
                }
                notFound()
            }
        }

        private fun notFound(): WebResourceResponse =
            WebResourceResponse(
                "text/plain", "utf-8", 404, "Not Found",
                emptyMap(), "not found".byteInputStream(),
            )

        private fun mimeType(path: String): String =
            when (path.substringAfterLast('.', "").lowercase()) {
                "html" -> "text/html"
                "js", "mjs" -> "text/javascript"
                "css" -> "text/css"
                "json" -> "application/json"
                "svg" -> "image/svg+xml"
                "png" -> "image/png"
                "jpg", "jpeg" -> "image/jpeg"
                "gif" -> "image/gif"
                "webp" -> "image/webp"
                "ico" -> "image/x-icon"
                "woff" -> "font/woff"
                "woff2" -> "font/woff2"
                "wasm" -> "application/wasm"
                "txt" -> "text/plain"
                else -> "application/octet-stream"
            }
    }

    companion object {
        private const val TAG = "GouriAndroid"
        private const val ASSET_HOST = "gouri.localhost"
        private const val ORIGIN = "https://gouri.localhost"
        private const val JS_INTERFACE_NAME = "GouriAndroid"

        // Maps the desktop WKWebView transport onto the Android
        // JavascriptInterface so bridge.js runs unmodified.
        private const val SHIM_JS = """
            window.__GOURI_WINDOW_LABEL__ = "main";
            window.webkit = window.webkit || {};
            window.webkit.messageHandlers = window.webkit.messageHandlers || {};
            window.webkit.messageHandlers.gouri = {
              postMessage: function (s) { GouriAndroid.postMessage(s); }
            };
        """
    }
}
