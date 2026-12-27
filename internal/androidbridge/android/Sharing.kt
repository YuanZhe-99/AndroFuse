package dev.mygo

import android.app.Notification
import android.app.RemoteInput
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.os.Process
import android.provider.Settings
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import org.json.JSONArray
import org.json.JSONObject

/** Exposes a current snapshot only while Android authorizes this listener. */
class AndroFuseNotices : NotificationListenerService() {
    override fun onListenerConnected() {
        current = this
        changed()
        StandbyRecovery.request(this)
    }
    override fun onListenerDisconnected() {
        if (current === this) {
            current = null
            changed()
        }
    }
    override fun onDestroy() {
        onListenerDisconnected()
        super.onDestroy()
    }

    override fun onNotificationPosted(sbn: StatusBarNotification) = changed(sbn)

    /** Some notification panels report a clearing gesture only to enabled notification listeners. */
    override fun onNotificationRemoved(sbn: StatusBarNotification, rankingMap: RankingMap, reason: Int) {
        if (current === this && sbn.user == Process.myUserHandle() && sbn.packageName == packageName &&
            sbn.id == AndroFuseStandbyService.NOTIFICATION_ID && sbn.notification.channelId == AndroFuseStandbyService.CHANNEL &&
            (reason == REASON_CANCEL || reason == REASON_CANCEL_ALL || reason == REASON_LISTENER_CANCEL || reason == REASON_LISTENER_CANCEL_ALL)) {
            AndroFuseStandbyService.noticeRemoved()
        }
        changed(sbn)
    }

    /** Send only an invalidation while a pinned desktop is explicitly subscribed. */
    private fun changed(entry: StatusBarNotification? = null) {
        if (subscriptions > 0 && (entry == null || current === this && entry.user == Process.myUserHandle() && entry.packageName != packageName)) {
            PluginHost.emit("androfusePower", "noticesChanged", true)
        }
    }

    companion object {
        @Volatile private var current: AndroFuseNotices? = null
        var subscriptions = 0

        /** Only text-capable replies are actionable. No arbitrary pending intents are exposed. */
        private fun replyAction(n: Notification) = n.actions?.firstOrNull { action ->
            action.actionIntent != null && action.remoteInputs?.any { it.allowFreeFormInput } == true &&
                (android.os.Build.VERSION.SDK_INT < 28 || action.semanticAction == Notification.Action.SEMANTIC_ACTION_REPLY) &&
                (android.os.Build.VERSION.SDK_INT < 31 || !action.isAuthenticationRequired)
        }

        /** Routes local system actions after the authenticated server checks the live permission. */
        fun share(ctx: Context, method: String, args: JSONObject): Any {
            val cb = ctx.getSystemService(ClipboardManager::class.java)
            when (method) {
                "noticeSettings" -> {
                    ctx.startActivity(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    return true
                }
                "readClipboard" -> return requireNotNull(cb.primaryClip?.getItemAt(0)?.text).toString().take(16384)
                "writeClipboard" -> {
                    cb.setPrimaryClip(ClipData.newPlainText("AndroFuse", args.getString("text")))
                    return true
                }
            }
            val service = requireNotNull(current)
            val notices = service.activeNotifications.filter {
                it.user == Process.myUserHandle() && it.packageName != ctx.packageName &&
                    it.notification.visibility != Notification.VISIBILITY_SECRET &&
                    it.notification.flags and Notification.FLAG_GROUP_SUMMARY == 0
            }.sortedByDescending { it.postTime }.take(100)
            if (method == "activeNotices") {
                val out = JSONArray()
                for (entry in notices) {
                    val n = entry.notification
                    val pm = ctx.packageManager
                    val label = runCatching { pm.getApplicationLabel(pm.getApplicationInfo(entry.packageName, 0)).toString() }.getOrDefault("")
                    out.put(JSONObject().put("id", entry.key + "@" + entry.postTime).put("package", entry.packageName)
                        .put("app_label", label).put("timestamp", entry.postTime)
                        .put("title", n.extras.getCharSequence(Notification.EXTRA_TITLE)?.toString().orEmpty().take(256))
                        .put("text", n.extras.getCharSequence(Notification.EXTRA_TEXT)?.toString().orEmpty().take(2048))
                        .put("can_reply", replyAction(n) != null))
                }
                return out
            }
            require(method == "replyNotice")
            val item = notices.single { it.key + "@" + it.postTime == args.getString("id") }
            val action = requireNotNull(replyAction(item.notification))
            val input = requireNotNull(action.remoteInputs).first { it.allowFreeFormInput }
            val intent = Intent()
            val result = Bundle().apply { putCharSequence(input.resultKey, args.getString("reply_text")) }
            RemoteInput.addResultsToIntent(arrayOf(input), intent, result)
            action.actionIntent.send(ctx, 0, intent)
            return true
        }
    }
}
