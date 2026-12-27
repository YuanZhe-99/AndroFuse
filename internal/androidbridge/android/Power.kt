// Companion power control for AndroFuse (PLAN §9.1-3), compiled into the app by `mygo build`
// from internal/androidbridge/mygo-plugin.json. Go reaches it as mygo.Native("androfusePower").
//
// Rules it enforces:
//  - Standby (a foreground service that keeps the Companion reachable in the background) runs only
//    while the user has switched it on, with one quiet connection notification.
//  - The partial wake lock and Wi-Fi lock are an "activity lease" held only while a transfer is
//    active; each acquire carries a hard timeout so a lost release can never drain the battery.
//  - Network changes arrive as events (ConnectivityManager.NetworkCallback), never by polling.

package dev.mygo

import android.app.Application
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.database.ContentObserver
import androidx.lifecycle.Lifecycle
import android.os.BatteryManager
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import java.io.File
import java.io.FileInputStream
import java.net.Inet4Address
import java.net.InetAddress
import java.net.NetworkInterface
import java.security.MessageDigest
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit
import org.json.JSONObject

/** Plugin entry point; methods run on the UI thread. */
class AndroFusePowerPlugin : MyGoPlugin {
    companion object {
        private const val CHANNEL_PAIR = "androfuse_pair"
        private const val NOTIFICATION_ID_PAIR = 0x4147
    }

    private var wakeLock: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null
    private val activeHandler = Handler(Looper.getMainLooper())
    private var activeGeneration = 0L
    private var activeExpiry: Runnable? = null
    private var netCallback: ConnectivityManager.NetworkCallback? = null
    private val bridgeLock = Any()
    private var bridgeClient: MyGoBridgeClient? = null
    @Volatile private var bridgeGeneration = 0L
    private val bridgeOpens = ThreadPoolExecutor(
        1, 1, 30L, TimeUnit.SECONDS, ArrayBlockingQueue<Runnable>(16),
        java.util.concurrent.ThreadFactory { Thread(it, "bridge-open").apply { isDaemon = true } },
    ).apply { allowCoreThreadTimeOut(true) }
    private val binderCalls = ThreadPoolExecutor(
        2, 2, 20L, TimeUnit.SECONDS, ArrayBlockingQueue<Runnable>(16),
        java.util.concurrent.ThreadFactory { Thread(it, "companion-binder").apply { isDaemon = true } },
    ).apply { allowCoreThreadTimeOut(true) }
    @Volatile private var identityHooked = false
    private val networkLock = Any()
    private var lastNetwork: Network? = null
    private var lastNetKind = "none"
    private var networkRevision = 0L
    @Volatile private var cachedApkHash: String? = null

    private fun ensureBridgeClient(ctx: Context): MyGoBridgeClient = synchronized(bridgeLock) {
        bridgeClient ?: MyGoBridgeClient(ctx.applicationContext).also { bridgeClient = it }
    }

    private fun ensureIdentityHooks(ctx: Context) {
        if (identityHooked) return
        synchronized(bridgeLock) {
            if (identityHooked) return
            identityHooked = true
            val appCtx = ctx.applicationContext
            MyGoIdentityConsensus.onConverged = { newNodeId ->
                PluginHost.emit("androfusePower", "nodeIdConverged", newNodeId)
            }
            val client = bridgeClient ?: MyGoBridgeClient(appCtx).also { bridgeClient = it }
            (appCtx as? Application)?.let { app ->
                client.attachLifecycle(
                    app = app,
                    onForegroundChanged = { fg ->
                        PluginHost.emit("androfusePower", "foregroundChanged", fg)
                    },
                    initiallyForeground = (PluginHost.activity as? MyGoActivity)?.lifecycle?.currentState
                        ?.isAtLeast(Lifecycle.State.STARTED) == true,
                    autoIdleUnbind = false,
                )
                runCatching { client.watchBridgePackages(app) }
            }
        }
    }

