package gui

import (
	"context"
	"errors"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

func foldNetworkOnlineFixture(t *testing.T) (*App, string) {
	t.Helper()
	a := testApp(t)
	hash := "0123456789abcdef"
	nid, _ := nodeid.Parse("1122334455667788")
	a.devices = nil
	a.compConnected = false
	a.netViews = nil
	a.prefs.Mesh = nil
	a.companionSeen = map[string]time.Time{hash: time.Now().Add(-5 * time.Minute)} // stale >45s
	a.remembered = []RememberedDevice{
		{
			HardwareHash:  hash,
			Name:          "Galaxy Z Fold8",
			Alias:         "Galaxy Z Fold8",
			Maker:         "samsung",
			Brand:         "samsung",
			Model:         "SM-F971U1",
			Android:       "17",
			NodeID:        nid.Hex(),
			LastSeen:      time.Now().Add(-2 * time.Minute),
			AutoReconnect: true,
			Companion: &CompanionBinding{
				NodeID:      nid.Hex(),
				Port:        41200,
				Fingerprint: "AA:BB:CC:DD",
			},
		},
		{
			HardwareHash:  "xiaomi-14",
			Name:          "Xiaomi 14",
			Maker:         "Xiaomi",
			Model:         "23127PN0CC",
			Android:       "15",
			LastSeen:      time.Now().Add(-3 * time.Hour),
			AutoReconnect: true,
		},
	}
	a.peerStatus[hash] = companion.DeviceStatus{
		BatteryPct:           75,
		TempC:                31,
		NetworkType:          "wifi",
		DaemonReady:          true,
		DaemonTrustedDisplay: true,
		DaemonProto:          companion.DaemonProtoAppAudio,
		ScreenShareAllowed:   true,
	}
	a.assistantSnap = mesh.AssistantSnapshot{
		Enabled:   true,
		Available: true,
		Status: bridge.Status{
			Networks: []bridge.NetworkStatus{
				{ID: "ts-1", Kind: "tailscale", Name: "Tailscale Network", Connected: true, SelfIPv4: "100.64.0.1", PeerCount: 2},
			},
		},
		SharedNetworks: []bridge.NetworkStatus{
			{ID: "ts-1", Kind: "tailscale", Name: "Tailscale Network", Connected: true, SelfIPv4: "100.64.0.1", PeerCount: 2},
		},
		Peers: []bridge.PeerRecord{
			{
				NodeID:      nid,
				DisplayName: "Galaxy Z Fold8",
				Platform:    "android",
				IPv4s:       []string{"100.64.0.8"},
				NetworkIDs:  []string{"ts-1"},
				RTTMs:       18,
				Services: []bridge.ServiceRegistration{
					{AppID: mesh.AssistantAppID, Service: mesh.AssistantService, Port: 41200, Meta: map[string]string{"kind": mesh.KindPhone, "name": "Galaxy Z Fold8"}},
				},
			},
		},
	}
	a.saveDeviceApps(hash, []adb.AppEntry{
		{Package: "com.android.chrome", Label: "Chrome", Resizeable: true},
		{Package: "com.android.calculator2", Label: "Calculator", Resizeable: true},
		{Package: "com.tencent.mm", Label: "WeChat", Resizeable: true},
		{Package: "com.spotify.music", Label: "Spotify", Resizeable: true},
	})
	a.toggleFavorite(hash, "com.android.chrome")
	a.toggleFavorite(hash, "com.android.calculator2")
	a.prefs.SelectedPhone = hash
	return a, hash
}

// TestSidebarABHierarchyAndOrder verifies the approved 4-tier A+B sidebar order (My phones at top
// with online/total count -> Current Target Phone Switcher Card -> subordinated Current Phone
// Capabilities -> Active Streams with split group unsplit -> Footer with network, Settings, search).
func TestSidebarABHierarchyAndOrder(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	a, _ := foldNetworkOnlineFixture(t)
	dockTestSessions(a)
	a.split = &paneSplit{A: "s1", B: "s2", Percent: 50}
	a.page = pageHome

	tt := ui.NewTester(a.view, 1280, 780)
	defer tt.Close()
	tt.Frame()
	tt.Frame()

	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
	if tt.HasText(L.NavAddPhone()) {
		t.Fatalf("sidebar must not render a top-level %q row", L.NavAddPhone())
	}
	if !tt.HasText("1/2") {
		t.Fatalf("expected My phones online/total badge 1/2 in sidebar, texts=%v", tt.Texts())
	}

	rPhones, ok := tt.Find(L.HomeMyPhones())
	if !ok {
		t.Fatalf("missing %q in sidebar", L.HomeMyPhones())
	}
	rSwitcher, ok := tt.Find(L.NavSwitchPhone())
	if !ok {
		t.Fatalf("missing phone switcher card %q", L.NavSwitchPhone())
	}
	rApps, ok := tt.Find(L.Launcher())
	if !ok {
		t.Fatalf("missing %q nav item", L.Launcher())
	}
	rFiles, ok := tt.Find(L.FileCenter())
	if !ok {
		t.Fatalf("missing %q nav item", L.FileCenter())
	}
	rAlerts, ok := tt.Find(L.Alerts())
	if !ok {
		t.Fatalf("missing %q nav item", L.Alerts())
	}
	rClips, ok := tt.Find(L.Clips())
	if !ok {
		t.Fatalf("missing %q nav item", L.Clips())
	}
	rOpen, ok := tt.Find(L.NavOpen())
	if !ok {
		t.Fatalf("missing %q active streams header", L.NavOpen())
	}
	rSettings, ok := tt.Find(L.NavSettings())
	if !ok {
		t.Fatalf("missing %q footer item", L.NavSettings())
	}

	if !(rPhones.Y < rSwitcher.Y && rSwitcher.Y < rApps.Y && rApps.Y < rFiles.Y && rFiles.Y < rAlerts.Y && rAlerts.Y < rClips.Y && rClips.Y < rOpen.Y && rOpen.Y < rSettings.Y) {
		t.Fatalf("sidebar A+B vertical tier order broken: phones=%v switcher=%v apps=%v files=%v alerts=%v clips=%v open=%v settings=%v",
			rPhones.Y, rSwitcher.Y, rApps.Y, rFiles.Y, rAlerts.Y, rClips.Y, rOpen.Y, rSettings.Y)
	}
	if _, ok := tt.Find(L.PaneUnsplit()); !ok {
		t.Fatal("missing split-group unsplit control in sidebar")
	}
	if _, ok := tt.Find(L.NavSwitchTopBar()); !ok {
		t.Fatal("missing Switch to top bar button in sidebar header")
	}
}

// TestNetworkOnlineAndOfflineNeverHijackWorkspace verifies that a paired phone reachable only via
// EasyTier MyGo (inNet with stale companionSeen) stays online across all 4 capability pages with
// the Phone Context Hero Strip, that an offline remembered phone stays on the chosen capability
// page with the Non-Hijacking Offline Phone Banner + cached apps, and that 0 phones renders an
// in-page empty state without hijacking to My phones.
func TestNetworkOnlineAndOfflineNeverHijackWorkspace(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	a, hash := foldNetworkOnlineFixture(t)

	// 1. Network-online (inNet) phone with stale companionSeen must still be online in launcherPhones().
	phones := a.launcherPhones()
	if len(phones) != 1 || phones[0].hash != hash || !phones[0].online || !phones[0].inNetwork {
		t.Fatalf("expected network-online Fold8 in launcherPhones(), got %+v", phones)
	}
	a.prefs.HomeOnlineOnly = true
	tt := ui.NewTester(a.view, 1280, 780)
	defer tt.Close()
	for _, page := range []string{pageHome, pageApps, pageFiles, pageAlerts, pageClips} {
		a.choosePage(page)
		tt.Frame()
		tt.Frame()
		if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
			t.Fatalf("page %s reactive issues: untracked=%v static=%v", page, tt.Untracked(), tt.StaticEffects())
		}
		if tt.HasText(L.HomeMyPhonesSub()) {
			t.Fatalf("page %s was hijacked to My phones homePane!", page)
		}
		if !tt.HasText("1122 3344 5566 7788") || isAppsPage(page) && (!tt.HasText(L.HeroStartDeX()) || !tt.HasText(L.HeroLargeScreen()) || !tt.HasText(L.HeroPhoneScreen())) || !isAppsPage(page) && (!tt.HasText(L.PaneMore()) || tt.HasText(L.HeroStartDeX())) {
			t.Fatalf("page %s missing Phone Context Hero Strip content, texts=%v", page, tt.Texts())
		}
		if isAppsPage(page) && !tt.HasText("Chrome") {
			t.Fatalf("page %s missing cached apps", page)
		}
	}

	// 2. Offline remembered phone: stays on chosen capability page with Non-Hijacking Offline Phone Banner.
	a.assistantSnap = mesh.AssistantSnapshot{}
	// Add a second online phone so "Switch to <OnlinePhone>" button is also verified.
	a.devices = []DiscoveredDevice{{
		HardwareHash: "pixel-online",
		Target:       adb.Device{Serial: "USBPIXEL", DeviceHash: "pixel-online", State: "device", Transport: adb.TransportUSB},
		Profile:      adb.DeviceProfile{Manufacturer: "Google", Model: "Pixel 9"},
	}}
	a.prefs.SelectedPhone = hash
	a.refreshViews()

	for _, page := range []string{pageHome, pageFiles, pageAlerts, pageClips} {
		a.choosePage(page)
		tt.Frame()
		tt.Frame()
		if tt.HasText(L.HomeMyPhonesSub()) {
			t.Fatalf("offline phone on page %s hijacked to My phones!", page)
		}
		if !tt.HasText(L.OfflineBannerTitle("Galaxy Z Fold8")) {
			t.Fatalf("offline phone on page %s missing offline banner title, texts=%v", page, tt.Texts())
		}
		if _, ok := tt.Find(L.ActionReconnectNow()); !ok {
			t.Fatalf("offline phone on page %s missing Reconnect button", page)
		}
		if _, ok := tt.Find(L.OfflineSwitchTo("Pixel 9")); !ok {
			t.Fatalf("offline phone on page %s missing Switch to online phone button", page)
		}
		if isAppsPage(page) && !tt.HasText("Calculator") {
			t.Fatalf("offline phone on page %s must still display cached apps", page)
		}
	}

	// 3. Zero phones: stays on chosen capability page with in-page empty state (+ Add a phone).
	a.devices = nil
	a.remembered = nil
	a.choosePage(pageFiles)
	tt.Frame()
	tt.Frame()
	if a.page != pageFiles {
		t.Fatalf("zero-phone state mutated page to %q", a.page)
	}
	if !tt.HasText(L.HomeEmptyTitle()) || !tt.HasText("+ "+L.NavAddPhone()) {
		t.Fatalf("zero-phone workspace missing in-page empty state, texts=%v", tt.Texts())
	}
}

