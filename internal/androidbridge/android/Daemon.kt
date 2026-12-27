// Binder handshake and zero-copy socketpair IPC between the Companion app (`untrusted_app`)
// and the persistent `uid=2000` (`shell`) AndroFuse daemon (`PLAN` §9.2).
//
// Security rules it enforces (`INV-07`, `INV-09`):
//  - `AndroFuseDaemonProvider.call()` accepts only `Process.SHELL_UID` (`2000`) or `Process.ROOT_UID`
//    via kernel `Binder.getCallingUid()`, rejecting all other apps with `SecurityException`.
//  - Stream verification uses `Os.socketpair` + `ParcelFileDescriptor` (`TX_ECHO_FD`) without
//    opening TCP ports or invoking arbitrary shell commands.

package dev.mygo

import android.content.ContentProvider
import android.content.ContentValues
import android.database.Cursor
import android.net.Uri
import android.os.Binder
import android.os.Bundle
import android.os.IBinder
import android.os.Parcel
import android.os.ParcelFileDescriptor
import android.os.Process
import android.system.Os
import android.system.OsConstants
import org.json.JSONObject
import java.io.FileInputStream
import java.io.FileOutputStream
import java.nio.charset.StandardCharsets
import java.security.SecureRandom
import java.util.Arrays

/** Exported ContentProvider receiving the daemon's scoped `IBinder` from UID 2000. */
class AndroFuseDaemonProvider : ContentProvider() {
    override fun onCreate(): Boolean = true

    override fun query(uri: Uri, projection: Array<out String>?, selection: String?, selectionArgs: Array<out String>?, sortOrder: String?): Cursor? = null
    override fun getType(uri: Uri): String? = null
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = 0
    override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?): Int = 0

    override fun call(method: String, arg: String?, extras: Bundle?): Bundle {
        val callerUid = Binder.getCallingUid()
        if (callerUid != Process.SHELL_UID && callerUid != Process.ROOT_UID) {
            throw SecurityException("AndroFuseDaemonProvider rejects caller UID $callerUid")
        }
        val out = Bundle()
        if (method == "sendBinder") {
            val binder = extras?.getBinder("binder")
            if (binder != null) {
                context?.let { StandbyRecovery.request(it) }
                AndroFuseDaemon.onBinderReceived(binder)
                out.putBoolean("ok", true)
            } else {
                out.putBoolean("ok", false)
            }
        }
        return out
    }
}

/** Singleton client managing the active `IBinder` reference to the UID 2000 daemon. */
object AndroFuseDaemon {
    // A provider may attach before the headless host has prepared Go's process environment.
    // WatchDaemon reads the current state when its listener is installed.
    @Volatile var eventsReady = false
    private const val DESCRIPTOR = "com.androfuse.daemon.IDaemon"
    private const val TX_PING = IBinder.FIRST_CALL_TRANSACTION
    private const val TX_REGISTER_CLIENT = IBinder.FIRST_CALL_TRANSACTION + 1
    private const val TX_ECHO_FD = IBinder.FIRST_CALL_TRANSACTION + 2
    private const val TX_STOP = IBinder.FIRST_CALL_TRANSACTION + 3
    private const val TX_OPEN_SESSION = IBinder.FIRST_CALL_TRANSACTION + 4
    private const val TX_CLOSE_SESSION = IBinder.FIRST_CALL_TRANSACTION + 5
    private const val TX_LIST_APPS = IBinder.FIRST_CALL_TRANSACTION + 6

    private const val TX_WIFI_DEBUG_OFF = IBinder.FIRST_CALL_TRANSACTION + 7
    private const val TX_RESTORE_FILE = IBinder.FIRST_CALL_TRANSACTION + 8
    private const val TX_INSTALL_APK = IBinder.FIRST_CALL_TRANSACTION + 9
    private const val TX_DROP_DEX = IBinder.FIRST_CALL_TRANSACTION + 10
    private const val TX_WINDOW_ACCESS = IBinder.FIRST_CALL_TRANSACTION + 11
    private const val TX_SCREEN_CAPTURE = IBinder.FIRST_CALL_TRANSACTION + 12
    private const val TX_SCREEN_SLEEP = IBinder.FIRST_CALL_TRANSACTION + 13
    private const val TX_RESIZE_DEX = IBinder.FIRST_CALL_TRANSACTION + 14