    /** Binder transactions can wait for a cold or unresponsive peer. Never block Activity dispatch. */
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "assistantInstalled", "daemonStatus", "daemonTestFD", "daemonStop", "daemonOpenSession", "daemonCloseSession",
            "daemonDropDeX", "daemonWirelessDebugOff", "captureScreen", "activeNotices", "replyNotice" -> {
                try {
                    binderCalls.execute {
                        try { dispatch(method, args, reply) } catch (_: Exception) {
                            reply.failure(PluginFailure("unavailable", "Phone service unavailable"))
                        }
                    }
                } catch (_: RejectedExecutionException) {
                    reply.failure(PluginFailure("busy", "Phone service busy"))
                }
            }
            else -> dispatch(method, args, reply)
        }
    }

    /** Dispatches UI calls and the explicitly worker-safe operations listed above. */
    private fun dispatch(method: String, args: JSONObject, reply: PluginReply) {
        val ctx = PluginHost.context
        when (method) {
            "subscribeNotices" -> {
                val delta = if (args.getBoolean("enabled")) 1 else -1
                AndroFuseNotices.subscriptions = (AndroFuseNotices.subscriptions + delta).coerceAtLeast(0)
                reply.success(true)
            }
            "chooseFolder" -> {
                AndroFuseFolderPicker.choose(ctx)
                reply.success(true)
            }
            "clearFolder", "resetFolder" -> {
                AndroFuseFolderPicker.clear(ctx, method == "resetFolder")
                reply.success(true)
            }
            "folderList", "folderRead" -> AndroFuseFolderPicker.handle(ctx, method, args, reply)
            "readClipboard", "writeClipboard", "noticeSettings", "activeNotices", "replyNotice" -> {
                try {
                    reply.success(AndroFuseNotices.share(ctx, method, args))
                } catch (_: Exception) {
                    reply.failure(PluginFailure("unavailable", "Phone access required"))
                }
            }
            "startStandby" -> {
                val intent = Intent(ctx, AndroFuseStandbyService::class.java)
                    .putExtra("channel", args.getString("channel"))
                    .putExtra("title", args.optString("title", "AndroFuse"))
                    .putExtra("text", args.optString("text", ""))
                try {
                    AndroFuseStandbyService.confirm(ctx, intent)
                    reply.success(true)
                } catch (_: RuntimeException) {
                    reply.failure(PluginFailure("unavailable", "Standby unavailable"))
                }
            }
            "stopStandby" -> {
                AndroFuseStandbyService.withdraw(ctx)
                reply.success(true)
            }
            "updateStandby" -> {
                AndroFuseStandbyService.updateNotice(args.getString("title"), args.getString("text"))
                reply.success(true)
            }
            "standbyRunning" -> reply.success(AndroFuseStandbyService.running)
            "acquireActive", "releaseActive" -> {
                val receipt = updateActive(ctx, args, method == "acquireActive")
                if (receipt != null) reply.success(receipt)
                else reply.failure(PluginFailure("power_unavailable", "Transfer locks unavailable"))
            }
            "watchNetwork" -> reply.success(watchNetwork(ctx))
            "unwatchNetwork" -> {
                val cm = ctx.getSystemService(ConnectivityManager::class.java)
                netCallback?.let { runCatching { cm.unregisterNetworkCallback(it) } }
                netCallback = null
                lastNetwork = null
                lastNetKind = "none"
                reply.success(true)
            }
            "wirelessDiscovery" -> {
                enableDiscovery(ctx, args.getBoolean("enabled"))
                reply.success(true)
            }
            "identity" -> reply.success(JSONObject()
                .put("name", Settings.Global.getString(ctx.contentResolver, "device_name")?.takeIf { it.isNotBlank() } ?: Build.MODEL)
                .put("manufacturer", Build.MANUFACTURER)
                .put("brand", Build.BRAND)
                .put("model", Build.MODEL)
                .put("release", Build.VERSION.RELEASE)
                .put("sdk", Build.VERSION.SDK_INT))
            "adbSettings" -> {
                val usbDebug = try {
                    Settings.Global.getInt(ctx.contentResolver, Settings.Global.ADB_ENABLED, 0) == 1
                } catch (_: Exception) { false }
                val wirelessDebug = try {
                    Settings.Global.getInt(ctx.contentResolver, "adb_wifi_enabled", 0) == 1
                } catch (_: Exception) { false }
                reply.success(JSONObject()
                    .put("usbDebug", usbDebug)
                    .put("wirelessDebug", wirelessDebug)
                    .put("wifiIPv4", wifiIPv4(ctx)))
            }
            "battery" -> {
                // The sticky ACTION_BATTERY_CHANGED broadcast: no receiver is registered.
                val b = ctx.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
                val level = b?.getIntExtra(BatteryManager.EXTRA_LEVEL, -1) ?: -1
                val scale = b?.getIntExtra(BatteryManager.EXTRA_SCALE, -1) ?: -1
                val status = b?.getIntExtra(BatteryManager.EXTRA_STATUS, -1) ?: -1
                reply.success(JSONObject()
                    .put("pct", if (level >= 0 && scale > 0) level * 100 / scale else -1)
                    .put("charging", status == BatteryManager.BATTERY_STATUS_CHARGING || status == BatteryManager.BATTERY_STATUS_FULL)
                    .put("tempTenths", b?.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, Int.MIN_VALUE) ?: Int.MIN_VALUE))
            }
            "openNotificationSettings" -> {
                val i = Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, ctx.packageName)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                ctx.startActivity(i)
                reply.success(true)
            }
            "batteryRestricted" -> {
                // Android's battery optimization (Samsung: "Optimized" or "Restricted") lets the system
                // freeze the backgrounded Companion; "Unrestricted" exempts it.
                val pm = ctx.getSystemService(Context.POWER_SERVICE) as PowerManager
                reply.success(!pm.isIgnoringBatteryOptimizations(ctx.packageName))
            }
            "openBatterySettings" -> {
                // The one-tap "allow background use" dialog where offered, else App info (Battery).
                val ask = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, android.net.Uri.parse("package:" + ctx.packageName))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                try {
                    ctx.startActivity(ask)
                } catch (_: Exception) {
                    ctx.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, android.net.Uri.parse("package:" + ctx.packageName))
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                }
                reply.success(true)
            }
            "daemonStatus" -> reply.success(AndroFuseDaemon.status())
            "windowAccess" -> {
                val enable = args.getBoolean("enable")
                Thread { reply.success(AndroFuseDaemon.windowAccess(enable)) }.apply { isDaemon = true; start() }
            }
            "daemonTestFD" -> reply.success(AndroFuseDaemon.testSocketPair())
            "daemonStop" -> reply.success(AndroFuseDaemon.stopDaemon())
            "daemonOpenSession" -> reply.success(AndroFuseDaemon.openSession(
                args.optInt("maxSize", 0),
                args.optInt("bitRate", 8_000_000),
                args.optInt("maxFps", 0),
                args.optString("codec", "h264"),
                args.optString("newDisplay", ""),
                args.optBoolean("hideDecorations", false),
                args.optBoolean("flexDisplay", false),
                args.optInt("displayId", 0),
                args.optBoolean("control", true),
                args.optString("startApp", ""),
                args.optBoolean("audio", false),
                args.optString("videoSource", ""),
                args.optString("cameraFacing", ""),
                args.optString("cameraSize", ""),
                args.optInt("cameraFps", 0),
                args.optString("audioSource", ""),
                args.optString("appDisplayPolicy", ""),
                args.optString("generation", ""),
            ))
            "daemonCloseSession" -> reply.success(AndroFuseDaemon.closeSession(args.optString("sessionId", "")))
            "daemonDropDeX" -> reply.success(AndroFuseDaemon.dropDeX(args.optString("token", "")))
            "daemonResizeDeX" -> {
                val token = args.optString("token", "")
                val width = args.optInt("width", 0)
                val height = args.optInt("height", 0)
                val dpi = args.optInt("dpi", 160)
                Thread { reply.success(AndroFuseDaemon.resizeDeX(token, width, height, dpi)) }.apply {
                    isDaemon = true
                    start()
                }
            }
            "daemonWirelessDebugOff" -> reply.success(AndroFuseDaemon.wirelessDebugOff())
            "captureScreen" -> reply.success(AndroFuseDaemon.captureScreen())
            "sleepScreen" -> Thread { reply.success(AndroFuseDaemon.sleepScreen()) }.apply {
                isDaemon = true
                start()
            }
            "daemonSendFile" -> {
                // Restoring a copy or installing an update streams megabytes: keep it off the caller's thread.
                val kind = args.optString("kind", "")
                val path = args.optString("path", "")
                Thread { reply.success(AndroFuseDaemon.sendFile(kind, path)) }.apply {
                    isDaemon = true
                    start()
                }
            }
            "daemonListApps" -> {
                val known = args.optString("knownIcons", "")
                Thread { reply.success(AndroFuseDaemon.listApps(known)) }.apply {
                    isDaemon = true
                    start()
                }
            }
            "apkHash" -> {
                val cached = cachedApkHash
                if (cached != null) {
                    reply.success(cached)
                } else {
                    Thread {
                        val h = computeApkHash(ctx)
                        if (h.isNotEmpty()) cachedApkHash = h
                        reply.success(h)
                    }.apply {
                        isDaemon = true
                        start()
                    }
                }
            }
            "state" -> {
                val pm = ctx.getSystemService(Context.POWER_SERVICE) as PowerManager
                reply.success(JSONObject()
                    .put("interactive", pm.isInteractive)
                    .put("powerSave", pm.isPowerSaveMode)
                    .put("activeHeld", wakeLock?.isHeld == true && wifiLock?.isHeld == true)
                    .put("wakeHeld", wakeLock?.isHeld == true)
                    .put("wifiHeld", wifiLock?.isHeld == true)
                    .put("generation", activeGeneration)
                    .put("standby", AndroFuseStandbyService.running)
                    .put("network", currentNetwork(ctx)))
            }
            "initMyGoNetwork" -> {
                ensureIdentityHooks(ctx)
                reply.success(true)
            }
            "assistantInstalled" -> reply.success(ensureBridgeClient(ctx).isHubInstalled())
            "watchForeground" -> {
                ensureIdentityHooks(ctx)
                AndroFuseDaemon.eventsReady = true
                PluginHost.emit("androfusePower", "foregroundChanged", ensureBridgeClient(ctx).isForeground())
                reply.success(true)
            }
            "resolveNodeId" -> {
                ensureIdentityHooks(ctx)
                val force = args.optBoolean("force", false)
                val appCtx = ctx.applicationContext
                Thread {
                    try {
                        val rec = MyGoIdentityConsensus.resolve(appCtx, force)
                        reply.success(JSONObject()
                            .put("nodeId", rec.nodeId)
                            .put("selfAndroidId", rec.selfAndroidId)
                            .put("createdAtMs", rec.createdAtMs)
                            .put("sourcePackage", rec.sourcePackage))
                    } catch (t: Throwable) {
                        reply.failure(PluginFailure("node_id_unavailable", t.message ?: "NodeID unavailable"))
                    }
                }.apply { isDaemon = true; start() }
            }
            "openBridgeFd" -> {
                val budget = args.optLong("timeoutMs", 3000L).coerceIn(0L, 10_000L)
                val deadline = SystemClock.elapsedRealtime() + budget
                val generation = bridgeGeneration
                ensureIdentityHooks(ctx)
                val client = ensureBridgeClient(ctx)
                val open = Runnable {
                    var fd = -1
                    try {
                        val remaining = deadline - SystemClock.elapsedRealtime()
                        check(generation == bridgeGeneration && remaining > 0)
                        fd = client.openBridgeFd(remaining)
                        check(generation == bridgeGeneration && SystemClock.elapsedRealtime() < deadline)
                        reply.success(fd)
                        fd = -1
                    } catch (_: Throwable) {
                        reply.failure(PluginFailure("bridge_unavailable", "BridgeService unavailable"))
                    } finally {
                        if (fd >= 0) runCatching { ParcelFileDescriptor.adoptFd(fd).close() }
                    }
                }
                try {
                    bridgeOpens.execute(open)
                } catch (_: RejectedExecutionException) {
                    reply.failure(PluginFailure("bridge_unavailable", "BridgeService busy"))
                }
            }
            "wakeBridge" -> {
                ensureIdentityHooks(ctx)
                ensureBridgeClient(ctx).wake()
                reply.success(true)
            }
            "closeBridge" -> {
                bridgeGeneration++
                synchronized(bridgeLock) { bridgeClient }?.close()
                reply.success(true)
            }
            "networkSnapshot" -> {
                val appCtx = ctx.applicationContext
                Thread {
                    reply.success(MyGoNetworkSnapshot.snapshotJson(appCtx))
                }.apply { isDaemon = true; start() }
            }
            "showPairNotification" -> {
                showPairNotification(ctx, args.optString("title", "AndroFuse"), args.optString("body", ""), args.getString("channel"))
                reply.success(true)
            }
            "notificationLanguage" -> {
                updateNotificationLanguage(ctx, args)
                reply.success(true)
            }
            "cancelPairNotification" -> {
                val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
                nm.cancel(NOTIFICATION_ID_PAIR)
                reply.success(true)
            }
            else -> reply.failure(PluginFailure("unknown_method", method))
        }
    }

    /** Applies only newer requests on the UI thread and rolls back partial grants. */
    private fun updateActive(ctx: Context, args: JSONObject, acquire: Boolean): JSONObject? {
        val generation = args.getLong("generation")
        if (generation > activeGeneration) {
            activeGeneration = generation
            activeExpiry?.let { activeHandler.removeCallbacks(it) }
            activeExpiry = null
            if (acquire) {
                val timeout = args.optLong("timeoutMs", 120_000L).coerceIn(1_000L, 600_000L)
                try {
                    acquireActive(ctx, timeout)
                    check(wakeLock?.isHeld == true && wifiLock?.isHeld == true)
                    scheduleRelease(generation, timeout)
                } catch (_: RuntimeException) {
                    releaseActive(generation)
                    return null
                }
            } else {
                releaseActive(generation)
            }
        }
        return JSONObject()
            .put("generation", activeGeneration)
            .put("wakeHeld", wakeLock?.isHeld == true)
            .put("wifiHeld", wifiLock?.isHeld == true)
    }

    /** Renews the timed CPU lock and acquires Wi-Fi only when necessary. */
    private fun acquireActive(ctx: Context, timeoutMs: Long) {
        val pm = ctx.getSystemService(Context.POWER_SERVICE) as PowerManager
        val wl = wakeLock ?: pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "AndroFuse:transfer")
            .also { it.setReferenceCounted(false); wakeLock = it }
        wl.acquire(timeoutMs) // renews the timeout when already held

        val wm = ctx.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        val mode = if (Build.VERSION.SDK_INT >= 29) WifiManager.WIFI_MODE_FULL_LOW_LATENCY
            else @Suppress("DEPRECATION") WifiManager.WIFI_MODE_FULL_HIGH_PERF
        val fl = wifiLock ?: wm.createWifiLock(mode, "AndroFuse:transfer")
            .also { it.setReferenceCounted(false); wifiLock = it }
        if (!fl.isHeld) fl.acquire()
    }

    /** Bounds Wi-Fi ownership independently of a Go release or plugin reply. */
    private fun scheduleRelease(generation: Long, delayMs: Long) {
        val expiry = Runnable {
            if (generation == activeGeneration) {
                activeExpiry = null
                releaseActive(generation)
            }
        }
        check(activeHandler.postDelayed(expiry, delayMs))
        activeExpiry = expiry
    }

    /** Attempts both releases independently and retries while a lock remains held. */
    private fun releaseActive(generation: Long) {
        runCatching { wifiLock?.let { if (it.isHeld) it.release() } }
        runCatching { wakeLock?.let { if (it.isHeld) it.release() } }
        if (wifiLock?.isHeld == true || wakeLock?.isHeld == true) {
            scheduleRelease(generation, 5_000L)
        }
    }

    // The initial reply and callbacks share one sequence. Network identity stays on Android.
    private fun watchNetwork(ctx: Context): String = synchronized(networkLock) {
        if (netCallback != null) return@synchronized "$lastNetKind:$networkRevision"
        val cm = ctx.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val cb = object : ConnectivityManager.NetworkCallback() {
            // Android delivers these callbacks serially. Wait for the new default's own
            // capabilities and ignore delayed loss or capability events for its predecessor.
            private var selected: Network? = null

            private fun publish(network: Network?, kind: String) {
                val event = synchronized(networkLock) {
                    if (netCallback !== this) return
                    if (lastNetwork == network && lastNetKind == kind) return
                    lastNetwork = network
                    lastNetKind = kind
                    networkRevision++
                    "$kind:$networkRevision"
                }
                PluginHost.emit("androfusePower", "network", event)
                updateDiscovery(ctx, reset = true)
            }

            override fun onAvailable(network: Network) {
                selected = network
                if (Build.VERSION.SDK_INT < 26) {
                    cm.getNetworkCapabilities(network)?.let { publish(network, networkKind(it)) }
                }
            }

            override fun onLost(network: Network) {
                if (network != selected) return
                selected = null
                publish(null, "none")
            }

            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
                if (network == selected) publish(network, networkKind(caps))
            }
        }
        cm.registerDefaultNetworkCallback(cb, activeHandler)
        netCallback = cb
        // Register first so a loss between the snapshot and registration cannot be missed.
        val initial = cm.activeNetwork
        lastNetwork = initial
        lastNetKind = cm.getNetworkCapabilities(initial)?.let { networkKind(it) } ?: "none"
        networkRevision++
        "$lastNetKind:$networkRevision"
    }

    // Wireless debugging advertises itself as _adb-tls-connect._tcp (and temporary pairing dialogs
    // as _adb-tls-pairing._tcp) on the LAN. The phone discovers its own advertisements so the PC
    // receives updated ports without manual typing.
    private var nsdListener: NsdManager.DiscoveryListener? = null
    private var nsdPairListener: NsdManager.DiscoveryListener? = null
    private var ownAdbService: String? = null
    private var ownAdbPairService: String? = null

    private var debugObserver: ContentObserver? = null
    private var discoveryEpoch = 0L
    private val resolving = mutableMapOf<String, Any>()

    /** Observe the system switch passively. Only an enabled Wi-Fi beacon needs DNS-SD. */
    private fun enableDiscovery(ctx: Context, enabled: Boolean) {
        if (enabled && debugObserver == null) {
            val observer = object : ContentObserver(activeHandler) {
                override fun onChange(selfChange: Boolean) = updateDiscovery(ctx)
            }
            debugObserver = observer
            runCatching { ctx.contentResolver.registerContentObserver(
                Settings.Global.getUriFor("adb_wifi_enabled"), false, observer) }
        } else if (!enabled) {
            debugObserver?.let { runCatching { ctx.contentResolver.unregisterContentObserver(it) } }
            debugObserver = null
        }
        updateDiscovery(ctx)
    }

    /** Retire both listeners and pending resolutions on a loss or a Wi-Fi replacement. */
    private fun updateDiscovery(ctx: Context, reset: Boolean = false) {
        val wanted = debugObserver != null && lastNetKind == "wifi" && runCatching {
            Settings.Global.getInt(ctx.contentResolver, "adb_wifi_enabled", 0) == 1
        }.getOrDefault(false)
        if (reset || !wanted) stopDiscovery(ctx)
        if (wanted) watchWirelessDebugging(ctx)
    }

    /** Ignore all late callbacks, including from the previous default Wi-Fi. */
    private fun stopDiscovery(ctx: Context) {
        discoveryEpoch++
        resolving.clear()
        val nsd = ctx.getSystemService(Context.NSD_SERVICE) as NsdManager
        nsdListener?.let { old -> try { nsd.stopServiceDiscovery(old) } catch (_: Exception) {} }
        nsdPairListener?.let { old -> try { nsd.stopServiceDiscovery(old) } catch (_: Exception) {} }
        nsdListener = null
        nsdPairListener = null
        ownAdbService = null
        ownAdbPairService = null
        PluginHost.emit("androfusePower", "adbPort", 0)
        PluginHost.emit("androfusePower", "adbPairPort", 0)
    }

    private fun watchWirelessDebugging(ctx: Context) {
        val nsd = ctx.getSystemService(Context.NSD_SERVICE) as NsdManager
        if (nsdListener == null) {
            nsdListener = startOwnDiscovery(nsd, "_adb-tls-connect._tcp",
                onFoundPort = { svc, port ->
                    ownAdbService = svc
                    PluginHost.emit("androfusePower", "adbPort", port)
                },
                onLostSvc = { name ->
                    if (name == ownAdbService) {
                        ownAdbService = null
                        PluginHost.emit("androfusePower", "adbPort", 0)
                    }
                },
                onFail = { nsdListener = null })
        }
        if (nsdPairListener == null) {
            nsdPairListener = startOwnDiscovery(nsd, "_adb-tls-pairing._tcp",
                onFoundPort = { svc, port ->
                    ownAdbPairService = svc
                    PluginHost.emit("androfusePower", "adbPairPort", port)
                },
                onLostSvc = { name ->
                    if (name == ownAdbPairService) {
                        ownAdbPairService = null
                        PluginHost.emit("androfusePower", "adbPairPort", 0)
                    }
                },
                onFail = { nsdPairListener = null })
        }
    }

    /** Serialize legacy NSD callbacks with the network and permission lifecycle. */
    private fun startOwnDiscovery(
        nsd: NsdManager,
        serviceType: String,
        onFoundPort: (String, Int) -> Unit,
        onLostSvc: (String) -> Unit,
        onFail: () -> Unit,
    ): NsdManager.DiscoveryListener? {
        val epoch = discoveryEpoch
        val l = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(st: String) {}
            override fun onDiscoveryStopped(st: String) {}
            override fun onStartDiscoveryFailed(st: String, errorCode: Int) {
                activeHandler.post { if (discoveryEpoch == epoch) onFail() }
            }
            override fun onStopDiscoveryFailed(st: String, errorCode: Int) {}
            override fun onServiceFound(info: NsdServiceInfo) {
                activeHandler.post { if (discoveryEpoch == epoch) resolveOwn(nsd, info, onFoundPort) }
            }
            override fun onServiceLost(info: NsdServiceInfo) {
                activeHandler.post {
                    if (discoveryEpoch == epoch) {
                        resolving.remove(info.serviceType + info.serviceName)
                        onLostSvc(info.serviceName)
                    }
                }
            }
        }
        return try {
            nsd.discoverServices(serviceType, NsdManager.PROTOCOL_DNS_SD, l)
            l
        } catch (_: Exception) {
            onFail()
            null
        }
    }

    /** Resolve once. A persistent callback for every other phone on the LAN leaks multicast work. */
    @Suppress("DEPRECATION")
    private fun resolveOwn(nsd: NsdManager, info: NsdServiceInfo, onFoundPort: (String, Int) -> Unit) {
        val key = info.serviceType + info.serviceName
        if (key in resolving) return
        val request = Any()
        resolving[key] = request
        val epoch = discoveryEpoch
        val callback = object : NsdManager.ResolveListener {
            override fun onResolveFailed(s: NsdServiceInfo, errorCode: Int) {
                activeHandler.post { if (epoch == discoveryEpoch) resolving.remove(key, request) }
            }
            override fun onServiceResolved(s: NsdServiceInfo) {
                val own = (Build.VERSION.SDK_INT >= 34 && s.hostAddresses.any { isOwnAddress(it) }) ||
                    s.host?.let { isOwnAddress(it) } == true
                activeHandler.post {
                    if (epoch == discoveryEpoch && resolving.remove(key, request) && own && s.port > 0) {
                        onFoundPort(s.serviceName, s.port)
                    }
                }
            }
        }
        runCatching { nsd.resolveService(info, callback) }.onFailure { resolving.remove(key) }
    }

    private fun isOwnAddress(a: InetAddress): Boolean = try {
        NetworkInterface.getNetworkInterfaces()?.toList().orEmpty()
            .flatMap { it.inetAddresses.toList() }
            .any { it == a }
    } catch (e: Exception) { false }

    private fun computeApkHash(ctx: Context): String = try {
        val path = ctx.applicationInfo?.sourceDir ?: return ""
        val md = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(64 * 1024)
        FileInputStream(File(path)).use { fis ->
            while (true) {
                val n = fis.read(buf)
                if (n <= 0) break
                md.update(buf, 0, n)
            }
        }
        md.digest().joinToString("") { "%02x".format(it) }
    } catch (_: Exception) { "" }

    /** Android restricts interface enumeration in app processes. Use the actual Wi-Fi link, excluding VPN, Fake-IP, and CGNAT addresses. */
    @Suppress("DEPRECATION")
    private fun wifiIPv4(ctx: Context): String = try {
        val cm = ctx.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val active = cm.activeNetwork
        cm.allNetworks.sortedByDescending { it == active }.firstNotNullOfOrNull { network ->
            val caps = cm.getNetworkCapabilities(network) ?: return@firstNotNullOfOrNull null
            if (!caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
                return@firstNotNullOfOrNull null
            }
            cm.getLinkProperties(network)?.linkAddresses?.firstOrNull {
                val a = it.address
                a is Inet4Address && isSafeDirectLANIPv4(a)
            }?.address?.hostAddress
        }.orEmpty()
    } catch (_: Exception) { "" }

    private fun isSafeDirectLANIPv4(addr: Inet4Address): Boolean {
        if (addr.isLoopbackAddress || addr.isLinkLocalAddress || addr.isMulticastAddress || addr.isAnyLocalAddress) {
            return false
        }
        val b = addr.address
        val b0 = b[0].toInt() and 0xFF
        val b1 = b[1].toInt() and 0xFF
        // Reject RFC 2544 / Clash Fake-IP (198.18.0.0/15) and RFC 6598 CGNAT / EasyTier sentinels (100.64.0.0/10).
        if (b0 == 198 && (b1 == 18 || b1 == 19)) return false
        if (b0 == 100 && b1 in 64..127) return false
        return true
    }

    private fun currentNetwork(ctx: Context): String {
        val cm = ctx.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return "none"
        return networkKind(caps)
    }

    // Keep public status independent of the private callback sequence.
    private fun networkKind(caps: NetworkCapabilities): String {
        return when {
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            else -> "other"
        }
    }

    // Update existing channel names and visible notices without starting a service or creating a request.
    private fun updateNotificationLanguage(ctx: Context, args: JSONObject) {
        if (Build.VERSION.SDK_INT < 26) return
        val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        for ((id, key) in listOf(CHANNEL_PAIR to "pairChannel", AndroFuseStandbyService.CHANNEL to "standbyChannel")) {
            val channel = nm.getNotificationChannel(id) ?: continue
            if (channel.name != args.getString(key)) {
                channel.name = args.getString(key)
                nm.createNotificationChannel(channel)
            }
        }
        AndroFuseStandbyService.updateNotice(args.getString("standbyTitle"), args.getString("standbyText"), args.getString("standbyChannel"))
        val text = args.getString("pairText")
        if (text.isEmpty()) return
        try {
            for (active in nm.activeNotifications) {
                val original = active.notification
                if (original.channelId != CHANNEL_PAIR || active.id != NOTIFICATION_ID_PAIR) continue
                val updated = Notification.Builder.recoverBuilder(ctx, original)
                    .setOnlyAlertOnce(true).setContentTitle(args.getString("pairTitle")).setContentText(text)
                    .setStyle(Notification.BigTextStyle().bigText(text))
                nm.notify(active.id, updated.build())
            }
        } catch (_: SecurityException) {
            // Notification access may be revoked while the settings screen is open.
        }
    }

    private fun showPairNotification(ctx: Context, title: String, body: String, channel: String) {
        val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= 26 && nm.getNotificationChannel(CHANNEL_PAIR)?.name != channel) {
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_PAIR, channel, NotificationManager.IMPORTANCE_HIGH)
                    .apply { enableVibration(true) })
        }
        val builder = if (Build.VERSION.SDK_INT >= 26) Notification.Builder(ctx, CHANNEL_PAIR)
            else @Suppress("DEPRECATION") Notification.Builder(ctx)
        builder
            .setSmallIcon(ctx.applicationInfo.icon)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(Notification.BigTextStyle().bigText(body))
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setAutoCancel(true)
            .setContentIntent(openApp(ctx))
        if (Build.VERSION.SDK_INT < 26) {
            @Suppress("DEPRECATION")
            builder.setPriority(Notification.PRIORITY_HIGH).setDefaults(Notification.DEFAULT_ALL)
        }
        try {
            nm.notify(NOTIFICATION_ID_PAIR, builder.build())
        } catch (_: SecurityException) {
        }
    }
}

