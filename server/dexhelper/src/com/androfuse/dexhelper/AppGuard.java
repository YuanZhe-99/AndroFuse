package com.androfuse.dexhelper;

import android.content.ComponentName;
import android.content.Context;
import android.content.pm.ActivityInfo;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.hardware.display.DisplayManager;
import android.os.Binder;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.IInterface;
import android.os.Parcel;
import android.os.SystemClock;
import android.view.Display;
import android.view.InputEvent;
import android.view.KeyCharacterMap;
import android.view.KeyEvent;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Monitors only the verified display and bounds Back at the root without changing phone power. */
final class AppGuard {

    interface Listener {
        void onRootBackBlocked();
    }

    private static final int KEYCODE_BACK = 4;
    private static final Pattern DISPLAY_ID_PATTERN = Pattern.compile("\\b(?:mDisplayId|displayId)=(\\d+)\\b");
    private static final Pattern PRIORITY_PATTERN = Pattern.compile("\\b(?:mPriority|priority)=(-?\\d+)\\b");

    private final Context sysCtx;
    private final int displayId;
    private final String targetPackage;
    private final Listener listener;
    private final DisplayManager displayManager;
    private final HandlerThread thread;
    private final Handler handler;
    private final AtomicBoolean closed = new AtomicBoolean(false);


    private Object atmBinder;
    private Object inputManager;
    private Method injectInputEventMethod;

    private DisplayManager.DisplayListener displayListener;
    private Object taskStackListenerProxy;
    private Object taskStackListenerToken;

    private volatile boolean everHadTask;
    enum Isolation { UNKNOWN, SHARED, ISOLATED }
    private volatile int groupId = -1;
    private String basicName;
    private final Runnable checkTasksRunnable = this::checkDisplayTasks;
    private AppGuard(Context sysCtx, int displayId, String targetPackage, Listener listener) {
        this.sysCtx = sysCtx;
        this.displayId = displayId;
        this.targetPackage = targetPackage;
        this.listener = listener;
        this.displayManager = (DisplayManager) sysCtx.getSystemService(Context.DISPLAY_SERVICE);
        this.thread = new HandlerThread("AndroFuse-AppGuard-" + displayId);
        this.thread.start();
        this.handler = new Handler(thread.getLooper());
    }

    /**
     * Starts an AppGuard supervisor for an active virtual display running {@code targetPackage}.
     *
     * <p>Inputs: system context, virtual {@code displayId > 0}, non-empty package name (optional leading '+'),
     * and optional root-Back listener.
     * Stops on loss of the display or its isolated group.
     */
    static AppGuard start(Context sysCtx, int displayId, String targetPackage, Listener listener, String basicGeneration) {
        if (sysCtx == null) {
            throw new IllegalArgumentException("system context is required");
        }
        if (displayId <= 0) {
            throw new IllegalArgumentException("AppGuard requires virtual displayId > 0, got " + displayId);
        }
        String pkg = targetPackage == null ? "" : targetPackage.trim();
        if (pkg.startsWith("+")) {
            pkg = pkg.substring(1).trim();
        }
        if (pkg.isEmpty()) {
            throw new IllegalArgumentException("targetPackage is required");
        }
        if (basicGeneration != null && !basicGeneration.matches("[0-9a-f]{16}")) throw new IllegalArgumentException("invalid generation");
        AppGuard guard = new AppGuard(sysCtx, displayId, pkg, listener);
        if (basicGeneration != null) guard.basicName = "AndroFuse-" + basicGeneration;
        try { guard.init(); } catch (RuntimeException e) { guard.close(); throw e; }
        return guard;
    }