    private val lock = Any()
    private val rng = SecureRandom()
    private val clientToken = Binder()
    private var remote: IBinder? = null
    private var deathRecipient: IBinder.DeathRecipient? = null
    private var lastStatus: JSONObject = emptyStatus()

    private fun emptyStatus(): JSONObject = JSONObject()
        .put("ready", false)
        .put("pid", 0)
        .put("has_trusted_display", false)
        .put("fd_verified", false)

    fun onBinderReceived(binder: IBinder) {
        synchronized(lock) {
            unlinkLocked()
            lastStatus = emptyStatus()
            val dr = IBinder.DeathRecipient {
                synchronized(lock) {
                    if (remote === binder) {
                        remote = null
                        deathRecipient = null
                        lastStatus = emptyStatus()
                    }
                }
                emitState(lastStatus)
            }
            try {
                binder.linkToDeath(dr, 0)
                remote = binder
                deathRecipient = dr
            } catch (e: Exception) {
                remote = null
                deathRecipient = null
                lastStatus = emptyStatus()
                emitState(lastStatus)
                return
            }
        }
        registerClient(binder)
        val st = refreshStatusLocked(binder)
        emitState(st)
    }

    fun status(): JSONObject {
        val b = synchronized(lock) { remote } ?: return synchronized(lock) { lastStatus }
        return refreshStatusLocked(b)
    }

    fun testSocketPair(): JSONObject {
        val b = synchronized(lock) { remote }
            ?: return JSONObject().put("ok", false).put("error", "daemon not connected")
        var localPfd: ParcelFileDescriptor? = null
        var remotePfd: ParcelFileDescriptor? = null
        try {
            val fd0 = java.io.FileDescriptor()
            val fd1 = java.io.FileDescriptor()
            Os.socketpair(OsConstants.AF_UNIX, OsConstants.SOCK_STREAM, 0, fd0, fd1)
            try {
                localPfd = ParcelFileDescriptor.dup(fd0)
                remotePfd = ParcelFileDescriptor.dup(fd1)
            } finally {
                try { Os.close(fd0) } catch (_: Throwable) {}
                try { Os.close(fd1) } catch (_: Throwable) {}
            }

            val payload = "ping".toByteArray(StandardCharsets.UTF_8)
            FileOutputStream(localPfd.fileDescriptor).write(payload)

            val data = Parcel.obtain()
            val reply = Parcel.obtain()
            try {
                data.writeInterfaceToken(DESCRIPTOR)
                remotePfd.writeToParcel(data, 0)
                b.transact(TX_ECHO_FD, data, reply, 0)
                reply.readException()
            } finally {
                data.recycle()
                reply.recycle()
                try { remotePfd.close() } catch (_: Throwable) {}
                remotePfd = null
            }

            val want = "DAEMON-OK:ping"
            val buf = ByteArray(64)
            val fin = FileInputStream(localPfd.fileDescriptor)
            var total = 0
            while (total < want.length && total < buf.size) {
                val n = fin.read(buf, total, buf.size - total)
                if (n <= 0) break
                total += n
            }
            val got = String(Arrays.copyOf(buf, total), StandardCharsets.UTF_8)
            val ok = got == want
            synchronized(lock) {
                if (remote !== b) return JSONObject().put("ok", false)
                lastStatus = JSONObject(lastStatus.toString()).put("fd_verified", ok)
            }
            emitState(status())
            return JSONObject().put("ok", ok).put("reply", got)
        } catch (e: Exception) {
            return JSONObject().put("ok", false).put("error", e.message ?: e.javaClass.simpleName)
        } finally {
            try { localPfd?.close() } catch (_: Throwable) {}
            try { remotePfd?.close() } catch (_: Throwable) {}
        }
    }

    /** Use only the attached service, off the UI thread, after local pairing approval or revocation. */
    fun windowAccess(enable: Boolean): Boolean {
        val b = synchronized(lock) { remote } ?: return false
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        return try {
            data.writeInterfaceToken(DESCRIPTOR)
            data.writeInt(if (enable) 1 else 0)
            if (!b.transact(TX_WINDOW_ACCESS, data, reply, 0)) return false
            reply.readException()
            reply.readInt() == 1
        } catch (_: Exception) { false } finally { data.recycle(); reply.recycle() }
    }

