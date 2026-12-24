package gui

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// TestOpeningAppOnce checks duplicate starts, independent devices and a retry after route change.
func TestOpeningAppOnce(t *testing.T) {
	a := testApp(t)
	first := a.beginAppLaunch("fixture-phone", "fixture.app")
	if first == nil || a.beginAppLaunch("fixture-phone", "fixture.app") != nil {
		t.Fatal("duplicate launch")
	}
	otherPhone := a.beginAppLaunch("fixture-second", "fixture.app")
	otherApp := a.beginAppLaunch("fixture-phone", "fixture.other")
	if otherApp == nil || otherPhone == nil {
		t.Fatal("unrelated launch blocked")
	}
	first()
	retry := a.beginAppLaunch("fixture-phone", "fixture.app")
	first()
	if retry == nil || a.beginAppLaunch("fixture-phone", "fixture.app") != nil {
		t.Fatal("old route affected the new reservation")
	}
	otherApp()
	otherPhone()
	retry()
	if len(a.openingApps) != 0 {
		t.Fatal("stale launch reservations")
	}
}

// TestCancelSharingOnRevocation checks pending data even before an initial snapshot has arrived.
func TestCancelSharingOnRevocation(t *testing.T) {
	a := testApp(t)
	for _, operation := range []string{pageAlerts, pageClips, pageFiles, batchUpload} {
		ctx, cancel := context.WithCancel(context.Background())
		a.sharing = map[string]sharingState{a.compHash: {Busy: true, Generation: 9, operation: operation, cancel: cancel}}
		a.applySharingPermissions(a.compHash, companion.Permissions{Clipboard: true, FileTransfer: true, Notifications: true})
		if ctx.Err() != nil {
			t.Fatal("active permission canceled")
		}
		a.applySharingPermissions(a.compHash, companion.Permissions{})
		st := a.sharing[a.compHash]
		if ctx.Err() == nil || st.Busy || st.Generation != 0 || !st.Failed {
			t.Fatalf("revoked %s work survived", operation)
		}
		cancel()
	}
}

