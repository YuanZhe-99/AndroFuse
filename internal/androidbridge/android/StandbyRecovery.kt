package dev.mygo

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
import org.json.JSONObject

/** Recheck saved intent after an update, including upgrades from versions without a service flag. */
class StandbyRecovery : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        val result = goAsync()
        request(context) { result.finish() }
    }

    companion object {
        private val checking = AtomicBoolean()

        /** Avoid starting Go for an unrelated component bind. Go checks intent again before listening. */
        fun request(context: Context, done: () -> Unit = {}) {
            val app = context.applicationContext
            if (AndroFuseStandbyService.running || !checking.compareAndSet(false, true)) {
                done()
                return
            }
            Thread({
                try {
                    val file = File(app.filesDir, "AndroFuse/companion.json")
                    if (file.length() !in 1L..4_194_304L) return@Thread
                    val state = JSONObject(file.readText())
                    if (state.optBoolean("stopped") || !state.optBoolean("standby")) return@Thread
                    if ((state.optJSONArray("computers")?.length() ?: 0) == 0 && state.optJSONObject("mesh") == null) return@Thread
                    if (!AndroFuseStandbyService.running) {
                        app.startForegroundService(Intent(app, AndroFuseStandbyService::class.java))
                    }
                } catch (_: Exception) {
                    // Android may deny a background launch. A visible Activity can retry it.
                } finally {
                    checking.set(false)
                    done()
                }
            }, "standby-recovery").start()
        }
    }
}
