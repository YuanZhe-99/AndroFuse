// AndroFuse app-window extension to scrcpy v5.0.1. See THIRD_PARTY_NOTICES.md.
package com.genymobile.scrcpy.video;

import android.companion.AssociationInfo;
import android.companion.CompanionDeviceManager;
import android.content.Context;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioRecord;
import android.media.MediaCodec;
import android.os.Build;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.hardware.display.VirtualDisplayConfig;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.UserManager;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructStat;
import android.view.Display;
import android.view.Surface;
import com.genymobile.scrcpy.FakeContext;
import com.genymobile.scrcpy.Workarounds;
import com.genymobile.scrcpy.audio.AudioCapture;
import com.genymobile.scrcpy.audio.AudioCaptureException;
import com.genymobile.scrcpy.audio.AudioConfig;
import com.genymobile.scrcpy.audio.AudioRecordReader;
import com.genymobile.scrcpy.util.Ln;
import com.genymobile.scrcpy.wrappers.ServiceManager;
import java.lang.reflect.Method;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.File;
import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.PrintStream;
import java.nio.ByteBuffer;
import java.security.SecureRandom;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;
import java.util.concurrent.Executor;
import java.util.concurrent.TimeUnit;

/** Owns exactly one virtual device and its encoder display in the app-only server process. */
public final class AppDisplay {
    private static final String PROFILE = "android.app.role.COMPANION_DEVICE_APP_STREAMING";
    private static final String GRANT = "/data/local/tmp/androfuse-app-grant-v1";
    private static final PrintStream RECEIPT = new PrintStream(new FileOutputStream(FileDescriptor.out), true);
    private static final String GENERATION = System.getenv("AF_GENERATION");
    private static final String PACKAGE = System.getenv("AF_PACKAGE");
    private static Object manager, owner;
    private static VirtualDisplay display;
    private static DisplayManager displays;
    private static HandlerThread watcher;
    private static DisplayManager.DisplayListener listener;
    private static volatile boolean verified;
    private static boolean started;
    private static boolean basic;
    private static Object windowManager;
    private static Method keyguardLocked;
    private static int group, association;
    private static final Object AUDIO_LOCK = new Object();
    private static boolean audioReady;
    private static boolean audioClosed;
    private static volatile boolean audioStopping;
    private static Object audioPolicy;
    private static AudioRecord audioRecorder;
    private static AudioRecordReader audioReader;

    /** Resolve a framework service with the actual shell attribution used by the server. */
    private static Object service(String name, String pkg, String cls) throws Exception {
        IBinder binder = (IBinder) Class.forName("android.os.ServiceManager").getMethod("getService", String.class).invoke(null, name);
        if (binder == null || !binder.isBinderAlive()) throw new IllegalStateException("service unavailable");
        Class<?> iface = Class.forName(pkg + ".I" + cls);
        Object api = Class.forName(iface.getName() + "$Stub").getMethod("asInterface", IBinder.class).invoke(null, binder);
        return Class.forName(pkg + "." + cls).getConstructor(iface, Context.class).newInstance(api, FakeContext.get());
    }

    /** Require the shell's own user and unlocked credential storage before consulting CDM. */
    private static CompanionDeviceManager companion() throws Exception {
        if (android.os.Process.myUid() != 2000 || !FakeContext.get().getSystemService(UserManager.class).isUserUnlocked()) {
            throw new SecurityException("wrong user or first unlock pending");
        }
        return (CompanionDeviceManager) service("companiondevice", "android.companion", "CompanionDeviceManager");
    }

    /** A well-formed marker no longer matches an association returned by Android. */
    private static final class StaleGrant extends SecurityException {}

