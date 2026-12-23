// The same K1 lifecycle and UI pipe as the recreation exercise.
package org.example.probe

import android.os.Bundle
import android.util.Log
import org.example.probe.a3.WryActivity

class MainActivity : WryActivity() {
    private external fun probe(input: String): String
    private external fun buildPage()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Log.i("Probe", probe("callback"))
        if (savedInstanceState == null) buildPage()
    }
}
