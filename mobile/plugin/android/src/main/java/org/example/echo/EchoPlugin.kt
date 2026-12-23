package org.example.echo

import android.app.Activity
import android.webkit.WebView
import app.tauri.PermissionState
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.Permission
import app.tauri.annotation.PermissionCallback
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Channel
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin

@InvokeArg
class EchoArgs {
    var value: String = ""
    var count: Int = 0
}

@InvokeArg
class DelayedArgs {
    var value: String = ""
    var delayMs: Long = 200
}

@InvokeArg
class ChannelArgs {
    lateinit var onData: Channel
    var size: Int = 0
}

@InvokeArg
class EchoConfig {
    var greeting: String = "missing"
}

@TauriPlugin(
    permissions = [
        Permission(strings = [], alias = "sample")
    ]
)
class EchoPlugin(private val activity: Activity) : Plugin(activity) {
    private var loadedGreeting: String = "unloaded"

    override fun load(webView: WebView) {
        loadedGreeting = getConfig(EchoConfig::class.java).greeting
    }

    @Command
    fun ping(invoke: Invoke) {
        val args = invoke.parseArgs(EchoArgs::class.java)
        val ret = JSObject()
        ret.put("value", args.value)
        ret.put("count", args.count)
        invoke.resolve(ret)
    }

    @Command
    fun fail(invoke: Invoke) {
        val data = JSObject()
        data.put("reason", "test")
        invoke.reject("rejected-by-plugin", "E_SAMPLE", data)
    }

    @Command
    fun delayed(invoke: Invoke) {
        val args = invoke.parseArgs(DelayedArgs::class.java)
        Thread {
            try {
                Thread.sleep(args.delayMs)
            } catch (_: InterruptedException) {
            }
            val ret = JSObject()
            ret.put("value", args.value)
            ret.put("delayed", true)
            invoke.resolve(ret)
        }.start()
    }

    @Command
    fun emitEvents(invoke: Invoke) {
        for (i in 1..3) {
            val payload = JSObject()
            payload.put("seq", i)
            trigger("seq", payload)
        }
        val ret = JSObject()
        ret.put("sent", 3)
        invoke.resolve(ret)
    }

    @Command
    fun sendLarge(invoke: Invoke) {
        val args = invoke.parseArgs(ChannelArgs::class.java)
        val chunk = JSObject()
        chunk.put("payload", "x".repeat(args.size))
        chunk.put("len", args.size)
        args.onData.send(chunk)
        val ret = JSObject()
        ret.put("sent", args.size)
        invoke.resolve(ret)
    }

    @Command
    fun config(invoke: Invoke) {
        val ret = JSObject()
        ret.put("greeting", loadedGreeting)
        invoke.resolve(ret)
    }

    @Command
    @PermissionCallback
    override fun checkPermissions(invoke: Invoke) {
        val ret = JSObject()
        ret.put("sample", PermissionState.GRANTED.toString())
        invoke.resolve(ret)
    }

    @Command
    override fun requestPermissions(invoke: Invoke) {
        val ret = JSObject()
        ret.put("sample", PermissionState.GRANTED.toString())
        invoke.resolve(ret)
    }
}