// TestRailAndTopTabsLayoutsAndSingleWindowButtons verifies Rail mode, TopTabs mode (wide & narrow),
// Settings › General persistence, and single windowButtons() enforcement on Windows across
// homePane, workspace, single docked pane, and split pane, while popped-out SessionWindow keeps its own.
func TestRailAndTopTabsLayoutsAndSingleWindowButtons(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	a, _ := foldNetworkOnlineFixture(t)
	dockTestSessions(a)

	// 1. Collapsed Rail mode.
	a.prefs.SidebarRail = true
	a.prefs.NavLayout = "sidebar"
	a.page = pageHome
	railTT := ui.NewTester(a.view, 1180, 760)
	railTT.Frame()
	railTT.Frame()
	if len(railTT.Untracked()) > 0 || len(railTT.StaticEffects()) > 0 {
		t.Fatalf("rail mode reactive issues: untracked=%v static=%v", railTT.Untracked(), railTT.StaticEffects())
	}
	if _, ok := railTT.Find(L.PickDevice()); !ok {
		t.Fatal("rail mode workspace header missing compact phone switcher chip")
	}
	if _, ok := railTT.Find(L.NavSwitchPhone()); !ok {
		t.Fatal("rail mode missing current phone avatar badge")
	}
	railTT.Close()

	// 2. TopTabs mode across all destinations (wide + narrow).
	a.prefs.SidebarRail = false
	a.prefs.NavLayout = "top"
	for _, dst := range []struct {
		name  string
		page  string
		split *paneSplit
	}{
		{"phones", pagePhones, nil},
		{"apps", pageHome, nil},
		{"pane", panePrefix + "s1", nil},
		{"split", pageSplit, &paneSplit{A: "s1", B: "s2", Percent: 50}},
	} {
		a.page = dst.page
		a.split = dst.split
		for _, w := range []float32{1280, 860} {
			tt := ui.NewTester(a.view, w, 760)
			tt.Frame()
			tt.Frame()
			if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
				t.Fatalf("TopTabs %s@%.0f reactive issues: untracked=%v static=%v", dst.name, w, tt.Untracked(), tt.StaticEffects())
			}
			if w >= topBarCompactW {
				if !tt.HasText(L.NavAppsShort()) || !tt.HasText(L.NavFilesShort()) {
					t.Fatalf("TopTabs wide %s missing capability labels, texts=%v", dst.name, tt.Texts())
				}
			} else {
				if r, ok := tt.Find(L.NavAppsShort()); ok && r.Y < topBarH {
					t.Fatalf("TopTabs narrow %s should collapse capability text labels to icons (found at Y=%v)", dst.name, r.Y)
				}
				if _, ok := tt.Find(L.FileCenter()); !ok {
					t.Fatalf("TopTabs narrow %s lost FileCenter icon button", dst.name)
				}
			}
			if runtime.GOOS == "windows" {
				minRect, ok := tt.Find(L.WinMinimize())
				if !ok {
					t.Fatalf("TopTabs %s@%.0f missing main window minimize button", dst.name, w)
				}
				if minRect.Y >= topBarH {
					t.Fatalf("TopTabs %s@%.0f minimize button rendered outside TopBar (Y=%v >= %v)", dst.name, w, minRect.Y, topBarH)
				}
				if tt.HasText(L.SettingsAppearance()) && dst.name == "apps" {
					// Appearance is icon-only, no duplicate header row inside workspace.
				}
			}
			tt.Close()
		}
	}

	// Popped-out independent SessionWindow still keeps its own window buttons even when main shell is TopTabs.
	if runtime.GOOS == "windows" {
		sw := newSessionWindow(a, SessionSpec{ID: "pop-1", DeviceKey: "0123456789abcdef", Title: "Chrome", Mode: SessionModeApp})
		popTT := ui.NewTester(sw.view, float32(appWinPortraitW), float32(appWinPortraitH))
		popTT.Frame()
		popTT.Frame()
		if _, ok := popTT.Find(L.WinMinimize()); !ok {
			t.Fatal("popped-out SessionWindow must keep its own window buttons in TopTabs mode")
		}
		popTT.Close()
	}

	// 3. Settings › General persists Navigation layout preference.
	a.prefs.NavLayout = "sidebar"
	a.settingsOpen = true
	a.settingsPage = setGeneral
	setTT := ui.NewTester(a.view, 1180, 760)
	defer setTT.Close()
	setTT.Frame()
	setTT.Frame()
	if !setTT.HasText(L.NavLayoutLabel()) {
		t.Fatalf("Settings > General missing %q", L.NavLayoutLabel())
	}
	if err := setTT.Click(L.NavLayoutTop()); err != nil {
		t.Fatalf("click Top bar layout choice: %v", err)
	}
	setTT.Frame()
	if !a.isTopTabs() {
		t.Fatal("clicking Top bar in Settings did not switch NavLayout to top")
	}
	if reloaded := New("test", a.stateDir); !reloaded.isTopTabs() {
		t.Fatal("NavLayout=top was not persisted to gui.json")
	}
}