    /** Match the exact system receipt saved at approval. Never choose the first shell association. */
    private static int ownedGrant(CompanionDeviceManager cdm) throws Exception {
        FileDescriptor fd = Os.open(GRANT, OsConstants.O_RDONLY | OsConstants.O_NOFOLLOW, 0);
        try (DataInputStream in = new DataInputStream(new FileInputStream(fd))) {
            StructStat st = Os.fstat(fd);
            if (st.st_uid != 2000 || !OsConstants.S_ISREG(st.st_mode) || (st.st_mode & 077) != 0 || st.st_size != 12) {
                throw new SecurityException("invalid grant file");
            }
            int id = in.readInt();
            long approved = in.readLong();
            for (AssociationInfo item : cdm.getMyAssociations()) {
                if (item.getId() == id && approvedAt(item) == approved && item.isSelfManaged()
                        && PROFILE.equals(item.getDeviceProfile())) return id;
            }
        } finally { Os.close(fd); }
        throw new StaleGrant();
    }

    /** Require the platform approval timestamp to distinguish a recycled association id. */
    private static long approvedAt(AssociationInfo item) throws Exception {
        return (long) AssociationInfo.class.getMethod("getTimeApprovedMs").invoke(item);
    }

    /** Read the physical display and keyguard over Binder. Android 17 shell processes lack application shared memory. */
    private static boolean interactive() {
        try {
            if (!ServiceManager.getPowerManager().isScreenOn(Display.DEFAULT_DISPLAY)) return false;
            if (windowManager == null) {
                IBinder binder = (IBinder) Class.forName("android.os.ServiceManager").getMethod("getService", String.class).invoke(null, "window");
                keyguardLocked = Class.forName("android.view.IWindowManager").getMethod("isKeyguardLocked");
                windowManager = Class.forName("android.view.IWindowManager$Stub").getMethod("asInterface", IBinder.class).invoke(null, binder);
            }
            return Boolean.FALSE.equals(keyguardLocked.invoke(windowManager));
        } catch (Exception unavailable) { return false; }
    }

    /** Never set up or present another Android user's applications. */
    private static boolean primaryUser(Context ctx) throws Exception {
        return android.os.Process.myUid() == 2000 && ctx.getSystemService(UserManager.class).isUserUnlocked()
                && (int) android.app.ActivityManager.class.getMethod("getCurrentUser").invoke(null) == 0;
    }

    /** Issue one Android shell management request for this virtual adapter, with no caller-supplied arguments. */
    private static boolean associate(String address, boolean named) throws Exception {
        String[] args = named
            ? new String[]{"/system/bin/cmd", "companiondevice", "associate", "0", "com.android.shell", "--mac-address", address, "--profile", PROFILE, "--self-managed", "true"}
            : new String[]{"/system/bin/cmd", "companiondevice", "associate", "0", "com.android.shell", address, PROFILE, "true"};
        Process proc = new ProcessBuilder(args).redirectErrorStream(true).redirectOutput(new File("/dev/null")).start();
        if (!proc.waitFor(5, TimeUnit.SECONDS)) { proc.destroyForcibly(); throw new IllegalStateException("association timed out"); }
        return proc.exitValue() == 0;
    }