    fun stopDaemon(): Boolean {
        val b = synchronized(lock) { remote } ?: return false
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        return try {
            data.writeInterfaceToken(DESCRIPTOR)
            b.transact(TX_STOP, data, reply, 0)
            reply.readException()
            synchronized(lock) {
                if (remote !== b) return true
                unlinkLocked()
                lastStatus = emptyStatus()
            }
            emitState(emptyStatus())
            true
        } catch (_: Exception) {
            false
        } finally {
            data.recycle()
            reply.recycle()
        }
    }

    /**
     * Opens a scrcpy-server session in the daemon and returns the local ends of its socketpairs as
     * raw descriptors (`video_fd`, `ctrl_fd`, `audio_fd`) that the Go Companion in this same process
     * adopts, so stream bytes cross no extra local socket or copy thread here.
     * Ownership: each returned descriptor is detached and belongs to the caller, who must close it.
     */
    fun openSession(
        maxSize: Int,
        bitRate: Int,
        maxFps: Int,
        codec: String,
        newDisplay: String,
        hideDecorations: Boolean,
        flexDisplay: Boolean,
        displayId: Int,
        control: Boolean,
        startApp: String = "",
        audio: Boolean = false,
        videoSource: String = "",
        cameraFacing: String = "",
        cameraSize: String = "",
        cameraFps: Int = 0,
        audioSource: String = "",
        policy: String = "",
        generation: String = ""
    ): JSONObject {
        val b = synchronized(lock) { remote }
            ?: return JSONObject().put("ok", false).put("error", "uid=2000 daemon is not attached")
        val sid = String.format("%08x", rng.nextInt(0x7fffffff))
        var vid: Array<ParcelFileDescriptor>? = null
        var ctrl: Array<ParcelFileDescriptor>? = null
        var aud: Array<ParcelFileDescriptor>? = null
        try {
            vid = socketPair()
            if (control) ctrl = socketPair()
            if (audio) aud = socketPair()
            val data = Parcel.obtain()
            val reply = Parcel.obtain()
            var res = ""
            try {
                data.writeInterfaceToken(DESCRIPTOR)
                data.writeString(sid)
                vid[1].writeToParcel(data, 0)
                data.writeInt(if (ctrl != null) 1 else 0)
                ctrl?.get(1)?.writeToParcel(data, 0)
                data.writeInt(maxSize)
                data.writeInt(bitRate)
                data.writeInt(maxFps)
                data.writeString(codec)
                data.writeString(newDisplay)
                data.writeInt(if (hideDecorations) 1 else 0)
                data.writeInt(if (flexDisplay) 1 else 0)
                data.writeInt(displayId)
                data.writeString(startApp)
                data.writeInt(if (aud != null) 1 else 0)
                aud?.get(1)?.writeToParcel(data, 0)
                data.writeString(videoSource)
                data.writeString(cameraFacing)
                data.writeString(cameraSize)
                data.writeInt(cameraFps)
                data.writeString(audioSource)
                if (startApp.isNotEmpty()) {
                    require((policy == "isolated" || policy == "auto") && generation.matches(Regex("[0-9a-f]{16}")))
                    data.writeInt(3)
                    data.writeString(policy)
                    data.writeString(generation)
                }
                b.transact(TX_OPEN_SESSION, data, reply, 0)
                reply.readException()
                if (reply.dataAvail() > 0) res = reply.readString() ?: ""
            } finally {
                data.recycle()
                reply.recycle()
                for (p in listOfNotNull(vid[1], ctrl?.get(1), aud?.get(1))) {
                    try { p.close() } catch (_: Throwable) {}
                }
            }
            val out = JSONObject()
                .put("ok", true)
                .put("session_id", sid)
                .put("video_fd", vid[0].detachFd())
                .put("ctrl_fd", ctrl?.get(0)?.detachFd() ?: -1)
                .put("audio_fd", aud?.get(0)?.detachFd() ?: -1)
            if (res.startsWith("{")) {
                val r = JSONObject(res)
                out.put("display_id", r.optInt("display_id", 0))
                    .put("app_receipt", r.optString("app_receipt", ""))
                    .put("dex_resumed", r.optBoolean("dex_resumed", false))
                    .put("dex_token", r.optString("dex_token", ""))
            }
            return out
        } catch (e: Exception) {
            for (p in listOfNotNull(vid?.get(0), vid?.get(1), ctrl?.get(0), ctrl?.get(1), aud?.get(0), aud?.get(1))) {
                try { p.close() } catch (_: Throwable) {}
            }
            return JSONObject().put("ok", false).put("error", e.message ?: e.javaClass.simpleName)
        }
    }

