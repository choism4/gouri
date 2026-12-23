package org.example.probe.a3

import android.content.Intent
import android.os.Bundle
import android.util.Log
import android.webkit.WebView

// The K1 fixture shares the APK with the standalone tao probes.
internal typealias BuildConfig = org.example.probe.BuildConfig

class ProbeActivity : WryActivity() {
    private external fun buildView()
    private var replaced = false
    private var waiting = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        replaced = savedInstanceState != null
        if (!replaced) buildView()
    }

    override fun onWebViewCreate(webView: WebView) {
        check(webView is RustWebView)
        Log.i("A3", "kotlin-view")
    }

    // Go posts this through the UI pipe after querying the WebView version.
    fun stepForTest() {
        check(mainLooper.isCurrentThread)
        window.decorView.postDelayed({
            when {
                intent.getBooleanExtra("child", false) -> finish()
                !replaced -> recreate()
                else -> {
                    waiting = true
                    startActivity(Intent(this, ProbeActivity::class.java).putExtra("child", true))
                }
            }
        }, 500)
    }

    override fun onResume() {
        super.onResume()
        if (waiting) window.decorView.postDelayed({ finish() }, 500)
    }
}