    private void init() {
        if (!validDisplay()) throw new SecurityException("display unavailable");
        groupId = queryDisplayGroupId(displayManager.getDisplay(displayId));
        try {
            Class<?> smCls = Class.forName("android.os.ServiceManager");
            Method getSvc = smCls.getDeclaredMethod("getService", String.class);

            IBinder ab = (IBinder) getSvc.invoke(null, "activity_task");
            if (ab != null) {
                atmBinder = Class.forName("android.app.IActivityTaskManager$Stub")
                    .getMethod("asInterface", IBinder.class)
                    .invoke(null, ab);
            }
        } catch (Throwable ignored) {}

        try {
            inputManager = sysCtx.getSystemService(Context.INPUT_SERVICE);
            if (inputManager == null) {
                Class<?> imCls = Class.forName("android.hardware.input.InputManager");
                inputManager = imCls.getMethod("getInstance").invoke(null);
            }
            if (inputManager != null) {
                injectInputEventMethod = inputManager.getClass().getMethod("injectInputEvent", InputEvent.class, int.class);
            }
        } catch (Throwable ignored) {}

        displayListener = new DisplayManager.DisplayListener() {
            @Override public void onDisplayAdded(int id) { checkDisplayTasks(); }
            @Override public void onDisplayChanged(int id) { checkDisplayTasks(); }
            @Override public void onDisplayRemoved(int id) { if (id == displayId) close(); else checkDisplayTasks(); }
        };
        displayManager.registerDisplayListener(displayListener, handler);
        registerTaskStackListener();
        handler.postDelayed(checkTasksRunnable, 600L);
        handler.postDelayed(checkTasksRunnable, 1500L);
    }

    /** Reject Back if the display was detached, reassigned or is at the task root. */
    boolean shouldAllowBack() {
        if (closed.get() || !validDisplay()) {
            return false;
        }
        TaskState ts = queryDisplayTaskState();
        if (ts.totalActivities > 0) {
            everHadTask = true;
        }
        if (ts.totalActivities == 0) {
            if (everHadTask) {
                scheduleCheckDisplayTasks(20L);
            }
            notifyRootBackBlocked();
            return false;
        }
        if (ts.totalActivities > 1 || ts.taskCount > 1) {
            return true;
        }

        WindowInspect wi = inspectDisplayWindows(displayId);
        if (wi.imeVisible || wi.visibleAppWindows >= 2) {
            return true;
        }
        if (wi.hasBasePriority && wi.basePriority >= 0) return true;
        notifyRootBackBlocked();
        return false;
    }

    /**
     * Checks {@link #shouldAllowBack()} and, if allowed, injects {@code KEYCODE_BACK} targeting {@code displayId}.
     *
     * <p>Returns: {@code true} if Back was delivered to the app, {@code false} if blocked at the main screen.
     */
    boolean performBoundedBack() {
        if (!shouldAllowBack()) {
            return false;
        }
        long now = SystemClock.uptimeMillis();
        boolean downOk = injectKey(KeyEvent.ACTION_DOWN, KEYCODE_BACK, now, now);
        boolean upOk = injectKey(KeyEvent.ACTION_UP, KEYCODE_BACK, now, SystemClock.uptimeMillis());
        scheduleCheckDisplayTasks(180L);
        return downOk && upOk;
    }

    /** Ordinary windows require an exact session name and the unlocked phone, even for Back. */
    private boolean validDisplay() {
        if (basicName == null) return isolation() == Isolation.ISOLATED;
        Display target = displayManager.getDisplay(displayId);
        if (target == null || !target.isValid() || !basicName.equals(target.getName()) || isolation() == Isolation.UNKNOWN) return false;
        try {
            Display physical = displayManager.getDisplay(Display.DEFAULT_DISPLAY);
            if (physical == null || physical.getState() != Display.STATE_ON) return false;
            IBinder binder = (IBinder) Class.forName("android.os.ServiceManager").getMethod("getService", String.class).invoke(null, "window");
            Object wm = Class.forName("android.view.IWindowManager$Stub").getMethod("asInterface", IBinder.class).invoke(null, binder);
            return Boolean.FALSE.equals(Class.forName("android.view.IWindowManager").getMethod("isKeyguardLocked").invoke(wm));
        } catch (Exception e) { return false; }
    }