    /** Bind only a newly issued, self-managed association following confirmation on the phone. */
    private static void enroll(Context ctx, CompanionDeviceManager cdm) throws Exception {
        if (!interactive()) { RECEIPT.println("AFGRANT1|LOCKED"); return; }
        if (Build.VERSION.SDK_INT < 34 || !primaryUser(ctx)) throw new SecurityException();
        for (String permission : new String[]{"MANAGE_COMPANION_DEVICES", "REQUEST_COMPANION_PROFILE_APP_STREAMING", "REQUEST_COMPANION_SELF_MANAGED"}) {
            if (ctx.checkSelfPermission("android.permission." + permission) != 0) throw new SecurityException();
        }
        if (new File(GRANT).exists()) {
            try { ownedGrant(cdm); RECEIPT.println("AFGRANT1|READY"); return; }
            catch (StaleGrant expired) { Os.remove(GRANT); }
        }
        byte[] id = new byte[6]; new SecureRandom().nextBytes(id);
        id[0] = (byte) ((id[0] & 0xfc) | 2);
        String address = String.format(Locale.ROOT, "%02X:%02X:%02X:%02X:%02X:%02X", id[0], id[1], id[2], id[3], id[4], id[5]);
        Set<Integer> before = new HashSet<>();
        for (AssociationInfo item : cdm.getMyAssociations()) {
            if (address.equalsIgnoreCase(String.valueOf(item.getDeviceMacAddress()))) throw new SecurityException();
            before.add(item.getId());
        }
        FileDescriptor fd = Os.open(GRANT, OsConstants.O_CREAT | OsConstants.O_EXCL | OsConstants.O_WRONLY, 0600);
        AssociationInfo added = null;
        boolean saved = false;
        try {
            try (DataOutputStream out = new DataOutputStream(new FileOutputStream(fd))) {
                boolean named = false;
                try { named = (boolean) Class.forName("android.companion.Flags").getMethod("cmdOptions").invoke(null); }
                catch (ReflectiveOperationException ignored) { /* Earlier Android versions use positional arguments. */ }
                if (!associate(address, named)) throw new SecurityException("CDM request rejected");
                for (int i = 0; i < 40 && added == null; i++) {
                    for (AssociationInfo item : cdm.getMyAssociations()) {
                        if (!before.contains(item.getId()) && item.isSelfManaged() && PROFILE.equals(item.getDeviceProfile())
                                && address.equalsIgnoreCase(String.valueOf(item.getDeviceMacAddress()))) {
                            if (added != null) throw new SecurityException("ambiguous association");
                            added = item;
                        }
                    }
                    if (added == null) Thread.sleep(100);
                }
                if (added == null || !primaryUser(ctx) || !interactive()) throw new SecurityException("unconfirmed approval");
                out.writeInt(added.getId()); out.writeLong(approvedAt(added)); out.flush(); Os.fsync(fd);
            } finally { Os.close(fd); }
            if (ownedGrant(cdm) != added.getId()) throw new SecurityException();
            saved = true;
            RECEIPT.println("AFGRANT1|READY");
        } finally {
            if (!saved) {
                new File(GRANT).delete();
                if (added != null) cdm.disassociate(added.getId());
            }
        }
    }

    /** The phone's pairing handler owns enrollment. A normal stream never enters this method. */
    public static void main(String[] args) throws Exception {
        android.os.Looper.prepareMainLooper();
        Workarounds.apply();
        CompanionDeviceManager cdm = companion();
        if (args.length != 1 || !primaryUser(FakeContext.get())) throw new SecurityException();
        if ("check".equals(args[0])) { ownedGrant(cdm); RECEIPT.println("AFGRANT1|READY"); return; }
        if ("revoke".equals(args[0])) {
            if (!new File(GRANT).exists()) { RECEIPT.println("AFGRANT1|REVOKED"); return; }
            try { cdm.disassociate(ownedGrant(cdm)); }
            catch (StaleGrant gone) { /* Only the local marker remains. */ }
            Os.remove(GRANT);
            RECEIPT.println("AFGRANT1|REVOKED");
            return;
        }
        if (!"paired".equals(args[0])) throw new IllegalArgumentException("invalid operation");
        try { enroll(FakeContext.get(), cdm); }
        catch (Exception unavailable) { RECEIPT.println("AFGRANT1|UNSUPPORTED"); }
    }