    fun closeSession(sessionId: String): Boolean {
        val b = synchronized(lock) { remote } ?: return false
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        return try {
            data.writeInterfaceToken(DESCRIPTOR)
            data.writeString(sessionId)
            b.transact(TX_CLOSE_SESSION, data, reply, 0)
            reply.readException()
            true
        } catch (_: Exception) {
            false
        } finally {
            data.recycle()
            reply.recycle()
        }
    }

    /** Hand the read end to Go and close both local descriptors on failure. */
    fun captureScreen(): Int = try {
        val pipe = ParcelFileDescriptor.createPipe()
        pipe[0].use { reader ->
            pipe[1].use { writer ->
                if (simpleCall(TX_SCREEN_CAPTURE) { writer.writeToParcel(it, 0) } == "1") reader.detachFd() else -1
            }
        }
    } catch (_: Exception) { -1 }

    /** Requests a single sleep key with no caller-provided key code. */
    fun sleepScreen(): Boolean = simpleCall(TX_SCREEN_SLEEP) {} == "1"

    /** Ends the DeX desktop the daemon keeps for a while after its stream closed, when token names it. */
    fun dropDeX(token: String): Boolean = simpleCall(TX_DROP_DEX) { it.writeString(token) } != null

    /** Resizes the active Native DeX loopback identified by token. */
    fun resizeDeX(token: String, width: Int, height: Int, dpi: Int): Boolean =
        simpleCall(TX_RESIZE_DEX) {
            it.writeString(token)
            it.writeInt(width)
            it.writeInt(height)
            it.writeInt(dpi)
        } == "1"

    /** Asks the daemon to turn Wireless debugging off (it never turns it on). */
    fun wirelessDebugOff(): Boolean {
        val reply = simpleCall(TX_WIFI_DEBUG_OFF) {} ?: return false
        return reply == "1"
    }

    /**
     * Streams the file at path to the daemon: kind "scrcpy" or "helper" restores that copy, "apk"
     * installs a Companion update. Returns the daemon's JSON answer, or an error object.
     */
    fun sendFile(kind: String, path: String): JSONObject {
        val b = synchronized(lock) { remote }
            ?: return JSONObject().put("ok", false).put("error", "uid=2000 daemon is not attached")
        var pair: Array<ParcelFileDescriptor>? = null
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        return try {
            pair = socketPair()
            val local = pair[0]
            Thread {
                try {
                    FileInputStream(path).use { fin ->
                        FileOutputStream(local.fileDescriptor).use { fout -> fin.copyTo(fout, 64 * 1024) }
                    }
                } catch (_: Throwable) {
                } finally {
                    try { local.close() } catch (_: Throwable) {}
                }
            }.apply {
                isDaemon = true
                start()
            }
            data.writeInterfaceToken(DESCRIPTOR)
            val code = if (kind == "apk") TX_INSTALL_APK else TX_RESTORE_FILE
            if (code == TX_RESTORE_FILE) data.writeString(kind)
            pair[1].writeToParcel(data, 0)
            try { pair[1].close() } catch (_: Throwable) {}
            b.transact(code, data, reply, 0)
            reply.readException()
            val raw = if (reply.dataAvail() > 0) reply.readString() ?: "" else ""
            if (raw.startsWith("{")) JSONObject(raw) else JSONObject().put("ok", true)
        } catch (e: Exception) {
            try { pair?.get(0)?.close() } catch (_: Throwable) {}
            JSONObject().put("ok", false).put("error", e.message ?: e.javaClass.simpleName)
        } finally {
            data.recycle()
            reply.recycle()
        }
    }

    private fun simpleCall(code: Int, write: (Parcel) -> Unit): String? {
        val b = synchronized(lock) { remote } ?: return null
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        return try {
            data.writeInterfaceToken(DESCRIPTOR)
            write(data)
            b.transact(code, data, reply, 0)
            reply.readException()
            if (reply.dataAvail() >= 4) reply.readInt().toString() else ""
        } catch (_: Exception) {
            null
        } finally {
            data.recycle()
            reply.recycle()
        }
    }