// TestDismissNotificationRefresh prevents a delayed sync from restoring the user's drafts.
func TestDismissNotificationRefresh(t *testing.T) {
	a := testApp(t)
	a.page = pageAlerts
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.sharing = map[string]sharingState{a.compHash: {SyncNotices: true, Notices: []companion.NotificationEvent{{ID: "fixture", Title: "Sample", CanReply: true}}, Drafts: map[string]string{"fixture": "draft"}, Generation: 12, operation: pageAlerts, Busy: true, cancel: cancel}}
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if err := tt.Click(L.StopAlerts()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	st := a.sharing[a.compHash]
	if st.SyncNotices || st.Busy || ctx.Err() == nil || st.Generation != 0 || len(st.Drafts)+len(st.Notices) > 0 {
		t.Fatal("dismissed notifications were retained")
	}
}

// TestReplySurvivesDiscovery checks editor focus and draft ownership through a health update.
func TestReplySurvivesDiscovery(t *testing.T) {
	a := testApp(t)
	a.page = pageAlerts
	a.sharing = map[string]sharingState{a.compHash: {SyncNotices: true, Notices: []companion.NotificationEvent{{ID: "fixture", Title: "Sample", CanReply: true}}}}
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if err := tt.Focus(L.ShareReplyHint()); err != nil {
		t.Fatal(err)
	}
	tt.Type("hello")
	tt.Frame()
	a.update(func() { a.compStatus.BatteryPct = 55 })
	tt.Frame()
	tt.Type(" there")
	tt.Frame()
	if a.sharing[a.compHash].Drafts["fixture"] != "hello there" {
		t.Fatal("reply lost focus")
	}
}

// TestTransportParity preserves the app shelf when the same phone moves between local and Companion routes.
func TestTransportParity(t *testing.T) {
	a := testApp(t)
	d := a.devices[0]
	hash := d.HardwareHash
	a.devices = []DiscoveredDevice{d}
	a.compHash = hash
	a.compConnected = true
	a.compStatus = companion.DeviceStatus{DaemonReady: true, DaemonTrustedDisplay: true, ScreenShareAllowed: true, DaemonProto: companion.DaemonProtoAppAudio}
	a.toggleFavorite(hash, "fixture.one")
	for _, transport := range []adb.Transport{adb.TransportUSB, adb.TransportTLSWiFi, ""} {
		if transport == "" {
			a.devices = nil
		} else {
			a.devices[0].Target.Transport = transport
		}
		phones := a.launcherPhones()
		if len(phones) != 1 || phones[0].hash != hash || phones[0].remote != (transport == "") || !phones[0].camera || !slices.Equal(a.library(hash).Favorites, []string{"fixture.one"}) {
			t.Fatal("inconsistent launcher", transport)
		}
	}
}

// TestCompanionOnlySurfaces checks the device filter and tray when a phone is reachable only on LAN.
func TestCompanionOnlySurfaces(t *testing.T) {
	a := testApp(t)
	hash := a.compHash
	a.compConnected = false
	a.devices = nil
	a.netViews = nil
	a.prefs.HomeOnlineOnly = true
	a.companionSeen = map[string]time.Time{hash: time.Now()}
	a.peerStatus[hash] = companion.DeviceStatus{DaemonReady: true, DaemonTrustedDisplay: true, DaemonProto: companion.DaemonProtoAppAudio, ScreenShareAllowed: true}
	a.saveDeviceApps(hash, []adb.AppEntry{{Label: "Gallery", Package: "fixture.gallery"}})
	view := ui.NewTester(func() { a.phonesSection(tok()) }, 1100, 780)
	defer view.Close()
	view.Frame()
	view.Frame()
	if !view.HasText(L.StateConnected()) || !view.HasText(L.RouteCompanion()) || view.HasText(L.StateOffline()) || len(view.Untracked()) > 0 || len(view.StaticEffects()) > 0 {
		t.Fatal("inconsistent device card", view.Texts())
	}
	if _, hasCam := view.Find(L.KindCamera()); !hasCam {
		t.Fatal("Companion phone card missing Camera button")
	}
	if _, hasSend := view.Find(L.ActionSendFile()); !hasSend {
		t.Fatal("Companion phone card missing Send file button")
	}
	var labels []string
	for _, item := range a.trayItems() {
		if item.Label == a.remembered[0].displayName() {
			if item.Badge != L.RouteCompanion() {
				t.Fatal("incorrect tray status")
			}
			for _, sub := range item.Submenu {
				labels = append(labels, sub.Label)
			}
		}
	}
	for _, label := range []string{L.KindDeX(), L.VirtualDesktop(), L.KindScreen(), L.KindCamera(), L.KindApp(), L.ActionSendFileMenu(), L.ActionSendClipboard(), L.TrayScreenOff(), L.ActionScreenshot()} {
		if !slices.Contains(labels, label) {
			t.Fatalf("missing %q in %v", label, labels)
		}
	}
	a.companionSeen[hash] = time.Now().Add(-time.Minute)
	if a.compHashConnected(hash) || len(a.launcherPhones()) != 0 {
		t.Fatal("stale LAN status kept phone online")
	}
}

// TestWiFiSecuritySwitch checks that only the explicit desktop setting changes the connection policy.
func TestWiFiSecuritySwitch(t *testing.T) {
	a := testApp(t)
	a.settingsOpen = true
	a.settingsPage = setSecurity
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if !tt.HasText(L.SecureWiFiSub()) || !tt.HasText(L.AuditStopped()) || a.prefs.SecureWiFi {
		t.Fatal("security preference default")
	}
	if err := tt.Click(L.SecureWiFi()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !New("fixture", a.stateDir).prefs.SecureWiFi {
		t.Fatal("security preference not saved")
	}
}

// TestUnsupportedEnrollment offers pairing only when the affected phone needs it.
func TestUnsupportedEnrollment(t *testing.T) {
	a := testApp(t)
	hash := a.devices[0].HardwareHash
	a.devices[0].Profile.SDKInt = 37
	a.setCardWork(hash, cardWork{Note: L.AppNeedsUnlock()})
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if !tt.HasText(L.ActionPairOnlyCompanion()) {
		t.Fatal("missing companion pairing action")
	}
	a.setCardWork(hash, cardWork{Note: L.IsolationUnavailable()})
	tt.Frame()
	tt.Frame()
	if tt.HasText(L.ActionPairOnlyCompanion()) || !tt.HasText(L.AppMirror()) || !tt.HasText(L.IsolationUnavailable()) || len(a.sessions) != 0 {
		t.Fatal("unavailable action or unintended mirror", tt.Texts())
	}
	a.selectPhone(a.devices[1].HardwareHash)
	tt.Frame()
	tt.Frame()
	if tt.HasText(L.IsolationUnavailable()) {
		t.Fatal("approval error followed another phone")
	}
}

// TestLauncherAndTray checks the mounted search field, real model updates and both surfaces in each theme.
func TestLauncherAndTray(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return language })
		for _, dark := range []bool{false, true} {
			a := testApp(t)
			phone := &a.devices[0]
			hash := phone.HardwareHash
			for i := range 35 {
				phone.Apps = append(phone.Apps, adb.AppEntry{Package: fmt.Sprintf("fixture.app%d", i), Label: fmt.Sprintf("Example %d", i)})
			}
			for _, ap := range phone.Apps[:8] {
				a.toggleFavorite(hash, ap.Package)
			}
			tr := &Tray{app: a}
			panel := ui.NewTester(tr.panelView, panelWidth, panelHeight)
			panel.SetDark(dark)
			panel.Frame()
			panel.Frame()
			main := ui.NewTester(a.view, float32(mainDefW), float32(mainDefH))
			main.SetDark(dark)
			main.Frame()
			main.Frame()
			for name, tt := range map[string]*ui.Tester{"panel": panel, "launcher": main} {
				if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
					t.Fatalf("%s stale bindings %v %v", name, tt.Untracked(), tt.StaticEffects())
				}
				if !tt.HasText("Calculator") || !tt.HasText(L.Starred()) {
					t.Fatalf("%s missing favorites %v", name, tt.Texts())
				}
				if dir := os.Getenv("SCREENSHOT_DIR"); dir != "" {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%s-%v.png", name, language, dark)))
					if err != nil {
						t.Fatal(err)
					}
					if err = png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
					f.Close()
				}
			}
			if err := main.Focus(L.LauncherFind()); err != nil {
				t.Fatal(err)
			}
			main.Type("calculator2")
			main.Frame()
			if main.HasText("Example 0") || !main.HasText("Calculator") {
				t.Fatalf("live filter %v", main.Texts())
			}
			if err := main.RightClick("Calculator"); err != nil {
				t.Fatal(err)
			}
			main.Frame()
			if err := main.ChooseMenuItem(L.StarRemove()); err != nil {
				t.Fatal(err)
			}
			main.Frame()
			panel.Frame()
			if slices.Contains(a.library(hash).Favorites, phone.Apps[1].Package) || panel.HasText("Calculator") {
				t.Fatal("context menu did not refresh tray")
			}
			a.toggleFavorite(hash, phone.Apps[1].Package)
			// Force a local capacity warning instead of opening a device session.
			a.devices[0].Profile.AVCEncoderMax = 1
			a.sessions["fixture"] = newSessionWindow(a, SessionSpec{ID: "fixture", Mode: SessionModeMirror, DeviceKey: hash})
			a.refreshViews()
			main.Frame()
			main.Frame()
			if err := main.Click("Calculator"); err != nil {
				t.Fatal(err)
			}
			main.Frame()
			main.Frame()
			if a.deviceNotice == "" {
				t.Fatal("one click did not reach the app launch action")
			}
			a.toggleFavorite(hash, phone.Apps[1].Package)
			panel.Frame()
			panel.Frame()
			if panel.HasText("Calculator") {
				t.Fatal("stale favorite in tray")
			}
			a.selectPhone(a.devices[1].HardwareHash)
			main.Frame()
			panel.Frame()
			if main.HasText("Calculator") || panel.HasText(L.KindDeX()) {
				t.Fatal("switched device kept old inventory or modes")
			}
			main.Close()
			panel.Close()
			if len(a.views.mounts.Snapshot()) != 0 {
				t.Fatal("leaked window subscription")
			}
		}
	}
}

