package dev.mygo

import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
import org.json.JSONObject

/** Restore a live notice on dismissal or unblock. Only a package update can request a new service. */
class StandbyRecovery : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            AndroFuseStandbyService.DISMISSED -> AndroFuseStandbyService.noticeRemoved()
            NotificationManager.ACTION_APP_BLOCK_STATE_CHANGED, NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED -> {
                if (intent.action == NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED &&
                    intent.getStringExtra(NotificationManager.EXTRA_NOTIFICATION_CHANNEL_ID) != AndroFuseStandbyService.CHANNEL) return
                if (!intent.getBooleanExtra(NotificationManager.EXTRA_BLOCKED_STATE, true)) AndroFuseStandbyService.noticeRemoved()
            }
            Intent.ACTION_MY_PACKAGE_REPLACED -> {
                val result = goAsync()
                request(context) { result.finish() }
            }
        }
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