    /** A missing display, unknown type or incomplete topology cannot authorize input. */
    Isolation isolation() {
        try {
            Display target = displayManager.getDisplay(displayId);
            Method type = Display.class.getMethod("getType");
            int group = queryDisplayGroupId(target);
            if (group < 0 || (int) type.invoke(target) != 5) return Isolation.UNKNOWN;
            if (groupId >= 0 && groupId != group) return Isolation.UNKNOWN;
            if (group == 0) return Isolation.SHARED;
            boolean physical = false;
            for (Display d : displayManager.getDisplays()) {
                if (d.getDisplayId() != 0 && (int) type.invoke(d) != 1) continue;
                physical = true;
                int other = queryDisplayGroupId(d);
                if (other < 0) return Isolation.UNKNOWN;
                if (group == other) return Isolation.SHARED;
            }
            return physical ? Isolation.ISOLATED : Isolation.UNKNOWN;
        } catch (Exception e) { return Isolation.UNKNOWN; }
    }

    /** Release all pending callbacks and listeners. */
    void close() {
        if (!closed.compareAndSet(false, true)) {
            return;
        }
        handler.removeCallbacksAndMessages(null);
        if (displayManager != null && displayListener != null) {
            try {
                displayManager.unregisterDisplayListener(displayListener);
            } catch (Throwable ignored) {}
        }
        unregisterTaskStackListener();
        try {
            thread.quitSafely();
        } catch (Throwable ignored) {}
    }

    private void notifyRootBackBlocked() {
        if (listener != null && !closed.get()) {
            listener.onRootBackBlocked();
        }
    }

    private boolean injectKey(int action, int keycode, long downTime, long eventTime) {
        if (inputManager == null || injectInputEventMethod == null) {
            return false;
        }
        try {
            KeyEvent ev = new KeyEvent(downTime, eventTime, action, keycode, 0, 0,
                KeyCharacterMap.VIRTUAL_KEYBOARD, 0, 0, 0x101);
            KeyEvent.class.getMethod("setDisplayId", int.class).invoke(ev, displayId);
            Object res = injectInputEventMethod.invoke(inputManager, ev, 0);
            return !(res instanceof Boolean) || (Boolean) res;
        } catch (Throwable t) {
            return false;
        }
    }

    private static int queryDisplayGroupId(Display d) {
        if (d == null) {
            return -1;
        }
        try {
            Class<?> infoCls = Class.forName("android.view.DisplayInfo");
            Object info = infoCls.getDeclaredConstructor().newInstance();
            Method getInfo = Display.class.getMethod("getDisplayInfo", infoCls);
            Object ok = getInfo.invoke(d, info);
            if (ok instanceof Boolean && (Boolean) ok) {
                Field f = infoCls.getField("displayGroupId");
                return f.getInt(info);
            }
        } catch (Throwable ignored) {}
        return -1;
    }

    private void scheduleCheckDisplayTasks(long delayMs) {
        if (closed.get()) {
            return;
        }
        handler.removeCallbacks(checkTasksRunnable);
        handler.postDelayed(checkTasksRunnable, delayMs);
    }