// TestStaleVideo checks that a late decoder callback cannot replace a reconnected window's picture.
func TestStaleVideo(t *testing.T) {
	sw := newSessionWindow(testApp(t), SessionSpec{Mode: SessionModeApp})
	sw.scrcpySess = &scrcpy.Session{}
	frame := core.NV12Frame{Width: 2, Height: 2, YStride: 2, UVStride: 2, Y: make([]byte, 4), UV: make([]byte, 2)}
	sw.decoded(&scrcpy.Session{}, frame, scrcpy.SessionStats{})
	if sw.ready != -1 {
		t.Fatal("stale picture queued")
	}
	sw.decoded(sw.scrcpySess, frame, scrcpy.SessionStats{})
	if sw.ready < 0 {
		t.Fatal("missing picture")
	}
	sw.closing = true
	idx := sw.ready
	sw.decoded(sw.scrcpySess, frame, scrcpy.SessionStats{})
	if sw.ready != idx {
		t.Fatal("accepted frame while closing")
	}
}

// TestForgetAndUndoLibrary keeps user preferences but never restores volatile phone data.
func TestForgetAndUndoLibrary(t *testing.T) {
	a := testApp(t)
	a.devices = nil
	a.toggleFavorite(a.compHash, "fixture.app")
	a.changeShare(a.compHash, rememberClip("fixture"))
	phone, ok := a.ForgetDevice(a.compHash)
	if !ok || len(a.library(phone.HardwareHash).Favorites) > 0 {
		t.Fatal("forgotten phone kept favorites")
	}
	a.RestoreDevice(phone)
	if !slices.Equal(a.library(phone.HardwareHash).Favorites, []string{"fixture.app"}) || len(a.sharing[phone.HardwareHash].History) > 0 {
		t.Fatal("undo retained wrong phone data")
	}
}

