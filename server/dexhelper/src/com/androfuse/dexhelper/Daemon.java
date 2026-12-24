package com.androfuse.dexhelper;

import android.os.SystemClock;

import android.content.AttributionSource;
import android.content.Context;
import android.content.pm.PackageManager;
import android.hardware.display.DisplayManager;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.Binder;
import android.os.Build;
import android.os.Bundle;
import android.os.IBinder;
import android.os.Parcel;
import android.os.ParcelFileDescriptor;
import android.os.Process;
import android.os.RemoteException;
import android.system.Os;
import android.system.StructStat;
import android.view.Display;

import java.io.BufferedReader;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.EOFException;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.io.RandomAccessFile;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.nio.channels.FileLock;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Persistent zero-idle-wakeup UID 2000 daemon (`PLAN` §9.2) for AndroFuse.
 *
 * Pushes a scoped `IBinder` interface to the AndroFuse Companion app via
 * `IActivityManager.getContentProviderExternal` + `IContentProvider.call("sendBinder")`,
 * authenticates every transaction via kernel `Binder.getCallingUid()`, verifies zero-copy
 * `Os.socketpair` `ParcelFileDescriptor` transfers, and supervises `scrcpy-server v5.0.1`
 * video/control streams over those FDs without opening TCP ports or exposing arbitrary shell execution.
 */
final class Daemon {

    private static final String DESCRIPTOR = "com.androfuse.daemon.IDaemon";
    private static final String LOCK_PATH = "/data/local/tmp/androfuse-daemon.lock";
    private static final String DEX_HELPER_PATH = "/data/local/tmp/androfuse-dex-helper.jar";
    private static final String SCRCPY_SERVER_PATH = "/data/local/tmp/androfuse-scrcpy-server.jar";
    private static final String SCRCPY_VERSION = "5.0.1";
    private static final String DEFAULT_PKG = "com.yuanzhe.androfuse";
    private static final String DEFAULT_AUTHORITY = "com.yuanzhe.androfuse.daemon";

    private static final int TX_PING = IBinder.FIRST_CALL_TRANSACTION;
    private static final int TX_REGISTER_CLIENT = IBinder.FIRST_CALL_TRANSACTION + 1;
    private static final int TX_ECHO_FD = IBinder.FIRST_CALL_TRANSACTION + 2;
    private static final int TX_STOP = IBinder.FIRST_CALL_TRANSACTION + 3;
    private static final int TX_OPEN_SESSION = IBinder.FIRST_CALL_TRANSACTION + 4;
    private static final int TX_CLOSE_SESSION = IBinder.FIRST_CALL_TRANSACTION + 5;
    private static final int TX_LIST_APPS = IBinder.FIRST_CALL_TRANSACTION + 6;
    private static final int TX_WIFI_DEBUG_OFF = IBinder.FIRST_CALL_TRANSACTION + 7;
    private static final int TX_RESTORE_FILE = IBinder.FIRST_CALL_TRANSACTION + 8;
    private static final int TX_INSTALL_APK = IBinder.FIRST_CALL_TRANSACTION + 9;
    private static final int TX_DROP_DEX = IBinder.FIRST_CALL_TRANSACTION + 10;
    private static final int TX_WINDOW_ACCESS = IBinder.FIRST_CALL_TRANSACTION + 11;
    private static final int TX_SCREEN_CAPTURE = IBinder.FIRST_CALL_TRANSACTION + 12;
    private static final int TX_SCREEN_SLEEP = IBinder.FIRST_CALL_TRANSACTION + 13;
    private static final int TX_RESIZE_DEX = IBinder.FIRST_CALL_TRANSACTION + 14;

    /**
     * PROTO is the daemon's feature level reported in TX_PING: 2 adds session audio, camera
     * sources, the open-session reply, DeX grace/resume/attach, Wireless debugging off, copy
     * restore and Companion updates. Level 3 adds isolated receipts, 4 adds ordinary displays and
     * a Companion-only local pairing transaction, and 5 adds per-UID isolated app-window audio and
     * live Native DeX resize.
     */
    private static final int PROTO = 5;
    private static final String APP_SERVER = "/data/local/tmp/androfuse-app-server.jar";
    private static final String APP_SHA256 = "451d8e431662b9519c4e03aa3942f1cd2dbe70310a03325ec9ef6aafd303ea7a";
    /** SCRCPY_SHA256 pins the official scrcpy-server v5.0.1 release (tools/fetchdeps). */
    private static final String SCRCPY_SHA256 = "764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536";
    private static final String UPDATE_APK_PATH = "/data/local/tmp/androfuse-companion-update.apk";
    private static final long DEX_GRACE_MS = 30_000L;
    private static final long MAX_RESTORE_BYTES = 8L << 20;
    private static final long MAX_APK_BYTES = 256L << 20;

    private static String verifyAndHashJar(String path) throws Exception {
        StructStat st = Os.stat(path);
        int selfUid = Os.getuid();
        if (st.st_uid != selfUid && st.st_uid != 0) {
            throw new SecurityException("Untrusted owner UID " + st.st_uid + " for " + path);
        }
        if ((st.st_mode & 0x0002) != 0) {
            throw new SecurityException("World-writable JAR rejected: " + path);
        }
        MessageDigest md = MessageDigest.getInstance("SHA-256");
        byte[] buf = new byte[32 * 1024];
        try (FileInputStream in = new FileInputStream(path)) {
            int n;
            while ((n = in.read(buf)) > 0) {
                md.update(buf, 0, n);
            }
        }
        byte[] digest = md.digest();
        StringBuilder hex = new StringBuilder(digest.length * 2);
        for (byte b : digest) {
            int v = b & 0xff;
            if (v < 0x10) {
                hex.append('0');
            }
            hex.append(Integer.toHexString(v));
        }
        return hex.toString();
    }

    private static String verifyPinnedJar(String path, String expectedSha256) throws Exception {
        String actual = verifyAndHashJar(path);
        if (expectedSha256 != null && !expectedSha256.isEmpty() && !expectedSha256.equalsIgnoreCase(actual)) {
            throw new SecurityException("JAR integrity mismatch for " + path);
        }
        return actual;
    }

    private Daemon() {}

    static void run(String[] args) throws Exception {
        String pkg = DEFAULT_PKG;
        String authority = DEFAULT_AUTHORITY;
        for (int i = 1; i < args.length; i++) {
            if ("--pkg".equals(args[i]) && i + 1 < args.length) {
                pkg = args[++i].trim();
            } else if ("--authority".equals(args[i]) && i + 1 < args.length) {
                authority = args[++i].trim();
            }
        }
        if (pkg.isEmpty() || authority.isEmpty()) {
            throw new IllegalArgumentException("daemon expects non-empty --pkg and --authority");
        }

        RandomAccessFile lockFile = new RandomAccessFile(LOCK_PATH, "rw");
        FileLock lock = lockFile.getChannel().tryLock();
        if (lock == null) {
            lockFile.close();
            throw new IllegalStateException("another AndroFuse daemon holds " + LOCK_PATH);
        }

        Context sysCtx = Main.getSystemContextWorkaround();
        PackageManager pm = sysCtx.getPackageManager();
        if (pm == null) {
            throw new IllegalStateException("PackageManager unavailable");
        }
        int expectedUid = pm.getPackageUid(pkg, 0);
        boolean hasTrustedDisplay = pm.checkPermission("android.permission.ADD_TRUSTED_DISPLAY", "com.android.shell")
            == PackageManager.PERMISSION_GRANTED;

        String helperSha = verifyAndHashJar(DEX_HELPER_PATH);
        String scrcpySha = new File(SCRCPY_SERVER_PATH).isFile() ? verifyAndHashJar(SCRCPY_SERVER_PATH) : "";

        CountDownLatch stopLatch = new CountDownLatch(1);
        DaemonBinder binder = new DaemonBinder(sysCtx, pkg, authority, expectedUid, hasTrustedDisplay, helperSha, scrcpySha, stopLatch);

        try {
            pushBinderWithRetry(authority, binder, 15_000L);
            System.out.println("AFDEX1|DAEMON|READY|" + Process.myPid() + "|" + Os.getuid() + "|" + hasTrustedDisplay);
            System.out.flush();
            stopLatch.await();
        } finally {
            binder.closeAllSessions();
            try { lock.release(); } catch (Throwable ignored) {}
            try { lockFile.close(); } catch (Throwable ignored) {}
        }
    }

    private static void pushBinderWithRetry(String authority, IBinder binder, long timeoutMs) throws Exception {
        long deadline = System.currentTimeMillis() + timeoutMs;
        Throwable lastErr = null;
        while (true) {
            try {
                pushBinderOnce(authority, binder);
                return;
            } catch (Throwable t) {
                lastErr = t;
                if (System.currentTimeMillis() >= deadline) {
                    throw new IllegalStateException("pushBinder to " + authority + " failed: " + lastErr, lastErr);
                }
                Thread.sleep(300L);
            }
        }
    }