    private void registerTaskStackListener() {
        if (atmBinder == null) {
            return;
        }
        try {
            Class<?> listenerCls = Class.forName("android.app.ITaskStackListener");
            Binder binder = new Binder() {
                @Override
                protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) {
                    if (code == INTERFACE_TRANSACTION) {
                        if (reply != null) {
                            reply.writeString("android.app.ITaskStackListener");
                        }
                        return true;
                    }
                    if (code >= FIRST_CALL_TRANSACTION && !closed.get()) {
                        scheduleCheckDisplayTasks(120L);
                        return true;
                    }
                    return false;
                }
            };
            taskStackListenerToken = binder;
            Object proxy = Proxy.newProxyInstance(
                listenerCls.getClassLoader(),
                new Class<?>[]{listenerCls, IInterface.class},
                (p, method, args) -> {
                    if ("asBinder".equals(method.getName())) {
                        return binder;
                    }
                    Class<?> rt = method.getReturnType();
                    if (rt == boolean.class) return false;
                    if (rt == int.class) return 0;
                    return null;
                }
            );
            Method reg = findMethod(atmBinder.getClass(), "registerTaskStackListener", listenerCls);
            if (reg != null) {
                reg.invoke(atmBinder, proxy);
                taskStackListenerProxy = proxy;
            }
        } catch (Throwable ignored) {}
    }

    private void unregisterTaskStackListener() {
        if (atmBinder != null && taskStackListenerProxy != null) {
            try {
                Class<?> listenerCls = Class.forName("android.app.ITaskStackListener");
                Method unreg = findMethod(atmBinder.getClass(), "unregisterTaskStackListener", listenerCls);
                if (unreg != null) {
                    unreg.invoke(atmBinder, taskStackListenerProxy);
                }
            } catch (Throwable ignored) {}
        }
        taskStackListenerProxy = null;
        taskStackListenerToken = null;
    }

    private void checkDisplayTasks() {
        if (closed.get()) return;
        if (!validDisplay()) { close(); return; }
        if (queryDisplayTaskState().totalActivities > 0) everHadTask = true;
    }

    private static final class TaskState {
        int taskCount;
        int totalActivities;
        ComponentName topActivity;
    }

    private TaskState queryDisplayTaskState() {
        TaskState state = new TaskState();
        if (atmBinder == null) {
            return state;
        }
        try {
            Method m = findMethod(atmBinder.getClass(), "getAllRootTaskInfosOnDisplay", int.class);
            if (m != null) {
                Object raw = m.invoke(atmBinder, displayId);
                if (raw instanceof List<?>) {
                    for (Object info : (List<?>) raw) {
                        accumulateTaskInfo(state, info, false);
                    }
                    return state;
                }
            }
        } catch (Throwable ignored) {}

        List<?> tasks = queryGlobalTasks(24);
        if (tasks != null) {
            for (Object info : tasks) {
                if (info == null) continue;
                int disp = getIntField(info, "displayId", -1);
                if (disp == displayId) {
                    accumulateTaskInfo(state, info, true);
                }
            }
        }
        return state;
    }

    private static void accumulateTaskInfo(TaskState state, Object info, boolean runningTask) {
        if (info == null) {
            return;
        }
        int actType = getActivityType(info);
        if (actType == 2 || actType == 3) { // ACTIVITY_TYPE_HOME / ACTIVITY_TYPE_RECENTS
            return;
        }
        if (hasBooleanField(info, "visible") && !getBooleanField(info, "visible", true)) {
            return;
        }
        if (hasBooleanField(info, "isVisible") && !getBooleanField(info, "isVisible", true)) {
            return;
        }
        int num = getIntField(info, "numActivities", 0);
        if (num <= 0 && !runningTask) {
            return;
        }
        if (num > 0) {
            state.taskCount++;
            state.totalActivities += num;
            if (state.topActivity == null) {
                state.topActivity = getComponentField(info, "topActivity");
            }
        }
    }

    private List<?> queryGlobalTasks(int maxNum) {
        if (atmBinder == null) {
            return null;
        }
        for (Method m : atmBinder.getClass().getMethods()) {
            if (!"getTasks".equals(m.getName())) {
                continue;
            }
            Class<?>[] pt = m.getParameterTypes();
            try {
                if (pt.length == 1 && pt[0] == int.class) {
                    Object res = m.invoke(atmBinder, maxNum);
                    if (res instanceof List<?>) return (List<?>) res;
                } else if (pt.length == 3 && pt[0] == int.class && pt[1] == boolean.class && pt[2] == boolean.class) {
                    Object res = m.invoke(atmBinder, maxNum, false, false);
                    if (res instanceof List<?>) return (List<?>) res;
                } else if (pt.length == 4 && pt[0] == int.class && pt[1] == boolean.class && pt[2] == boolean.class && pt[3] == int.class) {
                    Object res = m.invoke(atmBinder, maxNum, false, false, displayId);
                    if (res instanceof List<?>) return (List<?>) res;
                }
            } catch (Throwable ignored) {}
        }
        return null;
    }

    private static final class WindowInspect {
        boolean imeVisible;
        int visibleAppWindows;
        boolean hasBasePriority;
        int basePriority;
    }

    private static WindowInspect inspectDisplayWindows(int targetDisplayId) {
        WindowInspect out = new WindowInspect();
        java.lang.Process p = null;
        try {
            p = new ProcessBuilder("/system/bin/dumpsys", "window", "windows")
                .redirectErrorStream(true)
                .start();
            try (BufferedReader br = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
                boolean inBlock = false;
                int curDisplayId = -1;
                boolean curVisible = false;
                boolean curIme = false;
                boolean curBaseApp = false;
                boolean curIgnoreSys = false;
                boolean curHasPriority = false;
                int curPriority = 0;
                boolean expectBackCallbackPriority = false;

                String line;
                while ((line = br.readLine()) != null) {
                    String trimmed = line.trim();
                    if (trimmed.startsWith("Window #")) {
                        if (inBlock) {
                            recordWindow(out, targetDisplayId, curDisplayId, curVisible, curIme, curBaseApp, curIgnoreSys, curHasPriority, curPriority);
                        }
                        inBlock = true;
                        curDisplayId = -1;
                        curVisible = false;
                        curIme = trimmed.contains("InputMethod");
                        curBaseApp = false;
                        curIgnoreSys = trimmed.contains("Wallpaper");
                        curHasPriority = false;
                        curPriority = 0;
                        expectBackCallbackPriority = false;
                        continue;
                    }
                    if (!inBlock) {
                        continue;
                    }
                    if (trimmed.isEmpty()) {
                        expectBackCallbackPriority = false;
                        continue;
                    }
                    Matcher dm = DISPLAY_ID_PATTERN.matcher(trimmed);
                    if (dm.find()) {
                        try {
                            curDisplayId = Integer.parseInt(dm.group(1));
                        } catch (NumberFormatException ignored) {}
                    }
                    if (trimmed.contains("ty=INPUT_METHOD")) {
                        curIme = true;
                    } else if (trimmed.contains("ty=BASE_APPLICATION")) {
                        curBaseApp = true;
                    } else if (trimmed.contains("ty=WALLPAPER")
                        || trimmed.contains("ty=STATUS_BAR")
                        || trimmed.contains("ty=NAVIGATION_BAR")
                        || trimmed.contains("ty=NOTIFICATION_SHADE")) {
                        curIgnoreSys = true;
                    }
                    if (trimmed.contains("isVisible=true")
                        || trimmed.contains("isOnScreen=true")
                        || trimmed.contains("isReadyForDisplay()=true")) {
                        curVisible = true;
                    }
                    if (trimmed.contains("mOnBackInvokedCallbackInfo") || trimmed.contains("OnBackInvokedCallbackInfo")) {
                        expectBackCallbackPriority = true;
                    }
                    if (expectBackCallbackPriority) {
                        Matcher pm = PRIORITY_PATTERN.matcher(trimmed);
                        if (pm.find()) {
                            try {
                                curPriority = Integer.parseInt(pm.group(1));
                                curHasPriority = true;
                                expectBackCallbackPriority = false;
                            } catch (NumberFormatException ignored) {}
                        }
                    }
                }
                if (inBlock) {
                    recordWindow(out, targetDisplayId, curDisplayId, curVisible, curIme, curBaseApp, curIgnoreSys, curHasPriority, curPriority);
                }
            }
            if (!p.waitFor(1500L, TimeUnit.MILLISECONDS)) {
                p.destroyForcibly();
            }
        } catch (Throwable ignored) {
            if (p != null) {
                try { p.destroyForcibly(); } catch (Throwable ignored2) {}
            }
        }
        return out;
    }

    private static void recordWindow(
        WindowInspect out,
        int targetDisplayId,
        int dispId,
        boolean visible,
        boolean ime,
        boolean baseApp,
        boolean ignoreSys,
        boolean hasPriority,
        int priority
    ) {
        if (dispId != targetDisplayId || !visible) {
            return;
        }
        if (ime) {
            out.imeVisible = true;
            return;
        }
        if (ignoreSys) {
            return;
        }
        out.visibleAppWindows++;
        if (baseApp && hasPriority) {
            out.hasBasePriority = true;
            out.basePriority = priority;
        }
    }

    private static boolean isPredictiveBackEnabled(Context sysCtx, ComponentName comp) {
        PackageManager pm = sysCtx.getPackageManager();
        if (pm == null || comp == null) {
            return false;
        }
        try {
            ActivityInfo actInfo = pm.getActivityInfo(comp, PackageManager.GET_META_DATA);
            ApplicationInfo appInfo = actInfo.applicationInfo;
            try {
                Class<?> dCls = Class.forName("android.window.WindowOnBackInvokedDispatcher");
                for (Method m : dCls.getMethods()) {
                    if (!"isOnBackInvokedCallbackEnabled".equals(m.getName())) {
                        continue;
                    }
                    Class<?>[] pt = m.getParameterTypes();
                    if (pt.length == 3 && pt[0] == ActivityInfo.class && pt[1] == ApplicationInfo.class && Context.class.isAssignableFrom(pt[2])) {
                        Object res = m.invoke(null, actInfo, appInfo, sysCtx);
                        if (res instanceof Boolean) return (Boolean) res;
                    }
                }
            } catch (Throwable ignored) {}

            try {
                Method m = ActivityInfo.class.getMethod("isOnBackInvokedCallbackEnabled");
                Object res = m.invoke(actInfo);
                if (res instanceof Boolean && (Boolean) res) return true;
            } catch (Throwable ignored) {}
            try {
                if (appInfo != null) {
                    Method m = ApplicationInfo.class.getMethod("isOnBackInvokedCallbackEnabled");
                    Object res = m.invoke(appInfo);
                    if (res instanceof Boolean) return (Boolean) res;
                }
            } catch (Throwable ignored) {}

            // Android 16+ (SDK 36+) enables predictive back by default for targetSdk >= 36 unless opted out.
            if (Build.VERSION.SDK_INT >= 36 && appInfo != null && appInfo.targetSdkVersion >= 36) {
                return true;
            }
        } catch (Throwable ignored) {}
        return false;
    }

    private static Method findMethod(Class<?> cls, String name, Class<?>... params) {
        try {
            return cls.getMethod(name, params);
        } catch (Throwable t) {
            try {
                Method m = cls.getDeclaredMethod(name, params);
                m.setAccessible(true);
                return m;
            } catch (Throwable ignored) {
                return null;
            }
        }
    }

    private static int getActivityType(Object info) {
        try {
            Field cfgField = getField(info.getClass(), "configuration");
            if (cfgField != null) {
                Object cfg = cfgField.get(info);
                if (cfg != null) {
                    Field wcField = getField(cfg.getClass(), "windowConfiguration");
                    if (wcField != null) {
                        Object wc = wcField.get(cfg);
                        if (wc != null) {
                            Method m = wc.getClass().getMethod("getActivityType");
                            Object res = m.invoke(wc);
                            if (res instanceof Integer) return (Integer) res;
                        }
                    }
                }
            }
        } catch (Throwable ignored) {}
        return 0;
    }

    private static Field getField(Class<?> c, String name) {
        Class<?> cur = c;
        while (cur != null && cur != Object.class) {
            try {
                Field f = cur.getDeclaredField(name);
                f.setAccessible(true);
                return f;
            } catch (Throwable ignored) {}
            cur = cur.getSuperclass();
        }
        return null;
    }

    private static int getIntField(Object obj, String name, int def) {
        Field f = getField(obj.getClass(), name);
        if (f == null) return def;
        try {
            return f.getInt(obj);
        } catch (Throwable ignored) {
            return def;
        }
    }

    private static boolean hasBooleanField(Object obj, String name) {
        return getField(obj.getClass(), name) != null;
    }

    private static boolean getBooleanField(Object obj, String name, boolean def) {
        Field f = getField(obj.getClass(), name);
        if (f == null) return def;
        try {
            return f.getBoolean(obj);
        } catch (Throwable ignored) {
            return def;
        }
    }

    private static ComponentName getComponentField(Object obj, String name) {
        Field f = getField(obj.getClass(), name);
        if (f == null) return null;
        try {
            Object v = f.get(obj);
            return v instanceof ComponentName ? (ComponentName) v : null;
        } catch (Throwable ignored) {
            return null;
        }
    }
}