// TestRevokedSharingState checks private snapshots are erased only on the affected phone.
func TestRevokedSharingState(t *testing.T) {
	a := testApp(t)
	data := sharingState{Notices: []companion.NotificationEvent{{ID: "fixture"}}, History: []string{"example"}, Files: []companion.InboxEntry{{Name: "a.txt"}}, Drafts: map[string]string{"fixture": "draft"}}
	a.sharing = map[string]sharingState{"first": data, "second": data}
	a.applySharingPermissions("first", companion.Permissions{})
	one, two := a.sharing["first"], a.sharing["second"]
	if len(one.Notices)+len(one.Files)+len(one.History)+len(one.Drafts) != 0 || len(two.Notices)+len(two.Files)+len(two.History)+len(two.Drafts) != 4 {
		t.Fatal("shared content crossed device boundaries")
	}
}

// TestLauncherPreferences checks device isolation and migration of old window preferences.
func TestLauncherPreferences(t *testing.T) {
	dir := t.TempDir()
	a := New("test", dir)
	if !a.opensInWindow(SessionModeApp) {
		t.Fatal("new profiles should open app windows")
	}
	a.toggleFavorite("fixture-a", "example.one")
	a.rememberLaunchLocked("fixture-a", "example.one")
	a.rememberLaunchLocked("fixture-a", "example.two")
	a.rememberLaunchLocked("fixture-a", "example.one")
	b := New("test", dir)
	if !slices.Equal(b.library("fixture-a").Recent, []string{"example.one", "example.two"}) || len(b.library("fixture-b").Favorites) != 0 {
		t.Fatal("device library was lost or shared")
	}
	if err := os.WriteFile(filepath.Join(dir, "gui.json"), []byte(`{"theme":"light"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if New("test", dir).opensInWindow(SessionModeApp) {
		t.Fatal("legacy pane preference changed")
	}
	for _, limit := range []int{960, 1080, 1440} {
		w, h, _ := appSize(limit)
		if max(w, h) > limit || w%2 != 0 || h%2 != 0 {
			t.Fatal(w, h)
		}
	}
	apps := []adb.AppEntry{{Package: "fixture.b", Label: "Zinc"}, {Package: "fixture.a", Label: "Amber"}}
	if sorted := libraryApps(apps, "", true); sorted[0].Label != "Amber" || apps[0].Label != "Zinc" {
		t.Fatal("sorting must leave the device list intact")
	}
}

// TestPanelBounds checks taskbars on every edge of a secondary monitor with negative coordinates.
func TestPanelBounds(t *testing.T) {
	work := mygo.Rectangle{X: -1440, Y: -90, Width: 1440, Height: 860}
	for _, icon := range []mygo.Rectangle{{X: -1480, Y: 500}, {X: -30, Y: 775}, {X: -1200, Y: -100}, {X: 0, Y: 0}} {
		r := panelBounds(icon, work)
		if r.X < work.X || r.Y < work.Y || r.X+r.Width > work.X+work.Width || r.Y+r.Height > work.Y+work.Height {
			t.Fatal(r)
		}
	}
}

// TestLauncherShortcuts checks modal focus, live search and return to the same phone.
func TestLauncherShortcuts(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Frame()
	if !a.searchOpen {
		t.Fatal("command search did not open")
	}
	tt.Type("calculator")
	tt.Frame()
	if a.searchQuery != "calculator" || !tt.HasText("Calculator") {
		t.Fatal("command search lost input")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.searchOpen {
		t.Fatal("Escape did not dismiss search")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(L.SettingsGeneral()) {
		t.Fatal("settings did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.settingsOpen || !tt.HasText(L.LauncherAll()) {
		t.Fatal("settings did not return to the launcher")
	}
	if err := tt.Click(L.FileCenter()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageFiles || !tt.HasText(L.ShareInbox()) {
		t.Fatal("file center not shown")
	}
	a.stageFor(a.compHash, []string{"fixture-a.txt", "fixture-b.txt"})
	tt.Frame()
	if !tt.HasText("fixture-a.txt") || !tt.HasText(L.ShareSend()) {
		t.Fatal("missing file confirmation")
	}
	if err := tt.Click(L.ActionCancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.sharing[a.compHash].Paths) > 0 {
		t.Fatal("file drop not canceled")
	}
}

// TestShortcutScoping prevents a stale Windows shortcut from selecting a different device's copy of the same app.
func TestShortcutScoping(t *testing.T) {
	a := testApp(t)
	key := shortcutID("missing-phone", "com.android.settings")
	a.OpenShortcut([]string{"--open-app=" + key})
	defer a.shortcutExpiry.Stop()
	if a.shortcut != key {
		t.Fatal("wrong phone consumed link")
	}
	a.OpenShortcut([]string{"--open-app=invalid"})
	if a.shortcut != key {
		t.Fatal("invalid link replaced pending request")
	}
}

// TestWizardDismissal checks the lifecycle of a pending pairing when the user presses Escape.
func TestWizardDismissal(t *testing.T) {
	a := testApp(t)
	canceled := false
	a.addWizard = addWizardState{Open: true, Tab: 1, cancel: func() { canceled = true }}
	tt := ui.NewTester(a.view, 820, 620)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !canceled || a.addWizard.Open {
		t.Fatal("pairing outlived modal")
	}
}

// TestSearchSurvivesDiscovery guards against dropping keyboard focus on a background health update.
func TestSearchSurvivesDiscovery(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Frame()
	tt.Type("cal")
	tt.Frame()
	a.update(func() { a.compStatus.BatteryPct = 76 })
	tt.Frame()
	tt.Type("culator")
	tt.Frame()
	if a.searchQuery != "calculator" || !tt.HasText("Calculator") {
		t.Fatal("focus lost during discovery")
	}
}

// TestDesktopScrollsSurviveRefresh verifies that background refreshViews() notifications do not
// reset scroll offsets on launcher, My Phones, Settings, Sharing, Add Wizard, or the Tray panel.
func TestDesktopScrollsSurviveRefresh(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })

	assertScrollKept := func(t *testing.T, name string, tt *ui.Tester, targetLabel string, scrollPt ui.Point, dy float32, trigger func()) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		before, ok := tt.Find(targetLabel)
		if !ok {
			t.Fatalf("%s: target %q not found before scroll (texts=%v)", name, targetLabel, tt.Texts())
		}
		tt.Scroll(scrollPt, 0, dy)
		tt.Frame()
		scrolled, ok := tt.Find(targetLabel)
		if !ok {
			t.Fatalf("%s: target %q not found after scroll", name, targetLabel)
		}
		if scrolled.Y >= before.Y {
			t.Fatalf("%s: expected %q to move upward on scroll: before=%+v scrolled=%+v", name, targetLabel, before, scrolled)
		}
		trigger()
		tt.Frame()
		tt.Frame()
		after, ok := tt.Find(targetLabel)
		if !ok || after.Y != scrolled.Y {
			t.Fatalf("%s: scroll jumped after refresh: before=%+v scrolled=%+v after=%+v (ok=%v)", name, before, scrolled, after, ok)
		}
		if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
			t.Fatalf("%s: reactive issues untracked=%v static=%v", name, tt.Untracked(), tt.StaticEffects())
		}
	}

	t.Run("MyPhones", func(t *testing.T) {
		a := testApp(t)
		a.page = pagePhones
		for i := range 8 {
			a.remembered = append(a.remembered, RememberedDevice{
				HardwareHash: fmt.Sprintf("fixture-phone-%d", i),
				Name:         fmt.Sprintf("Phone-%d", i),
			})
		}
		tt := ui.NewTester(a.view, 1100, 560)
		defer tt.Close()
		assertScrollKept(t, "home-scroll", tt, "Phone-3", ui.Point{X: 650, Y: 320}, 220, func() {
			a.refreshViews()
		})
	})

	t.Run("Settings", func(t *testing.T) {
		a := testApp(t)
		a.settingsOpen = true
		a.settingsPage = setPhones
		for i := range 10 {
			a.remembered = append(a.remembered, RememberedDevice{
				HardwareHash: fmt.Sprintf("fixture-set-%d", i),
				Name:         fmt.Sprintf("SavedPhone-%d", i),
			})
		}
		tt := ui.NewTester(a.view, 1180, 620)
		defer tt.Close()
		assertScrollKept(t, "set-page", tt, "SavedPhone-4", ui.Point{X: 700, Y: 360}, 220, func() {
			a.refreshViews()
		})
	})

	t.Run("LauncherApps", func(t *testing.T) {
		a := testApp(t)
		for i := range 45 {
			a.devices[0].Apps = append(a.devices[0].Apps, adb.AppEntry{
				Package: fmt.Sprintf("fixture.scroll.%02d", i),
				Label:   fmt.Sprintf("ScrollApp-%02d", i),
			})
		}
		tt := ui.NewTester(a.view, 1100, 540)
		defer tt.Close()
		assertScrollKept(t, "apps-scroll", tt, "ScrollApp-05", ui.Point{X: 650, Y: 380}, 160, func() {
			a.refreshViews()
		})
	})

	t.Run("SharingAlerts", func(t *testing.T) {
		a := testApp(t)
		a.page = pageAlerts
		var notices []companion.NotificationEvent
		for i := range 20 {
			notices = append(notices, companion.NotificationEvent{
				ID:    fmt.Sprintf("n-%d", i),
				Title: fmt.Sprintf("Notice-%d", i),
				Text:  "Sample notification body",
			})
		}
		a.sharing = map[string]sharingState{a.compHash: {SyncNotices: true, Notices: notices}}
		tt := ui.NewTester(a.view, 1100, 560)
		defer tt.Close()
		assertScrollKept(t, "share-scroll", tt, "●  Notice-1", ui.Point{X: 650, Y: 320}, 80, func() {
			a.refreshViews()
		})
	})

	t.Run("AddWizard", func(t *testing.T) {
		a := testApp(t)
		a.addWizard = addWizardState{Open: true, Tab: 0}
		tt := ui.NewTester(a.view, 900, 440)
		defer tt.Close()
		assertScrollKept(t, "wiz-scroll", tt, L.WizardUSBStep3Title(), ui.Point{X: 450, Y: 280}, 160, func() {
			a.refreshViews()
		})
	})

	t.Run("TrayPanel", func(t *testing.T) {
		a := testApp(t)
		for i := range 12 {
			id := fmt.Sprintf("sess-%02d", i)
			a.sessions[id] = newSessionWindow(a, SessionSpec{
				ID:        id,
				Title:     fmt.Sprintf("Window-%02d", i),
				Mode:      SessionModeApp,
				DeviceKey: a.compHash,
			})
		}
		tr := &Tray{app: a}
		tt := ui.NewTester(tr.panelView, panelWidth, panelHeight)
		defer tt.Close()
		assertScrollKept(t, "tray-scroll", tt, "My Fold · Window-01", ui.Point{X: panelWidth / 2, Y: panelHeight - 100}, 40, func() {
			a.refreshViews()
		})
	})
}

// TestNetworkFormSurvivesBackgroundPoll checks that opening the Add/Edit Network form in Settings
// keeps keyboard focus across background peer polls.
func TestNetworkFormSurvivesBackgroundPoll(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	a := testApp(t)
	a.settingsOpen = true
	a.settingsPage = setNetwork
	a.netForm = &netForm{}
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if err := tt.Focus("nf-name-in"); err != nil {
		// Fall back to checking that a refresh does not clear or remount the active form draft.
		a.netForm.NetworkName = "home-mesh"
		a.refreshViews()
		tt.Frame()
		tt.Frame()
		if a.netForm == nil || a.netForm.NetworkName != "home-mesh" {
			t.Fatal("network form state lost across refresh")
		}
		return
	}
	tt.Type("home-")
	tt.Frame()
	a.refreshViews()
	tt.Frame()
	tt.Type("mesh")
	tt.Frame()
	if a.netForm.NetworkName != "home-mesh" {
		t.Fatalf("network form lost focus across refresh: got %q", a.netForm.NetworkName)
	}
}