    private fun socketPair(): Array<ParcelFileDescriptor> {
        val fd0 = java.io.FileDescriptor()
        val fd1 = java.io.FileDescriptor()
        Os.socketpair(OsConstants.AF_UNIX, OsConstants.SOCK_STREAM, 0, fd0, fd1)
        try {
            return arrayOf(ParcelFileDescriptor.dup(fd0), ParcelFileDescriptor.dup(fd1))
        } finally {
            try { Os.close(fd0) } catch (_: Throwable) {}
            try { Os.close(fd1) } catch (_: Throwable) {}
        }
    }

    fun listApps(knownPackagesCsv: String = ""): String {
        val b = synchronized(lock) { remote } ?: return "[]"
        var localPfd: ParcelFileDescriptor? = null
        var remotePfd: ParcelFileDescriptor? = null
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        return try {
            val fd0 = java.io.FileDescriptor()
            val fd1 = java.io.FileDescriptor()
            Os.socketpair(OsConstants.AF_UNIX, OsConstants.SOCK_STREAM, 0, fd0, fd1)
            try {
                localPfd = ParcelFileDescriptor.dup(fd0)
                remotePfd = ParcelFileDescriptor.dup(fd1)
            } finally {
                try { Os.close(fd0) } catch (_: Throwable) {}
                try { Os.close(fd1) } catch (_: Throwable) {}
            }

            data.writeInterfaceToken(DESCRIPTOR)
            data.writeInt(1)
            remotePfd.writeToParcel(data, 0)
            data.writeString(knownPackagesCsv)
            b.transact(TX_LIST_APPS, data, reply, 0)
            reply.readException()
            try { remotePfd.close() } catch (_: Throwable) {}
            remotePfd = null

            val baos = java.io.ByteArrayOutputStream(64 * 1024)
            val buf = ByteArray(32 * 1024)
            FileInputStream(localPfd.fileDescriptor).use { fin ->
                while (baos.size() < 20 * 1024 * 1024) {
                    val n = fin.read(buf)
                    if (n <= 0) break
                    baos.write(buf, 0, n)
                }
            }
            val raw = baos.toString("UTF-8").trim()
            if (raw.startsWith("[")) raw else "[]"
        } catch (_: Exception) {
            "[]"
        } finally {
            data.recycle()
            reply.recycle()
            try { localPfd?.close() } catch (_: Throwable) {}
            try { remotePfd?.close() } catch (_: Throwable) {}
        }
    }

    private fun registerClient(binder: IBinder) {
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        try {
            data.writeInterfaceToken(DESCRIPTOR)
            data.writeStrongBinder(clientToken)
            binder.transact(TX_REGISTER_CLIENT, data, reply, 0)
            reply.readException()
        } catch (_: Exception) {
        } finally {
            data.recycle()
            reply.recycle()
        }
    }

    private fun refreshStatusLocked(binder: IBinder): JSONObject {
        val data = Parcel.obtain()
        val reply = Parcel.obtain()
        try {
            data.writeInterfaceToken(DESCRIPTOR)
            binder.transact(TX_PING, data, reply, 0)
            reply.readException()
            val raw = reply.readString() ?: "{}"
            val parsed = JSONObject(raw)
            val out = JSONObject()
                .put("ready", parsed.optBoolean("ok", false))
                .put("pid", parsed.optInt("pid", 0))
                .put("has_trusted_display", parsed.optBoolean("has_trusted_display", false))
                .put("proto", parsed.optInt("proto", 1))
                .put("parked_dex", parsed.optBoolean("parked_dex", false))
            synchronized(lock) {
                if (remote !== binder) return lastStatus
                out.put("fd_verified", lastStatus.optBoolean("fd_verified", false))
                lastStatus = out
                return out
            }
        } catch (_: Exception) {
            synchronized(lock) {
                if (remote !== binder) return lastStatus
                unlinkLocked()
                lastStatus = emptyStatus()
                return lastStatus
            }
        } finally {
            data.recycle()
            reply.recycle()
        }
    }

    private fun unlinkLocked() {
        val b = remote
        val dr = deathRecipient
        if (b != null && dr != null) {
            try { b.unlinkToDeath(dr, 0) } catch (_: Throwable) {}
        }
        remote = null
        deathRecipient = null
    }

    private fun emitState(st: JSONObject) {
        if (!eventsReady) return
        try {
            PluginHost.emit("androfusePower", "daemon", st)
        } catch (_: Throwable) {}
    }
}