    /** Choose the verified phone-local backend before making the encoder surface available to the app. */
    public static synchronized VirtualDisplay create(Surface surface, int width, int height, int dpi) throws Exception {
        if (surface == null || !surface.isValid() || display != null || GENERATION == null || !GENERATION.matches("[0-9a-f]{16}")
                || PACKAGE == null || !PACKAGE.matches("[a-zA-Z0-9_]+(\\.[a-zA-Z0-9_]+)+")) throw new IllegalArgumentException("invalid app session");
        try {
            Context ctx = FakeContext.get();
            if (!primaryUser(ctx)) throw new SecurityException("primary user unavailable");
            displays = ctx.getSystemService(DisplayManager.class);
            basic = "auto".equals(System.getenv("AF_DISPLAY_POLICY")) && !new File(GRANT).exists();
            if (basic) {
                if (!interactive()) { RECEIPT.println("AFAPP2|" + GENERATION + "|locked"); throw new SecurityException("unlock phone"); }
                // Own content and focus, with ordinary keyguard and power policy. No mirroring or secure capture.
                int flags = 0x1cb;
                if (Build.VERSION.SDK_INT >= 33) flags |= 0x400;
                if (Build.VERSION.SDK_INT >= 34) flags |= 0x6000;
                // The system-context service has the system package. scrcpy's wrapper constructs
                // DisplayManager with the calling shell's actual package and attribution instead.
                display = ServiceManager.getDisplayManager().createNewVirtualDisplay("AndroFuse-" + GENERATION, width, height, dpi, surface, flags);
            } else {
                association = ownedGrant(companion());
                createIsolated(ctx, surface, width, height, dpi);
            }
            group = checkedGroup();
            watcher = new HandlerThread("AndroFuse-Display"); watcher.start();
            listener = new DisplayManager.DisplayListener() {
                @Override public void onDisplayAdded(int id) { recheck(); }
                @Override public void onDisplayChanged(int id) { recheck(); }
                @Override public void onDisplayRemoved(int id) { recheck(); }
            };
            Handler handler = new Handler(watcher.getLooper());
            displays.registerDisplayListener(listener, handler);
            if (basic) handler.postDelayed(new Runnable() {
                @Override public void run() { recheck(); handler.postDelayed(this, 350); }
            }, 350);
            return display;
        } catch (Exception e) { close(); throw e; }
    }

    /** Create a VDM display only after checking association ownership and display permissions. */
    private static void createIsolated(Context ctx, Surface surface, int width, int height, int dpi) throws Exception {
        for (String permission : new String[]{"CREATE_VIRTUAL_DEVICE", "ADD_TRUSTED_DISPLAY", "ADD_ALWAYS_UNLOCKED_DISPLAY", "INJECT_EVENTS"}) {
            if (ctx.checkSelfPermission("android.permission." + permission) != 0) throw new SecurityException("missing display permission");
        }
        manager = service("virtualdevice", "android.companion.virtual", "VirtualDeviceManager");
        Class<?> builder = Class.forName("android.companion.virtual.VirtualDeviceParams$Builder");
        Object b = builder.getConstructor().newInstance();
        builder.getMethod("setName", String.class).invoke(b, "AndroFuse");
        Object params = builder.getMethod("build").invoke(b);
        owner = manager.getClass().getMethod("createVirtualDevice", int.class, params.getClass()).invoke(manager, association, params);
        // PUBLIC, PRESENTATION, OWN_CONTENT_ONLY, TOUCH, ROTATE, DESTROY_ON_REMOVAL, TRUSTED, ALWAYS_UNLOCKED.
        VirtualDisplayConfig config = new VirtualDisplayConfig.Builder("AndroFuse", width, height, dpi).setSurface(surface).setFlags(0x15cb).build();
        display = (VirtualDisplay) owner.getClass().getMethod("createVirtualDisplay", config.getClass(), Executor.class, VirtualDisplay.Callback.class)
            .invoke(owner, config, null, null);
    }

    /** Read both type and group from one framework snapshot. An unavailable field is an error. */
    private static int[] info(Display d) throws Exception {
        Class<?> cls = Class.forName("android.view.DisplayInfo");
        Object value = cls.getConstructor().newInstance();
        if (!d.isValid() || !Boolean.TRUE.equals(Display.class.getMethod("getDisplayInfo", cls).invoke(d, value))) throw new IllegalStateException("display unavailable");
        return new int[]{cls.getField("type").getInt(value), cls.getField("displayGroupId").getInt(value)};
    }

