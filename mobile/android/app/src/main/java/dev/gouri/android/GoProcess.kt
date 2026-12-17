package dev.gouri.android

import android.content.Context
import android.util.Log
import java.io.BufferedReader
import java.io.BufferedWriter
import java.io.File
import java.io.InputStreamReader
import java.io.OutputStreamWriter
import org.json.JSONObject

/**
 * Owns the Go core child process.
 *
 * The core is a CGO_ENABLED=0 Go PIE executable packaged as
 * jniLibs/<abi>/libgouri_core.so (see build-go.sh). nativeLibraryDir is the
 * one app-owned location modern Android allows exec from, provided the lib
 * is extracted to a real file (extractNativeLibs + legacy packaging).
 *
 * Wire protocol: newline-delimited JSON. stdin = host -> core,
 * stdout = core -> host, stderr = core logs (drained to Logcat).
 * See pkg/runtime/android/host.go for the message shapes.
 */
class GoProcess(
    context: Context,
    private val onMessage: (JSONObject) -> Unit,
    private val onExit: (Int) -> Unit,
) {
    private val process: Process
    private val writer: BufferedWriter
    private val writeLock = Any()

    @Volatile
    private var destroyed = false

    init {
        val core = File(context.applicationInfo.nativeLibraryDir, CORE_LIB)
        check(core.exists()) {
            "$CORE_LIB not found in ${core.parent}. Run build-go.sh before assembling the APK."
        }
        val builder = ProcessBuilder(core.absolutePath)
            .redirectErrorStream(false)
        builder.environment()["HOME"] = context.filesDir.absolutePath
        builder.environment()["TMPDIR"] = context.cacheDir.absolutePath
        process = builder.start()
        writer = BufferedWriter(OutputStreamWriter(process.outputStream, Charsets.UTF_8))

        Thread({ drainStdout() }, "gouri-core-stdout").apply { isDaemon = true }.start()
        Thread({ drainStderr() }, "gouri-core-stderr").apply { isDaemon = true }.start()
        Thread({
            val code = process.waitFor()
            if (!destroyed) {
                Log.e(TAG, "Go core exited unexpectedly with code $code")
                onExit(code)
            }
        }, "gouri-core-wait").apply { isDaemon = true }.start()
    }

    /** Sends one NDJSON message to the core. Safe from any thread. */
    fun send(message: JSONObject) {
        synchronized(writeLock) {
            try {
                writer.write(message.toString())
                writer.newLine()
                writer.flush()
            } catch (e: Exception) {
                Log.e(TAG, "failed to write to Go core", e)
            }
        }
    }

    fun sendLifecycle(event: String) {
        send(JSONObject().put("type", "lifecycle").put("event", event))
    }

    /** Forwards a bridge.js postMessage payload verbatim to the core. */
    fun sendInvoke(bridgePayload: String) {
        val payload = try {
            JSONObject(bridgePayload)
        } catch (e: Exception) {
            Log.e(TAG, "undecodable bridge payload", e)
            return
        }
        send(JSONObject().put("type", "invoke").put("payload", payload))
    }

    fun destroy() {
        destroyed = true
        try {
            sendLifecycle("destroy")
        } finally {
            // Give the core a moment to exit on its own, then force it.
            Thread {
                Thread.sleep(500)
                process.destroy()
            }.apply { isDaemon = true }.start()
        }
    }

    private fun drainStdout() {
        val reader = BufferedReader(InputStreamReader(process.inputStream, Charsets.UTF_8))
        try {
            while (true) {
                val line = reader.readLine() ?: break
                if (line.isBlank()) continue
                val message = try {
                    JSONObject(line)
                } catch (e: Exception) {
                    Log.e(TAG, "undecodable core message: $line", e)
                    continue
                }
                onMessage(message)
            }
        } catch (e: Exception) {
            if (!destroyed) Log.e(TAG, "core stdout reader failed", e)
        }
    }

    private fun drainStderr() {
        val reader = BufferedReader(InputStreamReader(process.errorStream, Charsets.UTF_8))
        try {
            while (true) {
                val line = reader.readLine() ?: break
                Log.i(TAG, "core: $line")
            }
        } catch (e: Exception) {
            if (!destroyed) Log.e(TAG, "core stderr reader failed", e)
        }
    }

    companion object {
        private const val TAG = "GouriAndroid"
        const val CORE_LIB = "libgouri_core.so"
    }
}
