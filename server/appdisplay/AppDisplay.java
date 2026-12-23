// AndroFuse app-window extension to scrcpy v5.0.1. See THIRD_PARTY_NOTICES.md.
package com.genymobile.scrcpy.video;

import android.companion.AssociationInfo;
import android.companion.AssociationRequest;
import android.companion.CompanionDeviceManager;
import android.content.Context;
import android.content.IntentSender;
import android.content.pm.FeatureInfo;
import android.content.pm.PackageManager;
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
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.File;
import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.PrintStream;
import java.util.concurrent.CountDownLatch;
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
    private static int group, association;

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

    /** A role held by shell alone cannot authorize new CDM requests on Android 17. */
    private static boolean canRequest(Context ctx) throws Exception {
        PackageManager pm = ctx.getPackageManager();
        if (!pm.hasSystemFeature(PackageManager.FEATURE_COMPANION_DEVICE_SETUP)
                || ctx.checkSelfPermission("android.permission.REQUEST_COMPANION_PROFILE_APP_STREAMING") != 0
                || ctx.checkSelfPermission("android.permission.REQUEST_COMPANION_SELF_MANAGED") != 0) return false;
        FeatureInfo[] features = pm.getPackageInfo(ctx.getOpPackageName(), PackageManager.GET_CONFIGURATIONS).reqFeatures;
        if (features != null) for (FeatureInfo f : features) {
            if (PackageManager.FEATURE_COMPANION_DEVICE_SETUP.equals(f.name)) return true;
        }
        return false;
    }

    /** Explicit phone-side approval. Never invoked by launching an app or by a network client. */
    public static void main(String[] args) throws Exception {
        android.os.Looper.prepareMainLooper();
        Workarounds.apply();
        CompanionDeviceManager cdm = companion();
        if (args.length != 1) throw new IllegalArgumentException("expected approve, check or revoke");
        if ("check".equals(args[0])) { ownedGrant(cdm); RECEIPT.println("AFGRANT1|READY"); return; }
        if ("revoke".equals(args[0])) {
            try { cdm.disassociate(ownedGrant(cdm)); }
            catch (StaleGrant gone) { /* Only the local marker remains. */ }
            Os.remove(GRANT);
            RECEIPT.println("AFGRANT1|REVOKED");
            return;
        }
        if (!"approve".equals(args[0])) throw new IllegalArgumentException("invalid operation");
        Context ctx = FakeContext.get();
        if (new File(GRANT).exists()) {
            try { ownedGrant(cdm); RECEIPT.println("AFGRANT1|READY"); return; }
            catch (StaleGrant revoked) { RECEIPT.println("AFGRANT1|STALE"); return; }
        }
        if (!canRequest(ctx)) { RECEIPT.println("AFGRANT1|UNSUPPORTED"); return; }
        if (ctx.getSystemService(android.app.KeyguardManager.class).isKeyguardLocked()) { RECEIPT.println("AFGRANT1|LOCKED"); return; }
        CountDownLatch done = new CountDownLatch(1);
        AssociationRequest req = new AssociationRequest.Builder().setSelfManaged(true).setDisplayName("AndroFuse")
            .setDeviceProfile(PROFILE).setForceConfirmation(true).build();
        cdm.associate(req, Runnable::run, new CompanionDeviceManager.Callback() {
            @Override public void onAssociationPending(IntentSender sender) {
                try { ctx.startIntentSender(sender, null, 0, 0, 0); }
                catch (Exception e) { onFailure("confirmation unavailable"); }
            }
            @Override public void onFailure(CharSequence message) { RECEIPT.println("AFGRANT1|DENIED"); done.countDown(); }
            @Override public void onAssociationCreated(AssociationInfo info) {
                boolean created = false;
                try {
                    if (!info.isSelfManaged() || !PROFILE.equals(info.getDeviceProfile())) throw new SecurityException();
                    long approved = approvedAt(info);
                    FileDescriptor fd = Os.open(GRANT, OsConstants.O_CREAT | OsConstants.O_EXCL | OsConstants.O_WRONLY, 0600);
                    created = true;
                    try (DataOutputStream out = new DataOutputStream(new FileOutputStream(fd))) {
                        out.writeInt(info.getId()); out.writeLong(approved); out.flush(); Os.fsync(fd);
                    } finally { Os.close(fd); }
                    RECEIPT.println("AFGRANT1|READY");
                } catch (Exception e) {
                    if (created) new File(GRANT).delete();
                    cdm.disassociate(info.getId());
                    RECEIPT.println("AFGRANT1|DENIED");
                }
                finally { done.countDown(); }
            }
        });
        if (!done.await(90, TimeUnit.SECONDS)) RECEIPT.println("AFGRANT1|TIMEOUT");
    }

    /** Create the display on the original encoder surface after verifying the current user's grant. */
    public static synchronized VirtualDisplay create(Surface surface, int width, int height, int dpi) throws Exception {
        if (surface == null || !surface.isValid() || display != null || GENERATION == null || !GENERATION.matches("[0-9a-f]{16}")
                || PACKAGE == null || !PACKAGE.matches("[a-zA-Z0-9_]+(\\.[a-zA-Z0-9_]+)+")) throw new IllegalArgumentException("invalid app session");
        try {
            association = ownedGrant(companion());
            Context ctx = FakeContext.get();
            for (String permission : new String[]{"CREATE_VIRTUAL_DEVICE", "ADD_TRUSTED_DISPLAY", "ADD_ALWAYS_UNLOCKED_DISPLAY", "INJECT_EVENTS"}) {
                if (ctx.checkSelfPermission("android.permission." + permission) != 0) throw new SecurityException("missing display permission");
            }
            displays = ctx.getSystemService(DisplayManager.class);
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
            group = isolatedGroup();
            watcher = new HandlerThread("AndroFuse-Display"); watcher.start();
            listener = new DisplayManager.DisplayListener() {
                @Override public void onDisplayAdded(int id) { recheck(); }
                @Override public void onDisplayChanged(int id) { recheck(); }
                @Override public void onDisplayRemoved(int id) { recheck(); }
            };
            displays.registerDisplayListener(listener, new Handler(watcher.getLooper()));
            return display;
        } catch (Exception e) { close(); throw e; }
    }

    /** Read both type and group from one framework snapshot. An unavailable field is an error. */
    private static int[] info(Display d) throws Exception {
        Class<?> cls = Class.forName("android.view.DisplayInfo");
        Object value = cls.getConstructor().newInstance();
        if (!d.isValid() || !Boolean.TRUE.equals(Display.class.getMethod("getDisplayInfo", cls).invoke(d, value))) throw new IllegalStateException("display unavailable");
        return new int[]{cls.getField("type").getInt(value), cls.getField("displayGroupId").getInt(value)};
    }

    /** Check device membership and all physical display groups, including folded panels. */
    private static int isolatedGroup() throws Exception {
        Display target = display.getDisplay(); int id = target.getDisplayId(); int[] vd = info(target);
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
        try { if (group == isolatedGroup() && association == ownedGrant(companion())) return; } catch (Exception ignored) {}
        close(); System.exit(1);
    }

    /** Acknowledge once, only after scrcpy has installed its input position mapper. */
    public static synchronized void ready() {
        if (verified) return;
        recheck();
        verified = true;
        RECEIPT.println("AFAPP2|" + GENERATION + "|vdm|" + display.getDisplay().getDisplayId() + "|" + group + "|isolated|stream|ok");
    }

    /** Filter all app control messages before they reach the stock dispatcher. */
    public static synchronized boolean allow(int type, int key, String text) {
        if (!verified) return false;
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
        if (listener != null) try { displays.unregisterDisplayListener(listener); } catch (Exception ignored) {}
        if (watcher != null) watcher.quitSafely();
        if (display != null) try { display.release(); } catch (Exception ignored) {}
        if (owner != null) try { owner.getClass().getMethod("close").invoke(owner); } catch (Exception ignored) {}
        display = null; owner = null; watcher = null; listener = null;
    }
}