    /** Check device membership and all physical display groups, including folded panels. */
    private static int checkedGroup() throws Exception {
        Display target = display.getDisplay(); int id = target.getDisplayId(); int[] vd = info(target);
        if (basic) {
            if (id <= 0 || vd[0] != 5 || vd[1] < 0 || !("AndroFuse-" + GENERATION).equals(target.getName())
                    || !interactive()) throw new SecurityException("inactive display");
            return vd[1];
        }
        int device = (Integer) owner.getClass().getMethod("getDeviceId").invoke(owner);
        int mapped = (Integer) manager.getClass().getMethod("getDeviceIdForDisplayId", int.class).invoke(manager, id);
        if (id <= 0 || vd[0] != 5 || vd[1] <= 0 || device <= 0 || device != mapped) throw new SecurityException("unverified virtual display");
        boolean physical = false;
        for (Display d : displays.getDisplays()) {
            int[] other = info(d);
            if (d.getDisplayId() == 0 || other[0] == 1) {
                if (other[1] < 0 || other[1] == vd[1]) throw new SecurityException("shared or unknown group");
                physical = true;
            }
        }
        if (!physical) throw new SecurityException("unknown topology");
        return vd[1];
    }

    /** A lost display or changed group terminates this app server alone. */
    private static synchronized void recheck() {
        if (display == null) return;
        try { if (primaryUser(FakeContext.get()) && group == checkedGroup() && (basic || association == ownedGrant(companion()))) return; } catch (Exception ignored) {}
        close(); System.exit(1);
    }

    /** Acknowledge once, only after scrcpy has installed its input position mapper. */
    public static synchronized void ready() {
        if (verified) return;
        recheck();
        verified = true;
        RECEIPT.println("AFAPP2|" + GENERATION + (basic ? "|basic|" : "|vdm|") + display.getDisplay().getDisplayId() + "|" + group
                + (basic ? "|interactive|stream|ok" : "|isolated|stream|ok"));
        synchronized (AUDIO_LOCK) {
            audioReady = true;
            AUDIO_LOCK.notifyAll();
        }
    }

    /** Filter all app control messages before they reach the stock dispatcher. */
    public static synchronized boolean allow(int type, int key, String text) {
        if (!verified || (basic && !interactive())) return false;
        if (type == 16) {
            if (started || !PACKAGE.equals(text)) return false;
            started = true; return true;
        }
        if (!started) return false;
        if (type == 0) return key != 3 && key != 187 && key != 26 && key != 223 && key != 224;
        return type == 1 || type == 2 || type == 3 || type == 9 || type == 17 || type == 21;
    }

    /** Revalidate immediately before the asynchronous activity launch, without force-stopping any task. */
    public static synchronized boolean canLaunch(String pkg, int id) {
        recheck();
        return verified && PACKAGE.equals(pkg) && id == display.getDisplay().getDisplayId();
    }

    /** Stop accepting input, detach listeners, release the display and finally the device. */
    public static synchronized void close() {
        verified = false;
        stopAudio(false);
        if (listener != null) try { displays.unregisterDisplayListener(listener); } catch (Exception ignored) {}
        if (watcher != null) watcher.quitSafely();
        if (display != null) try { display.release(); } catch (Exception ignored) {}
        if (owner != null) try { owner.getClass().getMethod("close").invoke(owner); } catch (Exception ignored) {}
        display = null; owner = null; watcher = null; listener = null;
    }

    /** Create a per-app AudioCapture isolating only AF_PACKAGE playback without hijacking phone audio. */
    public static AudioCapture audioCapture() {
        return new AppAudioCapture();
    }