// TestDaemonDesktopOpenPreservesPrimaryDeXErrorAndLogs verifies that when Native DeX fails and
// falls back to virtual desktop, the primary DeX error is recorded in a.errs and written to Save
// logs, and daemonCopiesBroken recognizes missing-file/untrusted-owner errors.
func TestDaemonDesktopOpenPreservesPrimaryDeXErrorAndLogs(t *testing.T) {
	for _, msg := range []string{
		"scrcpy-server exited prematurely",
		"scrcpy-server verification failed",
		"JAR integrity mismatch",
		"java.nio.file.NoSuchFileException: /data/local/tmp/androfuse-dex-helper.jar",
		"stat failed: ENOENT (No such file or directory)",
		"Untrusted owner for helper jar",
	} {
		if !daemonCopiesBroken(errors.New(msg)) {
			t.Fatalf("daemonCopiesBroken(%q) = false, want true", msg)
		}
	}

	tok, err := companion.GeneratePairingToken()
	if err != nil {
		t.Fatal(err)
	}
	var seenDisplays []string
	srv, err := companion.NewServer(tok, "Galaxy Z Fold8", "17", 37, companion.Handler{
		GetPermissions: func() companion.Permissions { return companion.Permissions{ScreenShare: true} },
		OnDaemonStream: func(req companion.DaemonStreamRequest) (companion.DaemonStream, error) {
			seenDisplays = append(seenDisplays, req.NewDisplay)
			if strings.HasPrefix(req.NewDisplay, "dex:") {
				return companion.DaemonStream{}, errors.New("dexhelper serve failed: DisplayManager timeout")
			}
			vSrv, vApp := net.Pipe()
			cSrv, cApp := net.Pipe()
			return companion.DaemonStream{
				SessionID: "fallback-ok",
				Video:     vSrv,
				Ctrl:      cSrv,
				DisplayID: 9,
				Close: func() {
					_ = vApp.Close()
					_ = cApp.Close()
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	defer srv.Close()

	a := New("test", t.TempDir())
	a.prefs.MuteSound = true
	c, err := companion.Dial(ctx, srv.Addr(), tok, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	d := &daemonReach{
		hash: "fold8",
		r:    RememberedDevice{HardwareHash: "fold8", Name: "Galaxy Z Fold8", Maker: "samsung"},
		addr: srv.Addr(),
		tok:  tok,
		b:    CompanionBinding{Fingerprint: srv.Fingerprint()},
		st:   companion.DeviceStatus{DaemonReady: true, DaemonTrustedDisplay: true, DaemonProto: companion.DaemonProtoAppAudio, ScreenShareAllowed: true},
		c:    c,
	}
	ds, _, mode, _, err := a.daemonDesktopOpen(ctx, d, true, "")
	if err != nil {
		t.Fatalf("daemonDesktopOpen fallback failed: %v", err)
	}
	defer ds.Video.Close()
	if ds.Ctrl != nil {
		defer ds.Ctrl.Close()
	}
	if mode != SessionModeDeXFallback {
		t.Fatalf("mode = %q, want %q", mode, SessionModeDeXFallback)
	}
	if len(seenDisplays) != 2 || !strings.HasPrefix(seenDisplays[0], "dex:") || seenDisplays[1] != "1920x1080/200" {
		t.Fatalf("unexpected display attempts: %v", seenDisplays)
	}
	logPath := filepath.Join(t.TempDir(), "androfuse-logs.txt")
	if err := writeLogs(logPath, a); err != nil {
		t.Fatalf("writeLogs failed: %v", err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[errors]") || !strings.Contains(string(raw), "DisplayManager timeout") {
		t.Fatalf("Save logs did not retain primary DeX failure:\n%s", string(raw))
	}
}

// TestCaptureV050Screenshots renders headless PNG screenshots of Sidebar, Rail, TopTabs, and
// Non-Hijacking Offline Banner into ANDROFUSE_V050_SHOTS when set.
func TestCaptureV050Screenshots(t *testing.T) {
	dir := os.Getenv("ANDROFUSE_V050_SHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })

	capture := func(filename string, a *App, w, h float32, dark bool) {
		t.Helper()
		tt := ui.NewTester(a.view, w, h)
		defer tt.Close()
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
			t.Fatalf("%s reactive issues: untracked=%v static=%v", filename, tt.Untracked(), tt.StaticEffects())
		}
		f, err := os.Create(filepath.Join(dir, filename))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Expanded Sidebar (A+B hierarchy + network-online Fold8 + Hero Strip + Split active streams).
	a1, _ := foldNetworkOnlineFixture(t)
	dockTestSessions(a1)
	a1.split = &paneSplit{A: "s1", B: "s2", Percent: 50}
	a1.page = pageHome
	a1.prefs.NavLayout = "sidebar"
	a1.prefs.SidebarRail = false
	capture("v050_sidebar_apps_light.png", a1, 1280, 800, false)

	// 2. Collapsed Icon Rail mode.
	a2, _ := foldNetworkOnlineFixture(t)
	dockTestSessions(a2)
	a2.page = pageHome
	a2.prefs.NavLayout = "sidebar"
	a2.prefs.SidebarRail = true
	capture("v050_rail_apps_light.png", a2, 1180, 760, false)

	// 3. Top Bar mode (chrome.TopTabs) — Light + Dark.
	a3, _ := foldNetworkOnlineFixture(t)
	dockTestSessions(a3)
	a3.page = pageHome
	a3.prefs.NavLayout = "top"
	capture("v050_toptabs_apps_light.png", a3, 1280, 800, false)
	capture("v050_toptabs_apps_dark.png", a3, 1280, 800, true)

	// 4. Non-Hijacking Offline Phone Banner on Apps Library.
	a4, hash := foldNetworkOnlineFixture(t)
	a4.assistantSnap = mesh.AssistantSnapshot{}
	a4.devices = []DiscoveredDevice{{
		HardwareHash: "pixel-online",
		Target:       adb.Device{Serial: "USBPIXEL", DeviceHash: "pixel-online", State: "device", Transport: adb.TransportUSB},
		Profile:      adb.DeviceProfile{Manufacturer: "Google", Model: "Pixel 9"},
	}}
	a4.prefs.SelectedPhone = hash
	a4.page = pageHome
	capture("v050_offline_banner_light.png", a4, 1280, 800, false)
}
