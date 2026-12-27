package androidbridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMyGoCertAllowlistAndManifestContract(t *testing.T) {
	allowRaw, err := os.ReadFile(filepath.Join("android", "MyGoCertAllowlist.kt"))
	if err != nil {
		t.Fatalf("read MyGoCertAllowlist.kt: %v", err)
	}
	allowStr := string(allowRaw)
	for _, fp := range []string{
		"07101327f1d5b87c639513dd024c6366be66c2a04b0c5a6355ef1b09de141b5c",
		"596f6d72efceaf4135bfe6e0d4ba16a8eff17a929a1a06675499f8f8a6b25877",
		"7c498e2b8c45aa367c3d28c2f1532a6ce64f1e69a309bb3924b99e926c8a1fea",
		"aec4c7e2bf1f7668775608bbfbc671d72da4e3b222d5bd55af6a6197d13e4c81",
	} {
		if !strings.Contains(allowStr, fp) {
			t.Errorf("MyGoCertAllowlist.kt missing official SHA-256 cert fingerprint %s", fp)
		}
	}

	pluginRaw, err := os.ReadFile("mygo-plugin.json")
	if err != nil {
		t.Fatalf("read mygo-plugin.json: %v", err)
	}
	pluginStr := string(pluginRaw)
	for _, want := range []string{
		"${applicationId}.mygo.netid",
		"android.intent.action.MY_PACKAGE_REPLACED",
		"android.app.action.APP_BLOCK_STATE_CHANGED",
		"android.app.action.NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED",
		"dev.mygo.StandbyRecovery",
		"dev.mygo.MyGoIdentityProvider",
		"com.yuanzhe.mygo.action.IDENTITY_PROVIDER",
	} {
		if !strings.Contains(pluginStr, want) {
			t.Errorf("mygo-plugin.json missing %q", want)
		}
	}

	manifestRaw, err := os.ReadFile(filepath.Join("..", "androidcore", "kotlin", "src", "main", "AndroidManifest.xml"))
	if err != nil {
		t.Fatalf("read androidcore AndroidManifest.xml: %v", err)
	}
	manifestStr := string(manifestRaw)
	for _, want := range []string{
		"<queries>",
		"com.yuanzhe.easytiermygo",
		"android.intent.action.MAIN",
		"android.intent.category.LAUNCHER",
		"com.yuanzhe.mygo.action.IDENTITY_PROVIDER",
		"com.yuanzhe.easytiermygo.action.MYGO_NETBRIDGE",
	} {
		if !strings.Contains(manifestStr, want) {
			t.Errorf("androidcore AndroidManifest.xml missing %q", want)
		}
	}

	idRaw, err := os.ReadFile(filepath.Join("android", "MyGoIdentityProvider.kt"))
	if err != nil {
		t.Fatalf("read MyGoIdentityProvider.kt: %v", err)
	}
	idStr := string(idRaw)
	for _, want := range []string{
		"Binder.clearCallingIdentity()",
		"queryIntentContentProviders",
		"GET_PROVIDERS",
		"selfAndroidId",
		"onConverged",
		"MIN_RECONCILE_INTERVAL_MS",
	} {
		if !strings.Contains(idStr, want) {
			t.Errorf("MyGoIdentityProvider.kt missing %q", want)
		}
	}

	bridgeRaw, err := os.ReadFile(filepath.Join("android", "MyGoBridgeClient.kt"))
	if err != nil {
		t.Fatalf("read MyGoBridgeClient.kt: %v", err)
	}
	bridgeStr := string(bridgeRaw)
	for _, want := range []string{
		"attachLifecycle",
		"onForegroundChanged",
		"autoIdleUnbind",
		"fun wake()",
		"fun close()",
	} {
		if !strings.Contains(bridgeStr, want) {
			t.Errorf("MyGoBridgeClient.kt missing %q", want)
		}
	}

	powerRaw, err := os.ReadFile(filepath.Join("android", "Power.kt"))
	if err != nil {
		t.Fatalf("read Power.kt: %v", err)
	}
	powerStr := string(powerRaw)
	for _, want := range []string{
		"attachLifecycle(",
		"\"foregroundChanged\"",
		"\"wakeBridge\"",
		"\"closeBridge\"",
		"HostImpl.startHeadless(applicationContext)",
		"START_STICKY",
		"running = intent != null",
		"main.removeCallbacks(startupTimeout)",
		".setDeleteIntent(delete)",
		".setOngoing(true)",
		".setOnlyAlertOnce(true)",
		"main.removeCallbacks(restoreNotice)",
		"if (current !== this || !running) return",
		"nm.areNotificationsEnabled()",
		"nm.notify(NOTIFICATION_ID, notice(intent))",
		"binderCalls.execute",
		"unregisterNetworkCallback",
		"unregisterContentObserver",
		"lastNetKind == \"wifi\"",
		"epoch == discoveryEpoch",
	} {
		if !strings.Contains(powerStr, want) {
			t.Errorf("Power.kt missing %q", want)
		}
	}
}

func TestProbeSafeByDefault(t *testing.T) {
	c := Probe()
	if c.Platform == "" {
		t.Fatalf("expected non-empty Platform")
	}

	SyncCompanionWidget(true, 41235, 86)
	ws := CurrentWidgetState()
	if !ws.CompanionActive || ws.WirelessADBPort != 41235 || ws.BatteryPct != 86 {
		t.Fatalf("unexpected widget state: %+v", ws)
	}
}

// TestDaemonCallbackOwnership guards late Binder replies and service-only initialization.
func TestDaemonCallbackOwnership(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("android", "Daemon.kt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, guard := range []string{"if (!eventsReady) return", "if (remote !== binder) return lastStatus", "if (remote !== b) return JSONObject()", "StandbyRecovery.request(it)"} {
		if !strings.Contains(string(raw), guard) {
			t.Errorf("missing Binder guard %q", guard)
		}
	}
}

// TestActivityLeaseReleasesWhenIdle checks the wake/Wi-Fi lease is held only while transfers
// keep touching it and drops on its own after the idle window (PLAN §9.1-3).
func TestActivityLeaseReleasesWhenIdle(t *testing.T) {
	old := activeIdle
	activeIdle = 80 * time.Millisecond
	defer func() { activeIdle = old }()

	if ActiveHeld() {
		t.Fatal("lease must start released")
	}
	TouchActive()
	for range 3 {
		time.Sleep(40 * time.Millisecond)
		TouchActive() // continuing activity keeps it held
		if !ActiveHeld() {
			t.Fatal("lease dropped while activity continued")
		}
	}
	time.Sleep(200 * time.Millisecond)
	if ActiveHeld() {
		t.Fatal("lease still held after the idle window")
	}
	TouchActive()
	ReleaseActive()
	if ActiveHeld() {
		t.Fatal("ReleaseActive must drop the lease immediately")
	}
}