    private static void pushBinderOnce(String authority, IBinder daemonBinder) throws Exception {
        Class<?> amCls = Class.forName("android.app.ActivityManager");
        Object am = amCls.getMethod("getService").invoke(null);
        if (am == null) {
            throw new IllegalStateException("ActivityManager.getService() returned null");
        }

        IBinder token = new Binder();
        Object holder = null;
        try {
            holder = getContentProviderExternal(am, authority, token);
            if (holder == null) {
                throw new IllegalStateException("getContentProviderExternal(" + authority + ") returned null");
            }
            Field pf = holder.getClass().getField("provider");
            Object provider = pf.get(holder);
            if (provider == null) {
                throw new IllegalStateException("ContentProviderHolder.provider is null for " + authority);
            }

            Bundle extras = new Bundle();
            extras.putBinder("binder", daemonBinder);
            invokeProviderCall(provider, authority, "sendBinder", null, extras);
        } finally {
            if (holder != null) {
                removeContentProviderExternal(am, authority, token);
            }
        }
    }

    private static Object getContentProviderExternal(Object am, String authority, IBinder token) throws Exception {
        Class<?> cls = am.getClass();
        try {
            Method m = cls.getMethod("getContentProviderExternal", String.class, int.class, IBinder.class, String.class);
            return m.invoke(am, authority, 0, token, "androfuse-daemon");
        } catch (NoSuchMethodException ignored) {
            Method m = cls.getMethod("getContentProviderExternal", String.class, int.class, IBinder.class);
            return m.invoke(am, authority, 0, token);
        }
    }

    private static void removeContentProviderExternal(Object am, String authority, IBinder token) {
        Class<?> cls = am.getClass();
        try {
            cls.getMethod("removeContentProviderExternal", String.class, IBinder.class).invoke(am, authority, token);
        } catch (Throwable ignored) {
            try {
                cls.getMethod("removeContentProviderExternal", String.class).invoke(am, authority);
            } catch (Throwable ignored2) {}
        }
    }

    private static void invokeProviderCall(Object provider, String authority, String method, String arg, Bundle extras) throws Exception {
        Class<?> cls = provider.getClass();
        for (Method m : cls.getMethods()) {
            if (!"call".equals(m.getName())) {
                continue;
            }
            Class<?>[] pt = m.getParameterTypes();
            if (Build.VERSION.SDK_INT >= 31
                && pt.length == 5
                && AttributionSource.class.isAssignableFrom(pt[0])
                && pt[1] == String.class
                && pt[2] == String.class
                && pt[3] == String.class
                && pt[4] == Bundle.class) {
                AttributionSource attr = new AttributionSource.Builder(Os.getuid())
                    .setPackageName("com.android.shell")
                    .build();
                m.invoke(provider, attr, authority, method, arg, extras);
                return;
            }
            if (pt.length == 6
                && pt[0] == String.class
                && pt[1] == String.class
                && pt[2] == String.class
                && pt[3] == String.class
                && pt[4] == String.class
                && pt[5] == Bundle.class) {
                m.invoke(provider, "com.android.shell", null, authority, method, arg, extras);
                return;
            }
            if (pt.length == 5
                && pt[0] == String.class
                && pt[1] == String.class
                && pt[2] == String.class
                && pt[3] == String.class
                && pt[4] == Bundle.class) {
                m.invoke(provider, "com.android.shell", authority, method, arg, extras);
                return;
            }
        }
        throw new NoSuchMethodException("No compatible IContentProvider.call overload on " + cls.getName());
    }

    /** SessionOpts carries one TX_OPEN_SESSION request after validation of its raw parcel fields. */
    private static final class SessionOpts {
        int maxSize;
        int bitRate;
        int maxFps;
        String codec = "";
        String newDisplay = "";
        boolean hideDecorations;
        boolean flexDisplay;
        int displayId;
        String startApp = "";
        String generation = "", policy = "";
        ParcelFileDescriptor audioPfd;
        String videoSource = "";
        String cameraFacing = "";
        String cameraSize = "";
        int cameraFps;
        String audioSource = "";
    }

    /** ParkedDeX keeps a Native DeX loopback alive for DEX_GRACE_MS after its stream ended. */
    private static final class ParkedDeX {
        final java.lang.Process proc;
        final int displayId;
        final String token;

        ParkedDeX(java.lang.Process proc, int displayId, String token) {
            this.proc = proc;
            this.displayId = displayId;
            this.token = token;
        }
    }

    private static final class ActiveSession {
        final String id;
        final java.lang.Process proc;
        final ParcelFileDescriptor videoPfd;
        final ParcelFileDescriptor ctrlPfd;
        final ParcelFileDescriptor audioPfd;
        final LocalSocket videoSock;
        final LocalSocket ctrlSock;
        final LocalSocket audioSock;
        final int dexDisplayId;
        final String dexToken;
        /** dexProc is the `serve` (or `attach`) helper; closeSession parks it instead of stopping it. */
        volatile java.lang.Process dexProc;
        volatile AppGuard appGuard;
        volatile boolean closed;

        ActiveSession(
            String id,
            java.lang.Process proc,
            java.lang.Process dexProc,
            int dexDisplayId,
            String dexToken,
            ParcelFileDescriptor videoPfd,
            ParcelFileDescriptor ctrlPfd,
            ParcelFileDescriptor audioPfd,
            LocalSocket videoSock,
            LocalSocket ctrlSock,
            LocalSocket audioSock
        ) {
            this.id = id;
            this.proc = proc;
            this.dexProc = dexProc;
            this.dexDisplayId = dexDisplayId;
            this.dexToken = dexToken;
            this.videoPfd = videoPfd;
            this.ctrlPfd = ctrlPfd;
            this.audioPfd = audioPfd;
            this.videoSock = videoSock;
            this.ctrlSock = ctrlSock;
            this.audioSock = audioSock;
        }

        void close() {
            if (closed) {
                return;
            }
            closed = true;
            AppGuard g = appGuard;
            appGuard = null;
            if (g != null) {
                try { g.close(); } catch (Throwable ignored) {}
            }
            try { if (videoSock != null) videoSock.close(); } catch (Throwable ignored) {}
            try { if (ctrlSock != null) ctrlSock.close(); } catch (Throwable ignored) {}
            try { if (audioSock != null) audioSock.close(); } catch (Throwable ignored) {}
            try { if (videoPfd != null) videoPfd.close(); } catch (Throwable ignored) {}
            try { if (ctrlPfd != null) ctrlPfd.close(); } catch (Throwable ignored) {}
            try { if (audioPfd != null) audioPfd.close(); } catch (Throwable ignored) {}
            try {
                if (proc != null && proc.isAlive()) {
                    proc.destroy();
                    if (!proc.waitFor(500L, TimeUnit.MILLISECONDS)) {
                        proc.destroyForcibly();
                    }
                }
            } catch (Throwable ignored) {
                try { if (proc != null) proc.destroyForcibly(); } catch (Throwable ignored2) {}
            }
            java.lang.Process dp = dexProc;
            dexProc = null;
            stopDexProc(dp);
        }
    }

    /** stopDexProc asks a `serve`/`attach` helper to tear its DeX display down, killing it if it hangs. */
    private static void stopDexProc(java.lang.Process dexProc) {
        if (dexProc == null) {
            return;
        }
        try {
            if (dexProc.isAlive()) {
                try {
                    synchronized (dexProc) {
                        OutputStream os = dexProc.getOutputStream();
                        os.write("STOP\n".getBytes(StandardCharsets.UTF_8));
                        os.flush();
                    }
                } catch (Throwable ignored) {}
                if (!dexProc.waitFor(1500L, TimeUnit.MILLISECONDS)) {
                    dexProc.destroyForcibly();
                }
            }
        } catch (Throwable ignored) {
            try { dexProc.destroyForcibly(); } catch (Throwable ignored2) {}
        }
    }

    private static final class DaemonBinder extends Binder {
        private final Context sysCtx;
        private final String pkg;
        private final String authority;
        private final int expectedUid;
        private final boolean hasTrustedDisplay;
        private final String helperSha256;
        private String scrcpySha256;
        private final CountDownLatch stopLatch;
        private final SecureRandom rng = new SecureRandom();
        private final Object clientLock = new Object();
        private final AtomicBoolean capturing = new AtomicBoolean();
        private final Object sessionLock = new Object();
        private final Map<String, ActiveSession> sessions = new HashMap<>();
        /** parked is the one Native DeX loopback waiting DEX_GRACE_MS to be resumed (guarded by sessionLock). */
        private ParkedDeX parked;
        private final Object installLock = new Object();
        private boolean installing;
        private IBinder clientToken;
        private IBinder.DeathRecipient clientDeath;
        private boolean reattaching;

        DaemonBinder(Context sysCtx, String pkg, String authority, int expectedUid, boolean hasTrustedDisplay, String helperSha256, String scrcpySha256, CountDownLatch stopLatch) {
            this.sysCtx = sysCtx;
            this.pkg = pkg;
            this.authority = authority;
            this.expectedUid = expectedUid;
            this.hasTrustedDisplay = hasTrustedDisplay;
            this.helperSha256 = helperSha256;
            this.scrcpySha256 = scrcpySha256;
            this.stopLatch = stopLatch;
        }