    /** Wait for display verification, then register a RULE_MATCH_UID loopback AudioPolicy for AF_PACKAGE. */
    private static void startIsolatedAudio() throws AudioCaptureException {
        if (Build.VERSION.SDK_INT < 33) {
            Ln.w("App window audio disabled: per-app audio isolation requires Android 13+");
            throw new AudioCaptureException();
        }
        long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(6);
        synchronized (AUDIO_LOCK) {
            while (!audioReady && !audioClosed) {
                long remNs = deadline - System.nanoTime();
                if (remNs <= 0) break;
                try {
                    AUDIO_LOCK.wait(remNs / 1_000_000L, (int) (remNs % 1_000_000L));
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    throw new AudioCaptureException();
                }
            }
            if (!audioReady || audioClosed || audioStopping) throw new AudioCaptureException();
        }
        Object policy = null;
        AudioRecord rec = null;
        try {
            if (PACKAGE == null || !PACKAGE.matches("[a-zA-Z0-9_]+(\\.[a-zA-Z0-9_]+)+")) {
                throw new IllegalArgumentException("invalid package");
            }
            Context ctx = FakeContext.get();
            if (!primaryUser(ctx)) throw new SecurityException("primary user unavailable");
            int uid = ctx.getPackageManager().getPackageUid(PACKAGE, 0);
            if (uid <= 0) throw new IllegalStateException("unresolved package uid");

            Class<?> ruleCls = Class.forName("android.media.audiopolicy.AudioMixingRule");
            Class<?> ruleBuilderCls = Class.forName("android.media.audiopolicy.AudioMixingRule$Builder");
            Object ruleBuilder = ruleBuilderCls.getConstructor().newInstance();
            int mixRolePlayers = ruleCls.getField("MIX_ROLE_PLAYERS").getInt(null);
            ruleBuilderCls.getMethod("setTargetMixRole", int.class).invoke(ruleBuilder, mixRolePlayers);
            int ruleMatchUid = ruleCls.getField("RULE_MATCH_UID").getInt(null);
            ruleBuilderCls.getMethod("addMixRule", int.class, Object.class).invoke(ruleBuilder, ruleMatchUid, Integer.valueOf(uid));
            try {
                ruleBuilderCls.getMethod("allowPrivilegedPlaybackCapture", boolean.class).invoke(ruleBuilder, false);
            } catch (NoSuchMethodException ignored) {}
            try {
                ruleBuilderCls.getMethod("voiceCommunicationCaptureAllowed", boolean.class).invoke(ruleBuilder, true);
            } catch (NoSuchMethodException ignored) {}
            Object mixingRule = ruleBuilderCls.getMethod("build").invoke(ruleBuilder);

            Class<?> mixCls = Class.forName("android.media.audiopolicy.AudioMix");
            Class<?> mixBuilderCls = Class.forName("android.media.audiopolicy.AudioMix$Builder");
            Object mixBuilder = mixBuilderCls.getConstructor(ruleCls).newInstance(mixingRule);
            mixBuilderCls.getMethod("setFormat", AudioFormat.class).invoke(mixBuilder, AudioConfig.createAudioFormat());
            int routeLoopBack = mixCls.getField("ROUTE_FLAG_LOOP_BACK").getInt(null);
            mixBuilderCls.getMethod("setRouteFlags", int.class).invoke(mixBuilder, routeLoopBack);
            Object audioMix = mixBuilderCls.getMethod("build").invoke(mixBuilder);

            Class<?> policyCls = Class.forName("android.media.audiopolicy.AudioPolicy");
            Class<?> policyBuilderCls = Class.forName("android.media.audiopolicy.AudioPolicy$Builder");
            Object policyBuilder = policyBuilderCls.getConstructor(Context.class).newInstance(ctx);
            policyBuilderCls.getMethod("addMix", mixCls).invoke(policyBuilder, audioMix);
            policy = policyBuilderCls.getMethod("build").invoke(policyBuilder);

            Method register = AudioManager.class.getDeclaredMethod("registerAudioPolicyStatic", policyCls);
            register.setAccessible(true);
            int result = (int) register.invoke(null, policy);
            if (result != 0) throw new IllegalStateException("registerAudioPolicyStatic returned " + result);

            synchronized (AUDIO_LOCK) {
                if (audioClosed || audioStopping) throw new AudioCaptureException();
                audioPolicy = policy;
            }
            policy = null;

            Object activePolicy;
            synchronized (AUDIO_LOCK) { activePolicy = audioPolicy; }
            if (activePolicy == null) throw new AudioCaptureException();
            rec = (AudioRecord) policyCls.getMethod("createAudioRecordSink", mixCls).invoke(activePolicy, audioMix);
            if (rec == null || rec.getState() != AudioRecord.STATE_INITIALIZED) {
                throw new IllegalStateException("AudioRecord sink uninitialized");
            }
            rec.startRecording();

            synchronized (AUDIO_LOCK) {
                if (audioClosed || audioStopping) throw new AudioCaptureException();
                audioRecorder = rec;
                audioReader = new AudioRecordReader(rec);
            }
            rec = null;
            Ln.i("Isolated app audio active for " + PACKAGE + " (uid=" + uid + ")");
        } catch (AudioCaptureException e) {
            if (rec != null) try { rec.release(); } catch (Exception ignored) {}
            if (policy != null) unregisterAudioPolicy(policy);
            stopAudio(true);
            throw e;
        } catch (Exception e) {
            Ln.w("App window audio disabled: could not isolate audio for " + PACKAGE + ": " + e);
            if (rec != null) try { rec.release(); } catch (Exception ignored) {}
            if (policy != null) unregisterAudioPolicy(policy);
            stopAudio(true);
            throw new AudioCaptureException();
        }
    }

