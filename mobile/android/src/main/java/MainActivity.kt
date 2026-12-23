// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Adapted from wry 0.57.4 WryActivity.kt and RustWebViewClient.kt.
// Only the local protocol, IPC and pause/resume are exercised.
package org.example.probe

import android.app.Activity
import android.os.Bundle
import android.util.Log
import android.webkit.*

const val PAGE = "http://tauri.localhost/"

class MainActivity : Activity() {
    private external fun probe(input: String): String
    private lateinit var view: WebView

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        System.loadLibrary("probe")
        Log.i("Probe", probe("callback"))
        view = WebView(this)
        view.settings.javaScriptEnabled = true
        view.webViewClient = object : WebViewClient() {
            override fun shouldInterceptRequest(v: WebView, req: WebResourceRequest) =
                WebResourceResponse("text/html", "utf-8",
                    (if (req.url.toString() == PAGE) probe("page") else "").byteInputStream())
        }
        Ipc(view) { message ->
            val reply = probe(message)
            if (reply.startsWith("{")) {
                runOnUiThread {
                    if (!isDestroyed) reply.lineSequence().forEach {
                        view.evaluateJavascript("receive($it)", null)
                    }
                }
            } else Log.i("Probe", reply)
        }
        setContentView(view)
        view.loadUrl(PAGE)
    }

    override fun onPause() {
        super.onPause()
        Log.i("Probe", probe("pause"))
        view.onPause()
    }

    override fun onResume() {
        super.onResume()
        Log.i("Probe", probe("resume"))
        view.onResume()
    }

    override fun onDestroy() {
        view.destroy()
        super.onDestroy()
    }
}