        private void enforceCaller() {
            int callingUid = Binder.getCallingUid();
            if (callingUid != expectedUid) {
                throw new SecurityException("Unauthorized caller UID " + callingUid + " (expected " + expectedUid + ")");
            }
        }

        private String statusJson() {
            int active;
            boolean hasParked;
            synchronized (sessionLock) {
                active = sessions.size();
                hasParked = parked != null;
            }
            return "{"
                + "\"ok\":true,"
                + "\"pid\":" + Process.myPid() + ","
                + "\"uid\":" + Os.getuid() + ","
                + "\"sdk\":" + Build.VERSION.SDK_INT + ","
                + "\"proto\":" + PROTO + ","
                + "\"has_trusted_display\":" + hasTrustedDisplay + ","
                + "\"active_sessions\":" + active + ","
                + "\"parked_dex\":" + hasParked
                + "}";
        }

        @Override
        protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
            if (code == INTERFACE_TRANSACTION) {
                reply.writeString(DESCRIPTOR);
                return true;
            }
            switch (code) {
                case TX_PING: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    reply.writeNoException();
                    reply.writeString(statusJson());
                    return true;
                }
                case TX_REGISTER_CLIENT: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    IBinder token = data.readStrongBinder();
                    registerClientLocked(token);
                    reply.writeNoException();
                    return true;
                }
                case TX_ECHO_FD: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    ParcelFileDescriptor pfd = ParcelFileDescriptor.CREATOR.createFromParcel(data);
                    if (pfd == null) {
                        throw new IllegalArgumentException("missing ParcelFileDescriptor");
                    }
                    try (ParcelFileDescriptor owned = pfd) {
                        FileInputStream in = new FileInputStream(owned.getFileDescriptor());
                        FileOutputStream out = new FileOutputStream(owned.getFileDescriptor());
                        byte[] buf = new byte[4096];
                        int n = in.read(buf);
                        String msg = n > 0 ? new String(Arrays.copyOf(buf, n), StandardCharsets.UTF_8) : "";
                        out.write(("DAEMON-OK:" + msg).getBytes(StandardCharsets.UTF_8));
                        out.flush();
                    } catch (Throwable t) {
                        throw new IllegalStateException("echo fd failed: " + t.getMessage(), t);
                    }
                    reply.writeNoException();
                    return true;
                }
                case TX_OPEN_SESSION: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    String sessionId = data.readString();
                    ParcelFileDescriptor videoPfd = ParcelFileDescriptor.CREATOR.createFromParcel(data);
                    boolean hasCtrl = data.readInt() != 0;
                    ParcelFileDescriptor ctrlPfd = hasCtrl ? ParcelFileDescriptor.CREATOR.createFromParcel(data) : null;
                    SessionOpts o = new SessionOpts();
                    o.maxSize = data.readInt();
                    o.bitRate = data.readInt();
                    o.maxFps = data.readInt();
                    o.codec = data.readString();
                    o.newDisplay = data.readString();
                    o.hideDecorations = data.readInt() != 0;
                    o.flexDisplay = data.readInt() != 0;
                    o.displayId = data.readInt();
                    o.startApp = data.dataAvail() > 0 ? data.readString() : "";
                    // PROTO 2 fields follow; a PROTO 1 Companion stops after startApp.
                    if (data.dataAvail() > 0) {
                        boolean hasAudio = data.readInt() != 0;
                        o.audioPfd = hasAudio ? ParcelFileDescriptor.CREATOR.createFromParcel(data) : null;
                        o.videoSource = data.readString();
                        o.cameraFacing = data.readString();
                        o.cameraSize = data.readString();
                        o.cameraFps = data.readInt();
                        o.audioSource = data.readString();
                        if (data.dataAvail() > 0 && data.readInt() == 3) {
                            o.policy = data.readString();
                            o.generation = data.readString();
                        }
                    }
                    String res = openSession(sessionId, videoPfd, ctrlPfd, o);
                    reply.writeNoException();
                    reply.writeString(res);
                    return true;
                }
                case TX_CLOSE_SESSION: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    String sessionId = data.readString();
                    closeSession(sessionId);
                    reply.writeNoException();
                    return true;
                }
                case TX_SCREEN_CAPTURE: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    ParcelFileDescriptor out = ParcelFileDescriptor.CREATOR.createFromParcel(data);
                    boolean ok = captureScreen(out);
                    reply.writeNoException();
                    reply.writeInt(ok ? 1 : 0);
                    return true;
                }
                case TX_SCREEN_SLEEP: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    boolean ok = sleepScreen();
                    reply.writeNoException();
                    reply.writeInt(ok ? 1 : 0);
                    return true;
                }
                case TX_WINDOW_ACCESS: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    int action = data.readInt();
                    if (action != 0 && action != 1) throw new IllegalArgumentException("unknown display operation");
                    boolean ok = manageWindowAccess(action == 1);
                    reply.writeNoException();
                    reply.writeInt(ok ? 1 : 0);
                    return true;
                }
                case TX_DROP_DEX: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    dropParked(data.readString());
                    reply.writeNoException();
                    return true;
                }
                case TX_RESIZE_DEX: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    String token = data.readString();
                    int w = data.readInt();
                    int h = data.readInt();
                    int dpi = data.readInt();
                    boolean ok = resizeDeX(token, w, h, dpi);
                    reply.writeNoException();
                    reply.writeInt(ok ? 1 : 0);
                    return true;
                }
                case TX_WIFI_DEBUG_OFF: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    boolean off = wirelessDebuggingOff();
                    reply.writeNoException();
                    reply.writeInt(off ? 1 : 0);
                    return true;
                }
                case TX_RESTORE_FILE: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    String kind = data.readString();
                    ParcelFileDescriptor in = ParcelFileDescriptor.CREATOR.createFromParcel(data);
                    String res = restoreCopy(kind, in);
                    reply.writeNoException();
                    reply.writeString(res);
                    return true;
                }
                case TX_INSTALL_APK: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    ParcelFileDescriptor in = ParcelFileDescriptor.CREATOR.createFromParcel(data);
                    String res = receiveCompanionUpdate(in);
                    reply.writeNoException();
                    reply.writeString(res);
                    return true;
                }
                case TX_STOP: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    closeAllSessions();
                    unregisterClientLocked();
                    reply.writeNoException();
                    stopLatch.countDown();
                    return true;
                }
                case TX_LIST_APPS: {
                    data.enforceInterface(DESCRIPTOR);
                    enforceCaller();
                    boolean useFd = data.dataAvail() > 0 && data.readInt() == 1;
                    if (useFd) {
                        ParcelFileDescriptor outPfd = ParcelFileDescriptor.CREATOR.createFromParcel(data);
                        String skipCsv = data.dataAvail() > 0 ? data.readString() : "";
                        reply.writeNoException();
                        if (outPfd != null) {
                            streamAppsJsonToFd(outPfd, skipCsv);
                        }
                    } else {
                        String json = listAppsJson();
                        reply.writeNoException();
                        reply.writeString(json);
                    }
                    return true;
                }
                default:
                    return super.onTransact(code, data, reply, flags);
            }
        }

        /**
         * Starts one scrcpy-server session for the Companion and pumps its sockets onto the FDs it passed.
         *
         * <p>Inputs: o.newDisplay may be "dex[:WxH/DPI]" (Native DeX loopback), "attach:TOKEN:PORT" (take
         * over a `serve` an adb session started, for USB→Enhanced mode handoff) or a virtual display spec.
         * Returns: a JSON object with the stream's display id, whether a parked DeX was resumed, and the
         * DeX token TX_DROP_DEX ends it with.
         * Notes: the only DeX loopback a phone can run is parked for DEX_GRACE_MS when its stream ends and
         * any later DeX request resumes it, so a network switch keeps the user's desktop.
         */
        private String openSession(String sessionId, ParcelFileDescriptor videoPfd, ParcelFileDescriptor ctrlPfd, SessionOpts o) {
            ParcelFileDescriptor audioPfd = o.audioPfd;
            if (sessionId == null || !sessionId.matches("[A-Za-z0-9_-]{4,32}")) {
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                throw new IllegalArgumentException("invalid sessionId");
            }
            if (videoPfd == null) {
                closeQuiet(ctrlPfd, audioPfd);
                throw new IllegalArgumentException("missing video ParcelFileDescriptor");
            }
            String safeCodec = "h265".equalsIgnoreCase(o.codec) ? "h265" : "h264";
            String safeNewDisplay = o.newDisplay == null ? "" : o.newDisplay.trim();
            String safeStartApp = o.startApp == null ? "" : o.startApp.trim();
            if (!safeStartApp.isEmpty() && (!safeStartApp.matches("[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)+") || safeStartApp.length() > 128
                || !("isolated".equals(o.policy) || "auto".equals(o.policy)) || o.generation == null || !o.generation.matches("[0-9a-f]{16}")
                || !safeNewDisplay.matches("[0-9]+x[0-9]+/[0-9]+") || ctrlPfd == null || "camera".equals(o.videoSource))) {
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                throw new IllegalArgumentException("invalid start_app spec");
            }
            boolean isAttach = safeNewDisplay.startsWith("attach:");
            boolean isNativeDeX = safeNewDisplay.startsWith("dex") || isAttach;
            if (!safeNewDisplay.isEmpty()
                && !safeNewDisplay.matches("[0-9x/]{3,24}")
                && !safeNewDisplay.matches("dex(:[0-9]{3,4}x[0-9]{3,4}/[0-9]{2,3})?")
                && !safeNewDisplay.matches("attach:[A-Za-z0-9_-]{4,48}:[0-9]{1,5}")) {
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                throw new IllegalArgumentException("invalid new_display spec");
            }
            boolean isCamera = "camera".equals(o.videoSource);
            if (o.videoSource != null && !o.videoSource.isEmpty() && !isCamera && !"display".equals(o.videoSource)) {
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                throw new IllegalArgumentException("invalid video_source");
            }
            String facing = o.cameraFacing == null ? "" : o.cameraFacing.trim();
            String camSize = o.cameraSize == null ? "" : o.cameraSize.trim();
            String audioSource = o.audioSource == null ? "" : o.audioSource.trim();
            if ((!facing.isEmpty() && !facing.matches("front|back|external"))
                || (!camSize.isEmpty() && !camSize.matches("[0-9]{2,4}x[0-9]{2,4}"))
                || (!audioSource.isEmpty() && !audioSource.matches("output|playback|mic"))
                || (isCamera && isNativeDeX)) {
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                throw new IllegalArgumentException("invalid camera or audio spec");
            }
            int safeBitRate = o.bitRate > 0 ? Math.min(o.bitRate, 64_000_000) : 8_000_000;
            try {
                ensureScrcpyPinned();
            } catch (Throwable t) {
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                throw new SecurityException("scrcpy-server verification failed: " + t.getMessage(), t);
            }
            boolean wantCtrl = ctrlPfd != null;
            boolean wantAudio = audioPfd != null;
            int scid = rng.nextInt(0x7fffffff);
            String scidHex = String.format("%08x", scid);

            java.lang.Process dexProc = null;
            String dexToken = "";
            boolean resumed = false;
            int targetDisplayId = o.displayId;
            String scrcpyNewDisplay = safeNewDisplay;
            if (isNativeDeX) {
                ParkedDeX p = takeParked();
                if (p != null && !isAttach) {
                    dexProc = p.proc;
                    targetDisplayId = p.displayId;
                    dexToken = p.token;
                    resumed = true;
                    // A phone that went to sleep meanwhile stops drawing DeX too; `serve` woke it
                    // when it started, a resumed desktop has to do the same.
                    try {
                        runQuiet("/system/bin/input", "keyevent", "KEYCODE_WAKEUP");
                    } catch (Throwable ignored) {}
                } else {
                    if (p != null) {
                        stopDexProc(p.proc);
                    }
                    try {
                        DexServeHandle dh;
                        if (isAttach) {
                            String[] parts = safeNewDisplay.split(":");
                            dexToken = parts[1];
                            dh = attachDeXLoopback(dexToken, Integer.parseInt(parts[2]), helperSha256);
                        } else {
                            int dexW = 1920;
                            int dexH = 1080;
                            int dexDpi = 160;
                            if (safeNewDisplay.startsWith("dex:")) {
                                String spec = safeNewDisplay.substring(4);
                                int slash = spec.indexOf('/');
                                int xIdx = spec.indexOf('x');
                                dexW = Integer.parseInt(spec.substring(0, xIdx));
                                dexH = Integer.parseInt(spec.substring(xIdx + 1, slash));
                                dexDpi = Integer.parseInt(spec.substring(slash + 1));
                            }
                            dexToken = String.format("%016x", rng.nextLong());
                            dh = startDeXLoopback(dexToken, dexW, dexH, dexDpi, helperSha256);
                        }
                        dexProc = dh.proc;
                        targetDisplayId = dh.displayId;
                    } catch (Throwable t) {
                        closeQuiet(videoPfd, ctrlPfd, audioPfd);
                        throw new IllegalStateException("dexhelper serve failed: " + t.getMessage(), t);
                    }
                }
                scrcpyNewDisplay = "";
            }

            boolean isAppMode = !scrcpyNewDisplay.isEmpty() && !safeStartApp.isEmpty() && !isNativeDeX;

            List<String> cmd = new ArrayList<>();
            cmd.add("/system/bin/app_process");
            cmd.add("/");
            cmd.add("com.genymobile.scrcpy.Server");
            cmd.add(SCRCPY_VERSION);
            cmd.add("scid=" + scidHex);
            cmd.add("log_level=info");
            cmd.add("tunnel_forward=true");
            cmd.add("audio=" + wantAudio);
            cmd.add("video=true");
            cmd.add("control=" + wantCtrl);
            cmd.add("video_codec=" + safeCodec);
            cmd.add("video_bit_rate=" + safeBitRate);
            cmd.add("downsize_on_error=true");
            // Keep scrcpy-server.jar on disk across repeated 5G/daemon sessions; process exit
            // still releases any VirtualDisplay via binder death.
            cmd.add("cleanup=false");
            if (wantAudio) {
                cmd.add("audio_codec=raw");
                if (!audioSource.isEmpty()) {
                    cmd.add("audio_source=" + audioSource);
                }
            }
            if (isCamera) {
                cmd.add("video_source=camera");
                if (!facing.isEmpty()) {
                    cmd.add("camera_facing=" + facing);
                }
                if (!camSize.isEmpty()) {
                    cmd.add("camera_size=" + camSize);
                }
                if (o.cameraFps > 0) {
                    cmd.add("camera_fps=" + Math.min(o.cameraFps, 120));
                }
            } else {
                cmd.add("power_on=" + (!isAppMode));
                if (o.maxSize > 0) {
                    cmd.add("max_size=" + Math.min(o.maxSize, 4096));
                }
                if (o.maxFps > 0) {
                    cmd.add("max_fps=" + Math.min(o.maxFps, 120));
                }
                if (!scrcpyNewDisplay.isEmpty()) {
                    cmd.add("new_display=" + scrcpyNewDisplay);
                    if (o.flexDisplay) {
                        cmd.add("flex_display=true");
                    }
                    if (o.hideDecorations) {
                        cmd.add("vd_system_decorations=false");
                    }
                } else if (targetDisplayId > 0) {
                    cmd.add("display_id=" + targetDisplayId);
                }
            }

            java.lang.Process proc = null;
            LocalSocket videoSock = null;
            LocalSocket audioSock = null;
            LocalSocket ctrlSock = null;
            StringBuilder serverLog = new StringBuilder();
            String[] receipt = new String[1];
            int appId = 0;
            try {
                ProcessBuilder pb = new ProcessBuilder(cmd);
                if (isAppMode) {
                    verifyPinnedJar(APP_SERVER, APP_SHA256);
                    pb.environment().put("AF_GENERATION", o.generation);
                    pb.environment().put("AF_PACKAGE", safeStartApp);
                    pb.environment().put("AF_DISPLAY_POLICY", o.policy);
                }
                pb.environment().put("CLASSPATH", isAppMode ? APP_SERVER : SCRCPY_SERVER_PATH);
                pb.redirectErrorStream(true);
                proc = pb.start();

                drainProcessOutput(proc, serverLog, receipt, o.generation, "auto".equals(o.policy));

                // scrcpy-server accepts its sockets in this order: video, audio, control.
                String sockName = "scrcpy_" + scidHex;
                videoSock = connectLocalRetry(sockName, proc, 8_000L);
                try { videoSock.setReceiveBufferSize(256 * 1024); } catch (Throwable ignored) {}
                try { videoSock.setSendBufferSize(64 * 1024); } catch (Throwable ignored) {}
                if (wantAudio) {
                    audioSock = connectLocalRetry(sockName, proc, 5_000L);
                }
                if (wantCtrl) {
                    ctrlSock = connectLocalRetry(sockName, proc, 5_000L);
                }

                ActiveSession bound = new ActiveSession(sessionId, proc, dexProc, isNativeDeX ? targetDisplayId : 0, dexToken,
                    videoPfd, ctrlPfd, audioPfd, videoSock, ctrlSock, audioSock);
                if (isAppMode) {
                    // The child prints its receipt after wiring the input mapper, independent of first frame.
                    synchronized (receipt) {
                        long until = SystemClock.elapsedRealtime() + 6000;
                        while (receipt[0] == null && proc.isAlive() && SystemClock.elapsedRealtime() < until) receipt.wait(100);
                    }
                    if (receipt[0] == null) throw new SecurityException("missing isolated display receipt");
                    if (receipt[0].endsWith("|locked")) throw new SecurityException("app display locked");
                    appId = Integer.parseInt(receipt[0].split("\\|")[3]);
                    bound.appGuard = AppGuard.start(sysCtx, appId, safeStartApp, null, receipt[0].contains("|basic|") ? o.generation : null);
                }
                synchronized (sessionLock) {
                    if (sessions.containsKey(sessionId)) { bound.close(); throw new IllegalStateException("duplicate session"); }
                    sessions.put(sessionId, bound);
                }
                pumpPair(bound, videoSock.getInputStream(), new FileOutputStream(videoPfd.getFileDescriptor()), true);
                pumpPair(bound, new FileInputStream(videoPfd.getFileDescriptor()), videoSock.getOutputStream(), true);
                if (audioSock != null) {
                    // Audio ends on its own (no capture permission, or Android < 11) without ending video.
                    pumpPair(bound, audioSock.getInputStream(), new FileOutputStream(audioPfd.getFileDescriptor()), false);
                }
                if (wantCtrl && ctrlSock != null) {
                    pumpPair(bound, ctrlSock.getInputStream(), new FileOutputStream(ctrlPfd.getFileDescriptor()), false);
                    if (isAppMode) {
                        pumpCtrlForAppSession(bound, new FileInputStream(ctrlPfd.getFileDescriptor()), ctrlSock.getOutputStream(), safeStartApp);
                    } else {
                        pumpPair(bound, new FileInputStream(ctrlPfd.getFileDescriptor()), ctrlSock.getOutputStream(), false);
                    }
                }
            } catch (Throwable t) {
                try { if (videoSock != null) videoSock.close(); } catch (Throwable ignored) {}
                try { if (audioSock != null) audioSock.close(); } catch (Throwable ignored) {}
                try { if (ctrlSock != null) ctrlSock.close(); } catch (Throwable ignored) {}
                closeQuiet(videoPfd, ctrlPfd, audioPfd);
                if (proc != null) {
                    try { proc.destroyForcibly(); } catch (Throwable ignored) {}
                }
                if (dexProc != null) {
                    parkDeX(dexProc, targetDisplayId, dexToken);
                }
                throw new IllegalStateException("scrcpy daemon session failed: " + t.getMessage() + " (" + serverLog + ")", t);
            }
            return "{\"display_id\":" + (isNativeDeX ? targetDisplayId : appId)
                + ",\"app_receipt\":\"" + (receipt[0] == null ? "" : receipt[0]) + "\""
                + ",\"dex_resumed\":" + resumed
                + ",\"dex_token\":\"" + dexToken + "\"}";
        }

        /** ensureScrcpyPinned checks the scrcpy-server copy against the digest pinned at start or on first use. */
        private void ensureScrcpyPinned() throws Exception {
            String expected;
            synchronized (sessionLock) {
                expected = scrcpySha256;
            }
            String actual = verifyPinnedJar(SCRCPY_SERVER_PATH, expected);
            if (expected == null || expected.isEmpty()) {
                synchronized (sessionLock) {
                    if (scrcpySha256 == null || scrcpySha256.isEmpty()) {
                        scrcpySha256 = actual;
                    }
                }
            }
        }

        /** parkDeX keeps a DeX helper alive for DEX_GRACE_MS, stopping any DeX parked before it. */
        private void parkDeX(java.lang.Process dexProc, int displayId, String token) {
            if (dexProc == null || !dexProc.isAlive()) {
                return;
            }
            ParkedDeX p = new ParkedDeX(dexProc, displayId, token);
            ParkedDeX old;
            synchronized (sessionLock) {
                old = parked;
                parked = p;
            }
            if (old != null && old.proc != dexProc) {
                stopDexProc(old.proc);
            }
            Thread t = new Thread(() -> {
                try { Thread.sleep(DEX_GRACE_MS); } catch (InterruptedException ignored) {}
                boolean expired;
                synchronized (sessionLock) {
                    expired = parked == p;
                    if (expired) {
                        parked = null;
                    }
                }
                if (expired) {
                    stopDexProc(p.proc);
                }
            }, "AndroFuse-DeX-Grace");
            t.setDaemon(true);
            t.start();
        }

        /** takeParked removes and returns the parked DeX when its helper still runs. */
        private ParkedDeX takeParked() {
            ParkedDeX p;
            synchronized (sessionLock) {
                p = parked;
                parked = null;
            }
            return p != null && p.proc.isAlive() ? p : null;
        }

        /** dropParked ends the parked DeX at once when token names it (the desktop closed its window). */
        private void dropParked(String token) {
            ParkedDeX p = null;
            synchronized (sessionLock) {
                if (parked != null && token != null && parked.token.equals(token)) {
                    p = parked;
                    parked = null;
                }
            }
            if (p != null) {
                stopDexProc(p.proc);
            }
        }

        /** resizeDeX forwards a live RESIZE command to the active Native DeX loopback helper named by token. */
        private boolean resizeDeX(String token, int width, int height, int dpi) {
            if (token == null || token.isEmpty() || width < 320 || height < 320 || width > 7680 || height > 4320 || dpi < 72 || dpi > 640) {
                return false;
            }
            java.lang.Process dp = null;
            synchronized (sessionLock) {
                for (ActiveSession s : sessions.values()) {
                    if (!s.closed && token.equals(s.dexToken) && s.dexProc != null) {
                        dp = s.dexProc;
                        break;
                    }
                }
            }
            if (dp == null || !dp.isAlive()) {
                return false;
            }
            try {
                synchronized (dp) {
                    OutputStream os = dp.getOutputStream();
                    os.write(("RESIZE " + width + " " + height + " " + dpi + "\n").getBytes(StandardCharsets.UTF_8));
                    os.flush();
                }
                return true;
            } catch (Throwable ignored) {
                return false;
            }
        }

        /**
         * Turns Wireless debugging off (`settings put global adb_wifi_enabled 0`), never on (`INV-07`).
         * Returns: whether the setting reads 0 afterwards.
         * Notes: adbd keeps running while USB debugging stays on, and this daemon was started detached
         * from adbd's sessions, so it keeps running too.
         */
        private static boolean wirelessDebuggingOff() {
            try {
                runQuiet("/system/bin/settings", "put", "global", "adb_wifi_enabled", "0");
                java.lang.Process p = new ProcessBuilder("/system/bin/settings", "get", "global", "adb_wifi_enabled")
                    .redirectErrorStream(true).start();
                String out;
                try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
                    out = br.readLine();
                }
                p.waitFor(5, TimeUnit.SECONDS);
                return out != null && "0".equals(out.trim());
            } catch (Throwable t) {
                return false;
            }
        }

        /** Restrict primary screen actions to the user who paired the Companion. */
        private static boolean primaryScreen() {
            try { return (int) android.app.ActivityManager.class.getMethod("getCurrentUser").invoke(null) == 0; }
            catch (Exception e) { return false; }
        }

        /** Forward one ordinary Android screenshot to the caller's pipe, preserving secure-content filtering. */
        private boolean captureScreen(ParcelFileDescriptor output) {
            if (!primaryScreen() || !capturing.compareAndSet(false, true)) {
                try { output.close(); } catch (IOException ignored) {}
                return false;
            }
            new Thread(() -> {
                java.lang.Process child = null;
                try (OutputStream dest = new ParcelFileDescriptor.AutoCloseOutputStream(output)) {
                    child = new ProcessBuilder("/system/bin/screencap", "-p").redirectError(new File("/dev/null")).start();
                    final java.lang.Process p = child;
                    new Thread(() -> {
                        try { if (!p.waitFor(8, TimeUnit.SECONDS)) p.destroyForcibly(); }
                        catch (InterruptedException e) { p.destroyForcibly(); }
                    }, "AndroFuse-CaptureTimeout").start();
                    try (InputStream src = p.getInputStream()) {
                        byte[] buffer = new byte[32768];
                        int n;
                        while ((n = src.read(buffer)) > 0) dest.write(buffer, 0, n);
                    }
                } catch (IOException ignored) {
                    // An interrupted or incomplete PNG is rejected by the Companion.
                } finally {
                    if (child != null && child.isAlive()) child.destroyForcibly();
                    capturing.set(false);
                }
            }, "AndroFuse-Capture").start();
            return true;
        }

        /** Run only the explicit tray Sleep action, without toggling a phone that is already asleep. */
        private static boolean sleepScreen() {
            if (!primaryScreen()) return false;
            try {
                java.lang.Process p = new ProcessBuilder("/system/bin/input", "keyevent", "KEYCODE_SLEEP").start();
                try { return p.waitFor(5, TimeUnit.SECONDS) && p.exitValue() == 0; }
                finally { if (p.isAlive()) p.destroyForcibly(); }
            } catch (Exception e) { return false; }
        }

        private static String runQuiet(String... argv) throws Exception {
            java.lang.Process p = new ProcessBuilder(argv).redirectErrorStream(true).start();
            StringBuilder sb = new StringBuilder();
            try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
                String line;
                while ((line = br.readLine()) != null) {
                    if (sb.length() < 2048) {
                        sb.append(line).append('\n');
                    }
                }
            }
            if (!p.waitFor(120, TimeUnit.SECONDS)) {
                p.destroyForcibly();
            }
            return sb.toString().trim();
        }

        /**
         * Rewrites the daemon's scrcpy-server or helper copy from the stream in, when it was deleted.
         * Inputs: kind is "scrcpy" or "helper".
         * Returns: a JSON object with the copy's SHA-256.
         * Notes: accepts only the official scrcpy-server v5.0.1 (SCRCPY_SHA256) or the exact helper this
         * daemon started from (helperSha256), so it can repair, never replace, what the daemon runs.
         */
        private String restoreCopy(String kind, ParcelFileDescriptor in) {
            String target;
            String want;
            if ("scrcpy".equals(kind)) {
                target = SCRCPY_SERVER_PATH;
                want = SCRCPY_SHA256;
            } else if ("app-server".equals(kind)) {
                target = APP_SERVER;
                want = APP_SHA256;
            } else if ("helper".equals(kind)) {
                target = DEX_HELPER_PATH;
                want = helperSha256;
            } else {
                closeQuiet(in);
                throw new IllegalArgumentException("unknown copy kind");
            }
            if (in == null) {
                throw new IllegalArgumentException("missing input");
            }
            File tmp = new File(target + ".restore");
            try {
                String got = receiveToFile(in, tmp, MAX_RESTORE_BYTES);
                if (!want.equalsIgnoreCase(got)) {
                    throw new SecurityException("copy digest mismatch");
                }
                Os.chmod(tmp.getPath(), 0600);
                Os.rename(tmp.getPath(), target);
                if ("scrcpy".equals(kind)) {
                    synchronized (sessionLock) {
                        scrcpySha256 = got;
                    }
                }
                return "{\"ok\":true,\"sha256\":\"" + got + "\"}";
            } catch (RuntimeException e) {
                tmp.delete();
                throw e;
            } catch (Throwable t) {
                tmp.delete();
                throw new IllegalStateException("restore failed: " + t.getMessage(), t);
            }
        }

        /**
         * Receives a Companion APK from in and installs it over the Companion (`pm install -r`), then
         * opens it again.
         * Returns: a JSON object once the APK was checked; the install runs after the reply, because
         * it stops the Companion that made this call.
         * Notes: only an APK of this daemon's own Companion package is accepted, and Android refuses
         * one signed with another key, so the shell user's install right never reaches other apps.
         */
        private String receiveCompanionUpdate(ParcelFileDescriptor in) {
            if (in == null) {
                throw new IllegalArgumentException("missing input");
            }
            synchronized (installLock) {
                if (installing) {
                    closeQuiet(in);
                    throw new IllegalStateException("an update is already being installed");
                }
                installing = true;
            }
            File apk = new File(UPDATE_APK_PATH);
            try {
                String sha = receiveToFile(in, apk, MAX_APK_BYTES);
                android.content.pm.PackageInfo info = sysCtx.getPackageManager().getPackageArchiveInfo(apk.getPath(), 0);
                if (info == null || !pkg.equals(info.packageName)) {
                    throw new SecurityException("not an update of " + pkg);
                }
                Thread t = new Thread(() -> {
                    try {
                        String out = runQuiet("/system/bin/pm", "install", "-r", apk.getPath());
                        System.out.println("AFDEX1|DAEMON|INSTALL|" + (out.contains("Success") ? "ok" : "failed"));
                        runQuiet("/system/bin/am", "start", "-n", pkg + "/dev.mygo.MyGoActivity");
                    } catch (Throwable ignored) {
                    } finally {
                        apk.delete();
                        synchronized (installLock) {
                            installing = false;
                        }
                    }
                }, "AndroFuse-Daemon-Install");
                t.setDaemon(true);
                t.start();
                return "{\"ok\":true,\"sha256\":\"" + sha + "\",\"version\":\"" + info.versionName + "\"}";
            } catch (RuntimeException e) {
                apk.delete();
                synchronized (installLock) {
                    installing = false;
                }
                throw e;
            } catch (Throwable t) {
                apk.delete();
                synchronized (installLock) {
                    installing = false;
                }
                throw new IllegalStateException("update failed: " + t.getMessage(), t);
            }
        }

        /** receiveToFile copies in (closing it) into dst, at most maxBytes, and returns its SHA-256 hex. */
        private static String receiveToFile(ParcelFileDescriptor in, File dst, long maxBytes) throws Exception {
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            long total = 0;
            try (ParcelFileDescriptor owned = in;
                 FileInputStream fin = new FileInputStream(owned.getFileDescriptor());
                 FileOutputStream fout = new FileOutputStream(dst)) {
                byte[] buf = new byte[64 * 1024];
                int n;
                while ((n = fin.read(buf)) > 0) {
                    total += n;
                    if (total > maxBytes) {
                        throw new IOException("input too large");
                    }
                    md.update(buf, 0, n);
                    fout.write(buf, 0, n);
                }
            }
            if (total == 0) {
                throw new IOException("empty input");
            }
            StringBuilder hex = new StringBuilder();
            for (byte b : md.digest()) {
                hex.append(String.format("%02x", b & 0xff));
            }
            return hex.toString();
        }

        /** Accept one launch of the requested package and restrict input to the app's display. */
        private void pumpCtrlForAppSession(ActiveSession s, InputStream rawIn, OutputStream out, String expectedPackage) {
            Thread t = new Thread(() -> {
                DataInputStream in = new DataInputStream(rawIn);
                boolean allowBackDown = false, launched = false;
                try {
                    while (!s.closed) {
                        int type;
                        try {
                            type = in.readUnsignedByte();
                        } catch (EOFException eof) {
                            break;
                        }
                        switch (type) {
                            case 0: { // TYPE_INJECT_KEYCODE (14 bytes total)
                                int action = in.readUnsignedByte();
                                int keycode = in.readInt();
                                int repeat = in.readInt();
                                int meta = in.readInt();
                                if (keycode == 3 || keycode == 187 || keycode == 26 || keycode == 223 || keycode == 224) {
                                    continue;
                                }
                                if (keycode == 4) {
                                    if (action == 0) {
                                        AppGuard g = s.appGuard;
                                        allowBackDown = g != null && g.shouldAllowBack();
                                    }
                                    if (!allowBackDown) {
                                        continue;
                                    }
                                }
                                byte[] pkt = new byte[14];
                                pkt[0] = 0;
                                pkt[1] = (byte) action;
                                putIntBE(pkt, 2, keycode);
                                putIntBE(pkt, 6, repeat);
                                putIntBE(pkt, 10, meta);
                                out.write(pkt);
                                out.flush();
                                break;
                            }
                            case 4: case 10:
                                in.readUnsignedByte();
                                continue;
                            case 1: // TYPE_INJECT_TEXT: u32 len + payload
                            case 22: { // TYPE_SCAN_FILE: u32 len + payload
                                int len = in.readInt();
                                if (len < 0 || len > 1024 * 1024) {
                                    return;
                                }
                                byte[] pkt = new byte[5 + len];
                                pkt[0] = (byte) type;
                                putIntBE(pkt, 1, len);
                                in.readFully(pkt, 5, len);
                                out.write(pkt);
                                out.flush();
                                break;
                            }
                            case 2: // TYPE_INJECT_TOUCH_EVENT (32 bytes total)
                                forwardFixedControl(type, 31, in, out);
                                break;
                            case 3: // TYPE_INJECT_SCROLL_EVENT (21 bytes total)
                                forwardFixedControl(type, 20, in, out);
                                break;
                            case 5: // EXPAND_NOTIFICATION_PANEL
                            case 6: // EXPAND_SETTINGS_PANEL
                            case 7: // COLLAPSE_PANELS
                            case 11: // ROTATE_DEVICE
                            case 15: // OPEN_HARD_KEYBOARD_SETTINGS
                            case 17: // RESET_VIDEO
                            case 18: // CAMERA_ZOOM_IN
                            case 19: // CAMERA_ZOOM_OUT
                                out.write(type);
                                out.flush();
                                break;
                            case 8: // GET_CLIPBOARD
                            case 20: // CAMERA_SET_TORCH
                                forwardFixedControl(type, 1, in, out);
                                break;
                            case 9: { // TYPE_SET_CLIPBOARD: u64 seq + u8 paste + u32 len + payload
                                byte[] hdr = new byte[14];
                                hdr[0] = 9;
                                in.readFully(hdr, 1, 13);
                                int len = ((hdr[10] & 0xff) << 24) | ((hdr[11] & 0xff) << 16)
                                    | ((hdr[12] & 0xff) << 8) | (hdr[13] & 0xff);
                                if (len < 0 || len > 1024 * 1024) {
                                    return;
                                }
                                byte[] pkt = new byte[14 + len];
                                System.arraycopy(hdr, 0, pkt, 0, 14);
                                in.readFully(pkt, 14, len);
                                out.write(pkt);
                                out.flush();
                                break;
                            }
                            case 12: { // TYPE_UHID_CREATE: u16 id + u16 vid + u16 pid + u8 nameLen + name + u16 descLen + desc
                                byte[] head = new byte[8];
                                head[0] = 12;
                                in.readFully(head, 1, 7);
                                int nameLen = head[7] & 0xff;
                                byte[] nameBuf = new byte[nameLen];
                                in.readFully(nameBuf);
                                byte[] dLenBuf = new byte[2];
                                in.readFully(dLenBuf);
                                int descLen = ((dLenBuf[0] & 0xff) << 8) | (dLenBuf[1] & 0xff);
                                byte[] pkt = new byte[8 + nameLen + 2 + descLen];
                                System.arraycopy(head, 0, pkt, 0, 8);
                                System.arraycopy(nameBuf, 0, pkt, 8, nameLen);
                                System.arraycopy(dLenBuf, 0, pkt, 8 + nameLen, 2);
                                in.readFully(pkt, 10 + nameLen, descLen);
                                out.write(pkt);
                                out.flush();
                                break;
                            }
                            case 13: { // TYPE_UHID_INPUT: u16 id + u16 len + data
                                byte[] hdr = new byte[5];
                                hdr[0] = 13;
                                in.readFully(hdr, 1, 4);
                                int len = ((hdr[3] & 0xff) << 8) | (hdr[4] & 0xff);
                                byte[] pkt = new byte[5 + len];
                                System.arraycopy(hdr, 0, pkt, 0, 5);
                                in.readFully(pkt, 5, len);
                                out.write(pkt);
                                out.flush();
                                break;
                            }
                            case 14: // TYPE_UHID_DESTROY (3 bytes total)
                                forwardFixedControl(type, 2, in, out);
                                break;
                            case 16: { // TYPE_START_APP: u8 len + pkg
                                int len = in.readUnsignedByte();
                                byte[] pkt = new byte[2 + len];
                                pkt[0] = 16;
                                pkt[1] = (byte) len;
                                in.readFully(pkt, 2, len);
                                if (launched || !expectedPackage.equals(new String(pkt, 2, len, StandardCharsets.UTF_8))) return;
                                launched = true;
                                out.write(pkt);
                                out.flush();
                                break;
                            }
                            case 21: // TYPE_RESIZE_DISPLAY (5 bytes total)
                                forwardFixedControl(type, 4, in, out);
                                break;
                            default:
                                return;
                        }
                    }
                } catch (Throwable ignored) {
                } finally {
                    closeSession(s.id);
                }
            }, "AndroFuse-Daemon-AppCtrl-" + s.id);
            t.setDaemon(true);
            t.start();
        }

        private static void forwardFixedControl(int type, int tailBytes, DataInputStream in, OutputStream out) throws IOException {
            byte[] pkt = new byte[1 + tailBytes];
            pkt[0] = (byte) type;
            in.readFully(pkt, 1, tailBytes);
            out.write(pkt);
            out.flush();
        }

        private static void putIntBE(byte[] dst, int off, int v) {
            dst[off] = (byte) (v >>> 24);
            dst[off + 1] = (byte) (v >>> 16);
            dst[off + 2] = (byte) (v >>> 8);
            dst[off + 3] = (byte) v;
        }

        private static LocalSocket connectLocalRetry(String sockName, java.lang.Process proc, long timeoutMs) throws IOException {
            LocalSocketAddress addr = new LocalSocketAddress(sockName, LocalSocketAddress.Namespace.ABSTRACT);
            long deadline = System.currentTimeMillis() + timeoutMs;
            IOException last = null;
            while (System.currentTimeMillis() < deadline) {
                if (!proc.isAlive()) {
                    throw new IOException("scrcpy-server exited prematurely (code=" + proc.exitValue() + ")");
                }
                LocalSocket s = new LocalSocket();
                try {
                    s.connect(addr);
                    return s;
                } catch (IOException e) {
                    last = e;
                    try { s.close(); } catch (Throwable ignored) {}
                    try { Thread.sleep(60L); } catch (InterruptedException ie) {
                        Thread.currentThread().interrupt();
                        throw new IOException("interrupted waiting for scrcpy socket", ie);
                    }
                }
            }
            throw last != null ? last : new IOException("timed out connecting to @" + sockName);
        }

        private static final class DexServeHandle {
            final java.lang.Process proc;
            final int displayId;

            DexServeHandle(java.lang.Process proc, int displayId) {
                this.proc = proc;
                this.displayId = displayId;
            }
        }

        private static DexServeHandle startDeXLoopback(String token, int width, int height, int dpi, String expectedHelperSha256) throws Exception {
            return runDeXHelper(token, "READY", expectedHelperSha256, "serve", token,
                Integer.toString(width), Integer.toString(height), Integer.toString(dpi), "5");
        }

        /**
         * Attaches to a `serve` helper another session (an adb one, before the cable came out) started,
         * through its loopback control port, so its DeX display moves to this daemon.
         */
        private static DexServeHandle attachDeXLoopback(String token, int ctrlPort, String expectedHelperSha256) throws Exception {
            if (ctrlPort <= 0 || ctrlPort > 65535) {
                throw new IllegalArgumentException("invalid ctrl_port");
            }
            return runDeXHelper(token, "REATTACHED", expectedHelperSha256, "attach", token, Integer.toString(ctrlPort));
        }

        private static DexServeHandle runDeXHelper(String token, String readyWord, String expectedHelperSha256, String... helperArgs) throws Exception {
            verifyPinnedJar(DEX_HELPER_PATH, expectedHelperSha256);
            List<String> argv = new ArrayList<>();
            argv.add("/system/bin/app_process");
            argv.add("/");
            argv.add("com.androfuse.dexhelper.Main");
            argv.addAll(Arrays.asList(helperArgs));
            ProcessBuilder pb = new ProcessBuilder(argv);
            pb.environment().put("CLASSPATH", DEX_HELPER_PATH);
            pb.redirectErrorStream(true);
            java.lang.Process proc = pb.start();
            CountDownLatch readyLatch = new CountDownLatch(1);
            int[] readyDisplay = new int[] { 0 };
            StringBuilder dexLog = new StringBuilder();
            final String readyPrefix = "AFDEX1|" + token + "|" + readyWord + "|";
            final String errPrefix = "AFDEX1|" + token + "|ERR|";
            Thread reader = new Thread(() -> {
                try (BufferedReader br = new BufferedReader(new InputStreamReader(proc.getInputStream(), StandardCharsets.UTF_8))) {
                    String line;
                    while ((line = br.readLine()) != null) {
                        synchronized (dexLog) {
                            if (dexLog.length() < 1024) {
                                dexLog.append(line).append('\n');
                            }
                        }
                        if (line.startsWith(readyPrefix)) {
                            String[] parts = line.split("\\|");
                            if (parts.length >= 4) {
                                try {
                                    readyDisplay[0] = Integer.parseInt(parts[3].trim());
                                } catch (NumberFormatException ignored) {}
                            }
                            readyLatch.countDown();
                        } else if (line.startsWith(errPrefix)) {
                            readyLatch.countDown();
                        }
                    }
                } catch (Throwable ignored) {
                } finally {
                    readyLatch.countDown();
                }
            }, "AndroFuse-DeX-Serve");
            reader.setDaemon(true);
            reader.start();

            boolean signaled = readyLatch.await(15L, TimeUnit.SECONDS);
            int did = readyDisplay[0];
            if (!signaled || did <= 0) {
                try { proc.destroyForcibly(); } catch (Throwable ignored) {}
                String msg;
                synchronized (dexLog) {
                    msg = dexLog.toString().trim();
                }
                throw new IllegalStateException("DeX display did not become ready (" + msg + ")");
            }
            return new DexServeHandle(proc, did);
        }

        private void pumpPair(ActiveSession s, InputStream in, OutputStream out, boolean closeSessionOnEnd) {
            Thread t = new Thread(() -> {
                byte[] buf = new byte[32 * 1024];
                try {
                    while (!s.closed) {
                        int n = in.read(buf);
                        if (n <= 0) {
                            break;
                        }
                        out.write(buf, 0, n);
                    }
                } catch (Throwable ignored) {
                } finally {
                    if (closeSessionOnEnd) {
                        closeSession(s.id);
                    }
                }
            }, "AndroFuse-Daemon-Pump-" + s.id);
            t.setDaemon(true);
            t.start();
        }

        /** Only the locally authenticated Companion may submit its phone-side confirmation. */
        private synchronized boolean manageWindowAccess(boolean enable) {
            synchronized (clientLock) {
                if (!DEFAULT_PKG.equals(pkg) || !DEFAULT_AUTHORITY.equals(authority) || clientToken == null || !clientToken.isBinderAlive()) return false;
            }
            java.lang.Process proc = null;
            try {
                verifyPinnedJar(APP_SERVER, APP_SHA256);
                ProcessBuilder pb = new ProcessBuilder("/system/bin/app_process", "/", "com.genymobile.scrcpy.video.AppDisplay", enable ? "paired" : "revoke");
                pb.environment().put("CLASSPATH", APP_SERVER);
                proc = pb.redirectErrorStream(true).start();
                if (!proc.waitFor(14, TimeUnit.SECONDS) || proc.exitValue() != 0) return false;
                String expected = enable ? "AFGRANT1|READY" : "AFGRANT1|REVOKED";
                try (BufferedReader lines = new BufferedReader(new InputStreamReader(proc.getInputStream(), StandardCharsets.UTF_8))) {
                    for (String line; (line = lines.readLine()) != null;) if (line.equals(expected)) return true;
                }
            } catch (Exception ignored) {
                return false;
            } finally { if (proc != null && proc.isAlive()) proc.destroyForcibly(); }
            return false;
        }

        /** Only an exact receipt on this child process's output can authorize its app session. */
        private static void drainProcessOutput(java.lang.Process proc, StringBuilder log, String[] receipt, String generation, boolean allowBasic) {
            Thread reader = new Thread(() -> {
                try (BufferedReader br = new BufferedReader(new InputStreamReader(proc.getInputStream(), StandardCharsets.UTF_8))) {
                    String line;
                    while ((line = br.readLine()) != null) {
                        if (generation == null || !line.startsWith("AFAPP2|" + generation + "|")) continue;
                        String detail = line.substring(8 + generation.length());
                        if (detail.matches("vdm[|][1-9][0-9]{0,8}[|][1-9][0-9]{0,8}[|]isolated[|]stream[|]ok")
                                || allowBasic && (detail.equals("locked") || detail.matches("basic[|][1-9][0-9]{0,8}[|](0|[1-9][0-9]{0,8})[|]interactive[|]stream[|]ok"))) {
                            synchronized (receipt) {
                                if (receipt[0] == null) receipt[0] = line;
                                receipt.notifyAll();
                            }
                        }
                    }
                } catch (IOException ignored) {}
            }, "AndroFuse-Receipt");
            reader.setDaemon(true);
            reader.start();
        }

        private void streamAppsJsonToFd(ParcelFileDescriptor outPfd, String skipCsv) {
            String cleanSkip = sanitizeSkipIconsCsv(skipCsv);
            Thread t = new Thread(() -> {
                try (ParcelFileDescriptor owned = outPfd;
                     OutputStream out = new FileOutputStream(owned.getFileDescriptor())) {
                    verifyPinnedJar(DEX_HELPER_PATH, helperSha256);
                    out.write('[');
                    boolean first = true;
                    String resume = "";
                    Set<String> seenPackages = new HashSet<>();
                    for (int attempt = 0; attempt < 4; attempt++) {
                        List<String> cmd = new ArrayList<>();
                        cmd.add("/system/bin/app_process");
                        cmd.add("/");
                        cmd.add("com.androfuse.dexhelper.Main");
                        cmd.add("apps");
                        if (!cleanSkip.isEmpty()) {
                            cmd.add("--skip-icons");
                            cmd.add(cleanSkip);
                        }
                        if (!resume.isEmpty()) {
                            cmd.add("--resume");
                            cmd.add(resume);
                        }
                        ProcessBuilder pb = new ProcessBuilder(cmd);
                        pb.environment().put("CLASSPATH", DEX_HELPER_PATH);
                        java.lang.Process p = pb.start();
                        String lastIconPkg = "";
                        boolean sawDone = false;
                        try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
                            String line;
                            while ((line = br.readLine()) != null) {
                                String trimmed = line.trim();
                                if (trimmed.startsWith("AFDEX1|APPS_DONE|")) {
                                    sawDone = true;
                                } else if (trimmed.startsWith("AFDEX1|ICON|")) {
                                    lastIconPkg = trimmed.substring("AFDEX1|ICON|".length()).trim();
                                } else if (trimmed.startsWith("AFDEX1|APP|")) {
                                    String item = trimmed.substring("AFDEX1|APP|".length()).trim();
                                    String pkg = extractJsonPackage(item);
                                    if (!pkg.isEmpty() && !seenPackages.add(pkg)) {
                                        continue;
                                    }
                                    if (!first) {
                                        out.write(',');
                                    }
                                    out.write(item.getBytes(StandardCharsets.UTF_8));
                                    first = false;
                                }
                            }
                        }
                        boolean finished = p.waitFor(25L, TimeUnit.SECONDS);
                        if (!finished) {
                            p.destroyForcibly();
                        }
                        int code = finished ? p.exitValue() : -1;
                        if (sawDone || (finished && code == 0)) {
                            break;
                        }
                        if (lastIconPkg.isEmpty()
                            || !lastIconPkg.matches("[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z][A-Za-z0-9_]*)+")
                            || lastIconPkg.equals(resume)) {
                            break;
                        }
                        resume = lastIconPkg;
                    }
                    out.write(']');
                    out.flush();
                } catch (Throwable ignored) {}
            }, "AndroFuse-Daemon-ListApps");
            t.setDaemon(true);
            t.start();
        }

        private static String sanitizeSkipIconsCsv(String csv) {
            if (csv == null || csv.trim().isEmpty()) {
                return "";
            }
            StringBuilder sb = new StringBuilder();
            for (String part : csv.split(",")) {
                String tok = part.trim();
                if (tok.matches("[A-Za-z0-9_.-]{2,160}")) {
                    if (sb.length() > 0) {
                        sb.append(',');
                    }
                    sb.append(tok);
                }
            }
            return sb.toString();
        }

        private static String extractJsonPackage(String item) {
            if (item == null) {
                return "";
            }
            String key = "\"package\":\"";
            int idx = item.indexOf(key);
            if (idx < 0) {
                return "";
            }
            int start = idx + key.length();
            int end = item.indexOf('"', start);
            if (end <= start) {
                return "";
            }
            return item.substring(start, end);
        }

        private String listAppsJson() {
            try {
                verifyPinnedJar(DEX_HELPER_PATH, helperSha256);
                ProcessBuilder pb = new ProcessBuilder(
                    "/system/bin/app_process",
                    "/",
                    "com.androfuse.dexhelper.Main",
                    "apps",
                    "--no-icons"
                );
                pb.environment().put("CLASSPATH", DEX_HELPER_PATH);
                java.lang.Process p = pb.start();
                StringBuilder arr = new StringBuilder("[");
                boolean first = true;
                try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
                    String line;
                    while ((line = br.readLine()) != null) {
                        if (line.startsWith("AFDEX1|APP|")) {
                            String item = line.substring("AFDEX1|APP|".length()).trim();
                            if (!first) {
                                arr.append(',');
                            }
                            arr.append(item);
                            first = false;
                        }
                    }
                }
                if (!p.waitFor(15L, TimeUnit.SECONDS)) {
                    p.destroyForcibly();
                }
                arr.append(']');
                return arr.toString();
            } catch (Throwable ignored) {
                return "[]";
            }
        }

        private void closeSession(String sessionId) {
            if (sessionId == null) return;
            ActiveSession s;
            synchronized (sessionLock) {
                s = sessions.remove(sessionId);
            }
            if (s != null) {
                // A DeX stream that ended keeps its desktop for DEX_GRACE_MS (parkDeX).
                java.lang.Process dp = s.dexProc;
                s.dexProc = null;
                s.close();
                if (dp != null) {
                    parkDeX(dp, s.dexDisplayId, s.dexToken);
                }
            }
        }

        void closeAllSessions() {
            List<ActiveSession> copy;
            ParkedDeX p;
            synchronized (sessionLock) {
                copy = new ArrayList<>(sessions.values());
                sessions.clear();
                p = parked;
                parked = null;
            }
            for (ActiveSession s : copy) {
                s.close();
            }
            if (p != null) {
                stopDexProc(p.proc);
            }
        }

        private static void closeQuiet(ParcelFileDescriptor... pfds) {
            for (ParcelFileDescriptor pfd : pfds) {
                if (pfd != null) {
                    try { pfd.close(); } catch (Throwable ignored) {}
                }
            }
        }

        private void registerClientLocked(IBinder token) {
            synchronized (clientLock) {
                unregisterClientLocked();
                if (token == null) {
                    return;
                }
                IBinder.DeathRecipient dr = () -> {
                    // Clean up active sessions immediately when Companion exits (`PLAN` §9.2, `INV-03`).
                    closeAllSessions();
                    synchronized (clientLock) {
                        clientToken = null;
                        clientDeath = null;
                    }
                    scheduleReattach();
                };
                try {
                    token.linkToDeath(dr, 0);
                    clientToken = token;
                    clientDeath = dr;
                } catch (RemoteException dead) {
                    closeAllSessions();
                    clientToken = null;
                    clientDeath = null;
                    scheduleReattach();
                }
            }
        }

        private void scheduleReattach() {
            synchronized (clientLock) {
                if (reattaching || stopLatch.getCount() == 0 || clientToken != null) {
                    return;
                }
                reattaching = true;
            }
            Thread t = new Thread(() -> {
                try {
                    while (stopLatch.getCount() > 0) {
                        synchronized (clientLock) {
                            if (clientToken != null) {
                                return;
                            }
                        }
                        try {
                            pushBinderOnce(authority, DaemonBinder.this);
                            return;
                        } catch (Throwable ignored) {}
                        try {
                            Thread.sleep(2000L);
                        } catch (InterruptedException ie) {
                            Thread.currentThread().interrupt();
                            return;
                        }
                    }
                } finally {
                    synchronized (clientLock) {
                        reattaching = false;
                    }
                }
            }, "AndroFuse-Daemon-Reattach");
            t.setDaemon(true);
            t.start();
        }

        private void unregisterClientLocked() {
            synchronized (clientLock) {
                if (clientToken != null && clientDeath != null) {
                    try {
                        clientToken.unlinkToDeath(clientDeath, 0);
                    } catch (Throwable ignored) {}
                }
                clientToken = null;
                clientDeath = null;
            }
        }
    }
}