/** Opt-in foreground service that keeps the Companion process alive for background standby. */
class AndroFuseStandbyService : Service() {
    companion object {
        @Volatile var running = false
            private set
        private var confirmation: Intent? = null
        private var current: AndroFuseStandbyService? = null
        const val CHANNEL = "androfuse_standby"
        const val NOTIFICATION_ID = 0x4146
        const val DISMISSED = "com.yuanzhe.androfuse.STANDBY_DISMISSED"

        /** Only the Go host with a bound listener can acknowledge this process. */
        fun confirm(ctx: Context, intent: Intent) {
            confirmation = intent
            val service = current
            if (service != null && running) {
                service.reconcileNotice()
                return
            }
            try {
                if (service != null) service.promote() else ctx.startForegroundService(intent)
            } catch (e: RuntimeException) {
                withdraw(ctx)
                throw e
            }
        }

        /** Refresh the stored copy even while Android hides the notification. Never start a service here. */
        fun updateNotice(title: String, text: String, channel: String? = null) {
            val intent = confirmation ?: return
            if (channel != null) intent.putExtra("channel", channel)
            val changed = intent.getStringExtra("title") != title || intent.getStringExtra("text") != text
            intent.putExtra("title", title).putExtra("text", text)
            current?.reconcileNotice(changed)
        }

        /** Coalesce removal signals until Android has finished clearing the notification shade. */
        fun noticeRemoved() {
            val service = current ?: return
            if (!running || confirmation == null) return
            service.main.removeCallbacks(service.restoreNotice)
            service.main.postDelayed(service.restoreNotice, 500L)
        }

        /** Clear acknowledgement before Android asynchronously destroys the service. */
        fun withdraw(ctx: Context) {
            confirmation = null
            current?.let { it.main.removeCallbacks(it.restoreNotice) }
            current = null
            running = false
            ctx.stopService(Intent(ctx, AndroFuseStandbyService::class.java))
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private val restoreNotice = Runnable { reconcileNotice() }
    private val startupTimeout = Runnable {
        if (current === this && !running) stopSelf()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        current = this
        return try {
            // Never trust a redelivered Intent from a dead process as listener evidence.
            promote()
            if (!running) {
                main.postDelayed(startupTimeout, 30_000L)
                HostImpl.startHeadless(applicationContext)
            }
            START_STICKY
        } catch (_: RuntimeException) {
            running = false
            stopSelf()
            START_NOT_STICKY
        }
    }

    /** Build both the initial foreground notice and its silent in-place updates from current state. */
    private fun notice(intent: Intent?): Notification {
        val delete = PendingIntent.getBroadcast(this, NOTIFICATION_ID,
            Intent(this, StandbyRecovery::class.java).setAction(DISMISSED), PendingIntent.FLAG_IMMUTABLE)
        val builder = Notification.Builder(this, CHANNEL)
            .setSmallIcon(applicationInfo.icon)
            .setContentTitle(intent?.getStringExtra("title") ?: "AndroFuse")
            .setContentText(intent?.getStringExtra("text") ?: "")
            .setProgress(0, 0, intent == null)
            .setCategory(Notification.CATEGORY_SERVICE)
            .setShowWhen(false)
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setContentIntent(openApp(this))
            .setDeleteIntent(delete)
        if (Build.VERSION.SDK_INT >= 31) {
            builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        }
        return builder.build()
    }

    /** Update the existing ID only when absent or stale. User and channel blocks take precedence. */
    private fun reconcileNotice(changed: Boolean = false) {
        if (current !== this || !running) return
        val intent = confirmation ?: return
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        try {
            if (!nm.areNotificationsEnabled() || nm.getNotificationChannel(CHANNEL)?.importance == NotificationManager.IMPORTANCE_NONE) return
            if (!changed) {
                val active = nm.activeNotifications.firstOrNull { it.id == NOTIFICATION_ID }?.notification
                if (active != null && active.extras.getCharSequence(Notification.EXTRA_TITLE) == intent.getStringExtra("title") &&
                    active.extras.getCharSequence(Notification.EXTRA_TEXT) == intent.getStringExtra("text")) return
            }
            nm.notify(NOTIFICATION_ID, notice(intent))
        } catch (_: SecurityException) {
            // The user can revoke notification permission between the check and the update.
        }
    }

    /** Publish an indeterminate startup notification until the host confirms readiness. */
    private fun promote() {
        main.removeCallbacks(startupTimeout)
        val intent = confirmation
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        val existing = nm.getNotificationChannel(CHANNEL)
        val channel = intent?.getStringExtra("channel") ?: existing?.name ?: "AndroFuse"
        if (existing == null || existing.name != channel) {
            nm.createNotificationChannel((existing ?: NotificationChannel(CHANNEL, channel, NotificationManager.IMPORTANCE_LOW)
                .apply { setShowBadge(false) }).apply { name = channel })
        }
        val n = notice(intent)
        // Android 14+ requires FOREGROUND_SERVICE_CONNECTED_DEVICE plus a connectivity permission
        // (CHANGE_NETWORK_STATE, declared in mygo-plugin.json) for this type, and may refuse a
        // background start: never let a refusal crash the Companion, just stay out of standby.
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(NOTIFICATION_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
        } else {
            startForeground(NOTIFICATION_ID, n)
        }
        running = intent != null
    }

    override fun onDestroy() {
        main.removeCallbacks(startupTimeout)
        main.removeCallbacks(restoreNotice)
        if (current === this) {
            current = null
            running = false
        }
        super.onDestroy()
    }
}

/** A tap on one of AndroFuse's notifications opens the app (its launcher activity, brought to front). */
fun openApp(ctx: Context): PendingIntent? {
    val launch = ctx.packageManager.getLaunchIntentForPackage(ctx.packageName) ?: return null
    launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_RESET_TASK_IF_NEEDED)
    return PendingIntent.getActivity(ctx, 0, launch, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
}
