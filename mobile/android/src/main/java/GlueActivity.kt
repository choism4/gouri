// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Adapted from wry 0.57.4 Rust.kt and WryActivity.kt for the standalone JNI test.
// K1 replaces the fixture declarations with the complete rendered Kotlin sources.
package org.example.probe

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.util.Log

object Rust {
    init { System.loadLibrary("probe") }
    @JvmStatic external fun onFirstActivityCreate()
    @JvmStatic external fun onCreate(activity: GlueActivity)
    @JvmStatic external fun onStart(activity: GlueActivity)
    @JvmStatic external fun onResume(activity: GlueActivity)
    @JvmStatic external fun onPause(activity: GlueActivity)
    @JvmStatic external fun onStop(activity: GlueActivity)
    @JvmStatic external fun onDestroy(activity: GlueActivity)
    @JvmStatic external fun onWindowFocusChanged(activity: GlueActivity, focus: Boolean)
    @JvmStatic external fun onLowMemory()
    @JvmStatic external fun onNewIntent(intent: Intent)
    @JvmStatic external fun testThread(activity: GlueActivity)
    @JvmStatic external fun testPanic()
    @JvmStatic external fun testReleased()
}

open class GlueActivity : Activity() {
    var id = 0
        private set

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        id = state?.getInt("__wryActivityId") ?: intent.getIntExtra("__wryActivityId", hashCode())
        Rust.onCreate(this)
        Rust.onFirstActivityCreate()
    }

    override fun onSaveInstanceState(state: Bundle) {
        super.onSaveInstanceState(state)
        state.putInt("__wryActivityId", id)
    }

    fun getAppClass(name: String): Class<*> = Class.forName(name)
    fun startActivity(cls: Class<*>): Int {
        val next = kotlin.random.Random.nextInt()
        startActivity(Intent(this, cls).putExtra("__wryActivityId", next))
        return next
    }

    override fun onStart() { super.onStart(); Rust.onStart(this) }
    override fun onResume() { super.onResume(); Rust.onResume(this) }
    override fun onPause() { super.onPause(); Rust.onPause(this) }
    override fun onStop() { super.onStop(); Rust.onStop(this) }
    override fun onDestroy() { super.onDestroy(); Rust.onDestroy(this) }
    override fun onLowMemory() { super.onLowMemory(); Rust.onLowMemory() }
    override fun onNewIntent(intent: Intent) { super.onNewIntent(intent); Rust.onNewIntent(intent) }
    override fun onWindowFocusChanged(focus: Boolean) {
        super.onWindowFocusChanged(focus)
        Rust.onWindowFocusChanged(this, focus)
    }
}

// Original test activity. A Java thread enters Go, which starts a native pthread.
class ExerciseActivity : GlueActivity() {
    private var round = 0
    private var started = false
    fun throwForTest(): Int = throw IllegalArgumentException("expected")

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        round = state?.getInt("round") ?: 0
    }

    override fun onSaveInstanceState(state: Bundle) {
        super.onSaveInstanceState(state)
        state.putInt("round", round + 1)
    }

    override fun onResume() {
        super.onResume()
        if (started) return
        started = true
        Thread {
            Rust.testThread(this)
            try {
                Rust.testPanic()
                error("missing panic mapping")
            } catch (e: IllegalStateException) {
                check(e.message == "Go callback panic")
                Log.i("A1", "panic-ok")
            }
            runOnUiThread { if (round < 5) recreate() else finish() }
        }.start()
    }

    override fun onDestroy() {
        super.onDestroy()
        if (isFinishing) Rust.testReleased()
    }
}