    /** Stop or release isolated audio and immediately unregister its per-UID AudioPolicy. */
    private static void stopAudio(boolean releaseRecorder) {
        Object pol;
        AudioRecord rec;
        synchronized (AUDIO_LOCK) {
            audioClosed = true;
            audioStopping = true;
            pol = audioPolicy;
            audioPolicy = null;
            rec = audioRecorder;
            if (releaseRecorder) {
                audioRecorder = null;
                audioReader = null;
            }
            AUDIO_LOCK.notifyAll();
        }
        if (rec != null) {
            try {
                if (releaseRecorder) {
                    rec.release();
                } else {
                    rec.stop();
                }
            } catch (Exception ignored) {}
        }
        if (pol != null) {
            unregisterAudioPolicy(pol);
        }
    }

    /** Unregister a previously registered AudioPolicy without throwing during teardown. */
    private static void unregisterAudioPolicy(Object policy) {
        try {
            Class<?> policyCls = Class.forName("android.media.audiopolicy.AudioPolicy");
            Method unregister = AudioManager.class.getDeclaredMethod("unregisterAudioPolicyAsyncStatic", policyCls);
            unregister.setAccessible(true);
            unregister.invoke(null, policy);
        } catch (Exception ignored) {}
    }

    /** Per-app AudioCapture implementation backed by a single RULE_MATCH_UID AudioPolicy. */
    private static final class AppAudioCapture implements AudioCapture {
        @Override
        public void checkCompatibility() throws AudioCaptureException {
            if (Build.VERSION.SDK_INT < 33) {
                Ln.w("App window audio disabled: per-app audio isolation requires Android 13+");
                throw new AudioCaptureException();
            }
        }

        @Override
        public void start() throws AudioCaptureException {
            startIsolatedAudio();
        }

        @Override
        public void stop() {
            stopAudio(true);
        }

        @Override
        public int read(ByteBuffer outDirectBuffer, MediaCodec.BufferInfo outBufferInfo) {
            AudioRecordReader r;
            synchronized (AUDIO_LOCK) { r = audioReader; }
            if (r == null || audioStopping) return -1;
            int n = r.read(outDirectBuffer, outBufferInfo);
            if (n <= 0 && audioStopping) return -1;
            return n;
        }
    }
}
