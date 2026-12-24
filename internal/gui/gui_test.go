package gui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/dex"
	"github.com/YuanZhe-99/AndroFuse/internal/mcp"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	"github.com/YuanZhe-99/AndroFuse/internal/vm"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a := New("test", t.TempDir())
	a.compConnected = true
	a.compStatus = companion.DeviceStatus{
		BatteryPct:        88,
		Charging:          true,
		TempC:             33.4,
		NetworkType:       "vpn",
		ForegroundPackage: "com.android.chrome",
		WirelessADBPort:   41235,
	}
	a.vmStatus = vm.Status{
		State:          vm.StateStopped,
		NativeABI:      "arm64-v8a",
		SystemImagePkg: "system-images;android-36;google_apis;arm64-v8a",
		VMRoot:         filepath.Join(t.TempDir(), "vm"),
		AVDName:        "Pixel_9a_API_36",
		AvailableAVDs:  []string{"Pixel_9a_API_36"},
		UsingHostSDK:   true,
	}
	a.mcpStatus = mcp.Status{
		Enabled: false,
		Audit: []mcp.AuditEntry{
			{Method: "server.emergency_stop", Allowed: true, Outcome: "revoked"},
		},
	}
	a.cameraBridgeURL = "http://127.0.0.1:27190/camera/test.mjpeg"
	a.compHash = "0123456789abcdef"
	a.prefs.Mesh = &MeshPrefs{Networks: []MeshNetwork{{ID: "net-home", Label: "Home", NetworkName: "home-mesh", Join: true, ListenPort: 31452}, {ID: "net-office", NetworkName: "office"}}, Accept: true, PairNetwork: "net-home"}
	a.netViews["net-home"] = netView{Status: mesh.Status{Running: true}, Info: mesh.Info{IPv4: "10.126.126.1", NAT: "FullCone", Peers: []mesh.Peer{{Hostname: "AndroFuse-phone-0a1b2c3d Galaxy Z Fold8", IPv4: "10.126.126.12", Direct: true, Latency: 3}, {Hostname: "AndroFuse-phone-77aa01ff Pixel 8 Pro", IPv4: "10.126.126.13", Latency: 48}, {Hostname: "PublicServer_CloudCone-S196V", Direct: true, Latency: 23}, {Hostname: "AndroFuse-pc-1234abcd STUDIO", IPv4: "10.126.126.2", Direct: true, Latency: 5}}}}
	a.remembered = []RememberedDevice{
		{HardwareHash: "0123456789abcdef", Name: "Galaxy Z Fold8", Alias: "My Fold", Maker: "samsung", Model: "SM-F971U1", Android: "17", AutoReconnect: true, Companion: &CompanionBinding{MeshHost: "AndroFuse-phone-0a1b2c3d Fold"}},
		{HardwareHash: "xiaomi-14", Name: "Xiaomi 14", Maker: "Xiaomi", Model: "23127PN0CC", Android: "15", AutoReconnect: true},
	}
	a.diagReady = true
	a.diag = HostDiagnostics{
		CoreLoaded: true,
		CoreABI:    core.ABIVersion,
		SelfCheck: core.SelfCheck{
			OS:                     "windows",
			ProcessArch:            "arm64",
			NativeArch:             "arm64",
			OSBuild:                26300,
			MediaFoundationPresent: true,
			H264HWDecoder:          true,
			H264AnyDecoder:         true,
			HEVCHWDecoder:          true,
			HEVCAnyDecoder:         true,
			WiFiDirectAPI:          true,
			MiracastIEProvider:     true,
		},
		ADBFound:   true,
		ADBVersion: "Android Debug Bridge version 1.0.41",
	}
	a.mdnsServices = []adb.MDNSService{
		{
			Instance:    "adb-***",
			ServiceType: "_adb-tls-connect._tcp",
			Addr:        "127.0.0.1:41235",
			MaskedAddr:  "127.*.*.*:41235",
			CanConnect:  true,
		},
	}
	a.devices = []DiscoveredDevice{
		{
			HardwareHash: "0123456789abcdef",
			Target: adb.Device{
				Serial:     "TESTUSB001",
				MaskedID:   "TES****001",
				DeviceHash: "0123456789abcdef",
				State:      "device",
				Model:      "Galaxy Fold",
				Transport:  adb.TransportUSB,
			},
			Transports: []adb.Device{
				{
					Serial:     "TESTUSB001",
					MaskedID:   "TES****001",
					DeviceHash: "0123456789abcdef",
					State:      "device",
					Model:      "Galaxy Fold",
					Transport:  adb.TransportUSB,
				},
				{
					Serial:     "192.168.1.40:41235",
					MaskedID:   "192.*.*.*:41235",
					DeviceHash: "wificonnhash0001",
					State:      "device",
					Model:      "Galaxy Fold",
					Transport:  adb.TransportTLSWiFi,
				},
			},
			Profile: adb.DeviceProfile{
				HardwareHash:   "0123456789abcdef",
				Manufacturer:   "samsung",
				Model:          "SM-F971U1",
				MarketName:     "Galaxy Z Fold8",
				AndroidRelease: "17",
				SDKInt:         37,
				OneUIVersion:   "90000",
				AVCEncoderMax:  16,
			},
			DexProbe: dex.ProbeReport{
				HasSemBuilder:        true,
				HasConnectWithConfig: true,
			},
			TruthDeX: dex.TruthVerdict{
				Backend:      dex.BackendADBLoopback,
				IsGenuineDeX: true,
				Label:        "Samsung Native DeX (ADB Loopback)",
			},
			Route: dex.SelectRoute(
				adb.DeviceProfile{Manufacturer: "samsung", OneUIVersion: "90000"},
				dex.ProbeReport{HasSemBuilder: true, HasConnectWithConfig: true},
				adb.TransportUSB,
				dex.RouteAuto,
			),
			Apps: []adb.AppEntry{
				{Package: "com.android.settings", Label: "Settings", System: true, Resizeable: true},
				{Package: "com.android.calculator2", Label: "Calculator", System: false, Resizeable: true},
			},
			Probed: true,
		},
		{
			HardwareHash: "fedcba9876543210",
			Target: adb.Device{
				Serial:     "emulator-5554",
				MaskedID:   "emu****554",
				DeviceHash: "fedcba9876543210",
				State:      "device",
				Model:      "Pixel_9a_API_36",
				Transport:  adb.TransportEmulator,
			},
			Transports: []adb.Device{
				{
					Serial:     "emulator-5554",
					MaskedID:   "emu****554",
					DeviceHash: "fedcba9876543210",
					State:      "device",
					Model:      "Pixel_9a_API_36",
					Transport:  adb.TransportEmulator,
				},
			},
			Profile: adb.DeviceProfile{
				HardwareHash:   "fedcba9876543210",
				Manufacturer:   "Google",
				Model:          "sdk_gphone64_arm64",
				Emulator:       true,
				AndroidRelease: "16",
				SDKInt:         36,
			},
			TruthDeX: dex.TruthVerdict{
				Backend:      dex.BackendVirtualFallback,
				IsGenuineDeX: false,
				Label:        "Virtual Desktop Fallback (Non-Samsung)",
			},
			Route: dex.SelectRoute(
				adb.DeviceProfile{Manufacturer: "Google"},
				dex.ProbeReport{},
				adb.TransportEmulator,
				dex.RouteAuto,
			),
			Apps: []adb.AppEntry{
				{Package: "com.android.settings", Label: "Settings", System: true, Resizeable: true},
				{Package: "com.google.android.deskclock", Label: "Clock", System: true, Resizeable: false},
			},
			Probed: true,
		},
	}
	return a
}

func TestEncoderHeadroom(t *testing.T) {
	used, limit, atLimit, nearLimit := EncoderHeadroom(adb.DeviceProfile{AVCEncoderMax: 4}, 3)
	if used != 3 || limit != 4 || atLimit || !nearLimit {
		t.Fatalf("unexpected near-limit headroom: used=%d limit=%d at=%v near=%v", used, limit, atLimit, nearLimit)
	}
	used, limit, atLimit, nearLimit = EncoderHeadroom(adb.DeviceProfile{}, 4)
	if used != 4 || limit != 4 || !atLimit || nearLimit {
		t.Fatalf("unexpected default at-limit headroom: used=%d limit=%d at=%v near=%v", used, limit, atLimit, nearLimit)
	}
}

// TestViewsRender builds every view — Home, each Settings page, search, the + picker, one pane
// and a split — in both languages, both appearances, at the default size, the minimum size (the
// rail) and a narrow window. With SCREENSHOT_DIR set it writes each frame there as a PNG.
func TestViewsRender(t *testing.T) {
	views := []string{
		"home", "home-adb-dl", "devices", "first", "files", "alerts", "clips", "search", "picker", "pane", "split",
		"wizard-usb", "wizard-wifi", "wizard-mesh", "activate-wifi", "activate-cell", "pair-adb",
	}
	for _, p := range []string{setGeneral, setPhones, setCamera, setNetwork, setVM, setSecurity, setAbout} {
		views = append(views, "settings-"+p)
	}
	sizes := []struct {
		name string
		w, h int
	}{
		{"desktop", mainDefW, mainDefH},
		{"rail", mainMinW, mainMinH},
		{"narrow", 600, 800},
	}
	dir := os.Getenv("SCREENSHOT_DIR")
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, sz := range sizes {
			for _, dark := range []bool{false, true} {
				for _, v := range views {
					a := testApp(t)
					dockTestSessions(a)
					a.split = nil
					switch {
					case v == "devices":
						a.page = pagePhones
					case v == "first":
						a.devices = nil
						a.remembered = nil
						a.compConnected = false
					case v == pageFiles || v == pageAlerts || v == pageClips:
						a.page = v
						a.sharing = map[string]sharingState{a.compHash: {SyncNotices: true, History: []string{"Sample"}, Notices: []companion.NotificationEvent{{ID: "fixture", Title: "Sample", CanReply: true}}, Files: []companion.InboxEntry{{Name: "example.txt", Size: 1600}}, Paths: []string{"example.txt"}}}
					case v == "home-adb-dl":
						a.page = pagePhones
						a.adbInstalling = true
						a.adbInstallPct = 42
					case v == "wizard-usb":
						a.addWizard = addWizardState{Open: true, Tab: 0}
					case v == "wizard-wifi":
						a.addWizard = addWizardState{Open: true, Tab: 1, WifiPairCode: "123456"}
						a.mdnsServices = append(a.mdnsServices, adb.MDNSService{
							Instance:    "adb-TEST-pair",
							ServiceType: "_adb-tls-pairing._tcp",
							Addr:        "192.168.1.40:37111",
							MaskedAddr:  "192.*.*.*:37111",
							CanPair:     true,
						})
					case v == "wizard-mesh":
						a.addWizard = addWizardState{Open: true, Tab: 2}
					case v == "activate-wifi":
						a.peerStatus["0123456789abcdef"] = companion.DeviceStatus{NetworkType: "wifi", WirelessDebugOn: true, WirelessADBPairPort: 41234}
						a.activate = activateState{Open: true, Hash: "0123456789abcdef", PairCode: "123456"} //gitleaks:allow
					case v == "activate-cell":
						a.peerStatus["0123456789abcdef"] = companion.DeviceStatus{NetworkType: "cellular", WirelessDebugOn: false}
						a.activate = activateState{Open: true, Hash: "0123456789abcdef"} //gitleaks:allow
					case v == "pair-adb":
						a.peerStatus["0123456789abcdef"] = companion.DeviceStatus{NetworkType: "wifi", WirelessDebugOn: true, WirelessADBPairPort: 41234}
						a.activate = activateState{Open: true, Hash: "0123456789abcdef", PairADBOnly: true, PairCode: "123456"} //gitleaks:allow
					case v == "search":
						a.searchOpen, a.searchQuery = true, "set"
					case v == "picker":
						a.picker.Open = true
					case v == "pane":
						a.page = panePrefix + "s1"
					case v == "split":
						a.split = &paneSplit{A: "s1", B: "s2", Percent: 50}
						a.page = pageSplit
					case strings.HasPrefix(v, "settings-"):
						a.settingsOpen, a.settingsPage = true, strings.TrimPrefix(v, "settings-")
						a.netForm = &netForm{ID: "net-office", NetworkName: "office", Servers: "tcp://relay.example.com:11010"}
					default:
						a.renaming, a.renameText = "0123456789abcdef", "My Fold"
						a.connect = connectFlow{Input: "100.64.0.12", Phase: connectNoAnswer, Host: "100.64.0.12"}
					}
					tt := ui.NewTester(a.view, float32(sz.w), float32(sz.h))
					tt.SetDark(dark)
					tt.Frame()
					tt.Frame()
					if reads := tt.Untracked(); len(reads) > 0 {
						t.Errorf("%s/%s untracked %v", sz.name, v, reads)
					}
					if effects := tt.StaticEffects(); len(effects) > 0 {
						t.Errorf("%s/%s static %v", sz.name, v, effects)
					}
					img := tt.Image()
					if img.Bounds().Dx() != sz.w || img.Bounds().Dy() != sz.h {
						t.Fatalf("unexpected frame bounds for %s/%s/%s: %v", lang, sz.name, v, img.Bounds())
					}
					if dir != "" {
						mode := "light"
						if dark {
							mode = "dark"
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s_%s_%s_%s.png", lang, sz.name, mode, v)))
						if err != nil {
							t.Fatal(err)
						}
						_ = png.Encode(f, img)
						f.Close()
					}
					tt.Close()
				}
			}
		}
	}
}

func TestSessionWindowRenderAndInputMapping(t *testing.T) {
	box := ui.Rect{W: 1000, H: 600}
	// 16:9 (1920x1080) fills 1000x562.5 vertically centered -> oy = 18.75.
	ox, oy, w, h := FitBox(box, 1920, 1080)
	if math.Abs(float64(ox)) > 0.01 || math.Abs(float64(oy)-18.75) > 0.01 || math.Abs(float64(w)-1000) > 0.01 || math.Abs(float64(h)-562.5) > 0.01 {
		t.Fatalf("unexpected FitBox: ox=%v oy=%v w=%v h=%v", ox, oy, w, h)
	}

	// Click in top letterbox bar must report inside=false; center must map accurately.
	if _, _, inside := MapPointerToVideo(500, 5, box, 1920, 1080); inside {
		t.Fatal("expected top letterbox bar click to report inside=false")
	}
	vx, vy, inside := MapPointerToVideo(500, 300, box, 1920, 1080)
	if !inside || vx < 950 || vx > 970 || vy < 530 || vy > 550 {
		t.Fatalf("unexpected center MapPointerToVideo: (%d,%d) inside=%v", vx, vy, inside)
	}

	var tr InputTracker
	if btn := MapMyGoButton(1); btn != scrcpy.ButtonSecondary {
		t.Fatalf("right click button = %d, want %d", btn, scrcpy.ButtonSecondary)
	}
	down := tr.Translate(ui.InputEvent{Kind: ui.InputPointerDown, Button: 1, X: 500, Y: 300}, box, 1920, 1080)
	if down.Kind != ActionTouch || down.TouchAction != scrcpy.ActionDown || down.Button != scrcpy.ButtonSecondary {
		t.Fatalf("unexpected right-click translate: %+v", down)
	}
	_ = tr.Translate(ui.InputEvent{Kind: ui.InputPointerUp, Button: 1, X: 500, Y: 300}, box, 1920, 1080)

	// Space uses InjectKeycode once and suppresses duplicate InputText(" "); CJK uses InjectText.
	sp := tr.Translate(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace}, box, 1920, 1080)
	if sp.Kind != ActionKey || sp.Keycode != scrcpy.KeycodeSpace {
		t.Fatalf("expected Space keycode action, got %+v", sp)
	}
	if dup := tr.Translate(ui.InputEvent{Kind: ui.InputText, Text: " "}, box, 1920, 1080); dup.Kind != ActionNone {
		t.Fatalf("expected suppressed duplicate space text, got %+v", dup)
	}
	ime := tr.Translate(ui.InputEvent{Kind: ui.InputText, Text: "中文"}, box, 1920, 1080)
	if ime.Kind != ActionText || ime.Text != "中文" {
		t.Fatalf("expected CJK IME text action, got %+v", ime)
	}
	// Plain 'a' keydown defers to InputText; Ctrl+C keydown sends KeyEvent.
	if plainA := tr.Translate(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyA}, box, 1920, 1080); plainA.Kind != ActionNone {
		t.Fatalf("expected plain KeyA keydown to defer to InputText, got %+v", plainA)
	}
	ctrlC := tr.Translate(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, Mods: ui.Ctrl}, box, 1920, 1080)
	if ctrlC.Kind != ActionKey || ctrlC.MetaState&scrcpy.MetaCtrlOn == 0 {
		t.Fatalf("expected Ctrl+C key event, got %+v", ctrlC)
	}
	esc := tr.Translate(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape, Mods: ui.Ctrl | ui.Alt}, box, 1920, 1080)
	if esc.Kind != ActionReleaseFocus || !esc.ReleaseFocus {
		t.Fatalf("expected Ctrl+Alt+Esc focus release, got %+v", esc)
	}

	// Render SessionWindow UI across en / zh-Hans and light / dark with an uploaded NV12 frame.
	sw := newSessionWindow(testApp(t), SessionSpec{
		ID:           "sess-test",
		Title:        "Galaxy Fold · Samsung DeX (TLS Wi-Fi)",
		Mode:         SessionModeDeX,
		Transport:    "TLS Wi-Fi",
		BackendLabel: "Samsung Native DeX (ADB Loopback)",
		TargetSpec:   "1920×1080 @ 60 fps",
		IsDeX:        true,
		AllowResize:  true,
		ScreenOffCap: true,
	})
	const vw, vh = 64, 48
	yuv := make([]byte, vw*vh*3/2)
	sw.PushNV12(core.NV12Frame{
		Width:    vw,
		Height:   vh,
		Y:        yuv[:vw*vh],
		UV:       yuv[vw*vh:],
		YStride:  vw,
		UVStride: vw,
		Hardware: true,
		DecodeUs: 2400,
	}, 59.8, 2400)

	sw.scrcpySess = &scrcpy.Session{}
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(sw.view, float32(960), float32(640))
			tt.SetDark(dark)
			tt.Frame()
			img := tt.Image()
			if img.Bounds().Dx() != 960 || img.Bounds().Dy() != 640 {
				t.Fatalf("unexpected SessionWindow bounds: %v", img.Bounds())
			}
			for _, label := range []string{L.ActionBack(), L.ActionHome(), L.ActionRecents()} {
				if _, found := tt.Find(label); !found {
					t.Fatalf("mirror/DeX SessionWindow (%s/dark=%v) missing %q", lang, dark, label)
				}
			}
		}
	}

	// Render chromeless Independent App Window with a decoded PNG app icon.
	iconImg := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			iconImg.Set(x, y, color.RGBA{R: 29, G: 111, B: 79, A: 255})
		}
	}
	var iconBuf bytes.Buffer
	if err := png.Encode(&iconBuf, iconImg); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	iconPath := filepath.Join(t.TempDir(), "calc.png")
	if err := os.WriteFile(iconPath, iconBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile icon: %v", err)
	}
	iconRaw, _ := os.ReadFile(iconPath)
	appIconBmp, err := ui.DecodeBitmap(iconRaw)
	if err != nil {
		t.Fatalf("ui.DecodeBitmap: %v", err)
	}
	appWin := newSessionWindow(testApp(t), SessionSpec{
		ID:           "app-test",
		Title:        "Calculator",
		Mode:         SessionModeApp,
		Transport:    "Emulator",
		BackendLabel: "Calculator",
		TargetSpec:   "540×960 flex · 60 fps",
		AllowResize:  true,
		ScreenOffCap: true,
		AppIcon:      appIconBmp,
		AppPackage:   "com.android.calculator2",
	})
	appWin.scrcpySess = &scrcpy.Session{}
	appWin.PushNV12(core.NV12Frame{
		Width:    vw,
		Height:   vh,
		Y:        yuv[:vw*vh],
		UV:       yuv[vw*vh:],
		YStride:  vw,
		UVStride: vw,
		Hardware: true,
		DecodeUs: 1900,
	}, 60.0, 1900)
	// App window exposes Bounded Back only (never Home/Recents) at both portrait and desktop widths.
	appWin.pressKey("home")
	appWin.pressKey("recents")
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			for _, sz := range [][2]int{{appWinPortraitW, appWinPortraitH}, {960, 640}} {
				tt := ui.NewTester(appWin.view, float32(sz[0]), float32(sz[1]))
				tt.SetDark(dark)
				tt.Frame()
				if tt.Image().Bounds().Dx() != sz[0] {
					t.Fatalf("unexpected appWin bounds: %v", tt.Image().Bounds())
				}
				if _, hasBack := tt.Find(L.ActionBack()); !hasBack {
					t.Fatalf("appWin (%s/dark=%v/%dx%d) missing Back button", lang, dark, sz[0], sz[1])
				}
				if _, hasHome := tt.Find(L.ActionHome()); hasHome {
					t.Fatalf("appWin (%s/dark=%v/%dx%d) must not show Home button", lang, dark, sz[0], sz[1])
				}
				if _, hasRecents := tt.Find(L.ActionRecents()); hasRecents {
					t.Fatalf("appWin (%s/dark=%v/%dx%d) must not show Recents button", lang, dark, sz[0], sz[1])
				}
			}
		}
	}
}

func TestSingleSidebarPlusAndAppMonogramAvatar(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	a := testApp(t)
	// Switch main window away from Home (so Home's hero button is absent) and inspect sidebar.
	a.sessions["app1"] = newSessionWindow(a, SessionSpec{
		ID:         "app1",
		DeviceKey:  "0123456789abcdef", // Samsung Fold8 ([S] / Samsung avatar)
		Mode:       SessionModeApp,
		Title:      "Telegram",
		AppPackage: "org.telegram.messenger",
		AppIcon:    nil, // Explicitly omit app icon to verify fallback never uses phone avatar
	})
	a.sessions["app1"].docked = true
	a.sessions["app1"].scrcpySess = &scrcpy.Session{}
	a.page = panePrefix + "app1"

	tt := ui.NewTester(a.view, float32(mainDefW), float32(mainDefH))
	tt.Frame()
	if _, dupAdd := tt.Find(L.NavAddPhone()); dupAdd {
		t.Fatal("sidebar must not render a duplicate NavAddPhone row")
	}
	if _, hasPlus := tt.Find(L.PickerOpen()); !hasPlus {
		t.Fatal("sidebar missing primary '+' picker button")
	}
	if !tt.HasText("T") {
		t.Fatal("expected iconless SessionModeApp to render app initial 'T' rather than phone avatar")
	}
}

// dockTestSessions opens two docked sessions, s1 and s2, split side by side for pageSplit.
func dockTestSessions(a *App) {
	for _, id := range []string{"s1", "s2"} {
		sw := newSessionWindow(a, SessionSpec{ID: id, DeviceKey: "0123456789abcdef", Mode: SessionModeMirror, Title: "Pixel " + id, Transport: "USB", BackendLabel: "Phone mirror"})
		sw.docked = true
		sw.negotiatedW, sw.negotiatedH, sw.measuredFPS = 1080, 2400, 59.8
		a.sessions[id] = sw
	}
	a.split = &paneSplit{A: "s1", B: "s2", Percent: 50}
}

// TestPaneDocking checks that docking, splitting, popping out and closing keep the main window
// on a page that exists.
func TestPaneDocking(t *testing.T) {
	a := testApp(t)
	dockTestSessions(a)
	a.split = nil
	a.dockLocked("s1", false)
	if a.page != panePrefix+"s1" {
		t.Fatalf("dock s1: page = %q", a.page)
	}
	a.dockLocked("s2", true)
	if a.page != pageSplit || a.split == nil || a.split.A != "s1" || a.split.B != "s2" {
		t.Fatalf("dock s2 beside s1: page = %q split = %+v", a.page, a.split)
	}
	a.undockSession("s1") // s1 pops out
	if a.page != panePrefix+"s2" || a.split != nil {
		t.Fatalf("pop out s1: page = %q split = %+v", a.page, a.split)
	}
	a.removeSession("s2")
	if a.page != pageHome {
		t.Fatalf("close s2: page = %q", a.page)
	}
}

// TestRememberedDevices checks that online phones are remembered, survive a restart, are listed
// while offline, and that Forget can be undone.
func TestRememberedDevices(t *testing.T) {
	dir := t.TempDir()
	a := New("test", dir)
	fold := DiscoveredDevice{
		HardwareHash: "hw-fold", Probed: true,
		Target:     adb.Device{Serial: "R5", State: "device", Transport: adb.TransportUSB},
		Transports: []adb.Device{{Serial: "R5", State: "device", Transport: adb.TransportUSB}, {Serial: "192.0.2.4:37099", State: "device", Transport: adb.TransportTLSWiFi}},
		Profile:    adb.DeviceProfile{Model: "Galaxy Z Fold 8"},
	}
	a.rememberDevices([]DiscoveredDevice{fold}, time.Now())

	b := New("test", dir)
	r, ok := b.RememberedFor("hw-fold")
	if !ok || r.Name != "Galaxy Z Fold 8" || r.Endpoint != "192.0.2.4:37099" || !r.AutoReconnect {
		t.Fatalf("remembered after restart = %+v, %v", r, ok)
	}
	if off := b.offlineRemembered(nil); len(off) != 1 {
		t.Fatalf("offline list = %+v", off)
	}
	if off := b.offlineRemembered([]DiscoveredDevice{fold}); len(off) != 0 {
		t.Fatalf("an online phone must not be listed offline: %+v", off)
	}
	gone, ok := b.ForgetDevice("hw-fold")
	if _, still := b.RememberedFor("hw-fold"); !ok || still {
		t.Fatal("Forget must remove the phone")
	}
	b.RestoreDevice(gone)
	if _, back := New("test", dir).RememberedFor("hw-fold"); !back {
		t.Fatal("Undo must restore and save the phone")
	}
}

// TestOthersInNetworksShowsOnlyAndroFusePhones checks the Home list of network phones: the
// remembered Fold (renamed since) and the computer are left out, and so is the public relay
// server, which is no AndroFuse device.
func TestOthersInNetworksShowsOnlyAndroFusePhones(t *testing.T) {
	a := testApp(t)
	others := a.othersInNetworks()
	if len(others) != 1 || others[0].Name != "Pixel 8 Pro" || others[0].IPv4 != "10.126.126.13" {
		t.Fatalf("othersInNetworks = %+v", others)
	}
	if got := a.meshPeerName("AndroFuse-phone-0a1b2c3d Galaxy Z Fold8"); got != "My Fold" {
		t.Fatalf("meshPeerName(remembered) = %q", got)
	}
	if got := a.meshPeerName("AndroFuse-pc-1234abcd STUDIO"); got != "STUDIO" {
		t.Fatalf("meshPeerName(pc) = %q", got)
	}
	if h := a.meshHostname(); !strings.HasPrefix(h, "AF-c-") || h != a.meshHostname() {
		t.Fatalf("meshHostname = %q, not kept", h)
	}
}

// TestCameraSessionLetsGoBeforeSwitching checks what switching cameras waits on: Close signals
// closed once the session let go of everything, and the header names the camera, not "front".
func TestCameraSessionLetsGoBeforeSwitching(t *testing.T) {
	a := testApp(t)
	sw := newSessionWindow(a, SessionSpec{ID: "cam1", DeviceKey: "0123456789abcdef", Mode: SessionModeCamera, CameraFacing: "front"})
	a.sessions["cam1"] = sw
	sw.Close()
	select {
	case <-sw.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close never signalled closed")
	}
	if cameraWord("front") == cameraWord("back") || cameraWord("front") == "front" {
		t.Fatal("cameraWord does not name the cameras")
	}
}

func TestWirelessADBPolicyAndDeviceAppsCache(t *testing.T) {
	dir := t.TempDir()
	b := New("test", dir)
	b.remembered = []RememberedDevice{
		{HardwareHash: "hw-plain", Name: "Plain"},
		{HardwareHash: "hw-enh", Name: "Enhanced", Companion: &CompanionBinding{Fingerprint: "fake-fp"}},
	}
	// A paired phone keeps its fast local path until the user opts into a verified replacement.
	if !b.mayUseWirelessADB("hw-plain") || !b.mayUseWirelessADB("hw-unknown") {
		t.Fatal("phones without Enhanced mode must keep Wireless debugging")
	}
	if !b.mayUseWirelessADB("hw-enh") || b.canRetireWireless("hw-enh") {
		t.Fatal("pairing changed wireless policy")
	}
	b.prefs.SecureWiFi = true
	if !b.mayUseWirelessADB("hw-enh") {
		t.Fatal("unverified replacement suppressed ADB")
	}
	b.independent = map[string]time.Time{"hw-enh": time.Now()}
	if b.mayUseWirelessADB("hw-enh") || !b.mayUseWirelessADB("hw-plain") {
		t.Fatal("security preference leaked across phones")
	}
	b.independent["hw-enh"] = time.Now().Add(-time.Minute)
	if !b.mayUseWirelessADB("hw-enh") {
		t.Fatal("stale link suppressed ADB")
	}
	apps := []adb.AppEntry{
		{Package: "com.whatsapp", Label: "WhatsApp", Resizeable: true},
		{Package: "com.android.settings", Label: "Settings", System: true, Resizeable: true},
	}
	b.saveDeviceApps("hw-cached", apps)
	c := New("test", dir)
	got := c.appsForDevice("hw-cached")
	if len(got) != 2 || got[0].Package != "com.whatsapp" {
		t.Fatalf("cached apps after reload = %+v", got)
	}
}

func TestOfflineAppsPickerAndStatusStripRender(t *testing.T) {
	a := testApp(t)
	a.devices = nil // force offlineCard with paired Companion + cached apps
	a.saveDeviceApps("0123456789abcdef", []adb.AppEntry{
		{Package: "com.android.settings", Label: "Settings", Resizeable: true},
		{Package: "com.android.calculator2", Label: "Calculator", Resizeable: true},
	})
	a.picker = pickerState{Open: true, Kind: openAsApp, Device: "0123456789abcdef"}

	sw := newSessionWindow(a, SessionSpec{
		ID:           "dapp-test",
		DeviceKey:    "0123456789abcdef",
		Title:        "Calculator",
		Mode:         SessionModeApp,
		Transport:    "Companion",
		BackendLabel: "Calculator",
		AllowResize:  true,
		AppPackage:   "com.android.calculator2",
	})
	sw.reconnecting = true
	sw.reconnectMsg = L.SessionReconnecting()

	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			ttHome := ui.NewTester(a.view, float32(mainDefW), float32(mainDefH))
			ttHome.SetDark(dark)
			ttHome.Frame()
			if ttHome.Image().Bounds().Dx() != mainDefW {
				t.Fatalf("unexpected offline apps view bounds: %v", ttHome.Image().Bounds())
			}
			ttSess := ui.NewTester(sw.view, float32(appWinPortraitW), float32(appWinPortraitH))
			ttSess.SetDark(dark)
			ttSess.Frame()
			if ttSess.Image().Bounds().Dx() != appWinPortraitW {
				t.Fatalf("unexpected statusStrip session bounds: %v", ttSess.Image().Bounds())
			}
		}
	}
}

func TestWirelessEndpointAndPortScanCooldown(t *testing.T) {
	dir := t.TempDir()
	a := New("test", dir)
	a.remembered = []RememberedDevice{
		{HardwareHash: "hw-fold8", Name: "Fold8", Endpoint: "192.0.2.10:38101", AutoReconnect: true},
	}
	a.saveDevicesLocked()

	a.noteWirelessEndpoint("hw-fold8", "192.0.2.10:38102")
	reloaded := New("test", dir)
	r, ok := reloaded.RememberedFor("hw-fold8")
	if !ok || r.Endpoint != "192.0.2.10:38102" {
		t.Fatalf("persisted endpoint = %q, want 192.0.2.10:38102", r.Endpoint)
	}
	// Loopback tunnel endpoints must never overwrite the phone's Wi-Fi endpoint.
	reloaded.noteWirelessEndpoint("hw-fold8", "127.0.0.1:50001")
	if r2, _ := reloaded.RememberedFor("hw-fold8"); r2.Endpoint != "192.0.2.10:38102" {
		t.Fatalf("loopback endpoint overwrote Wi-Fi endpoint: %q", r2.Endpoint)
	}

	if !reloaded.portScanDue("hw-fold8") {
		t.Fatal("first portScanDue should allow scan")
	}
	if reloaded.portScanDue("hw-fold8") {
		t.Fatal("immediate second portScanDue must respect cooldown")
	}
}

func TestPhoneNeedsActionAndOfflineAppsLoadingRender(t *testing.T) {
	nAPK, nDaemon := phoneNeedsAction(companion.DeviceStatus{AppBuildHash: "old", DaemonReady: false}, "new")
	if !nAPK || !nDaemon {
		t.Fatalf("outdated APK + stopped daemon = (%v, %v), want (true, true)", nAPK, nDaemon)
	}
	nAPK, nDaemon = phoneNeedsAction(companion.DeviceStatus{AppBuildHash: "new", DaemonReady: true, DaemonProto: companion.DaemonProtoWindows}, "new")
	if nAPK || !nDaemon {
		t.Fatalf("proto 4 daemon without isolated app audio = (%v, %v), want (false, true)", nAPK, nDaemon)
	}
	nAPK, nDaemon = phoneNeedsAction(companion.DeviceStatus{AppBuildHash: "new", DaemonReady: true, DaemonProto: companion.DaemonProtoAppAudio}, "new")
	if nAPK || nDaemon {
		t.Fatalf("current phone = (%v, %v), want (false, false)", nAPK, nDaemon)
	}

	// Render offlineCard when DaemonReady && DaemonTrustedDisplay is true even before apps cache exists,
	// plus the appPickerLoading state.
	a := testApp(t)
	a.devices = nil
	a.peerStatus["0123456789abcdef"] = companion.DeviceStatus{
		BatteryPct:           92,
		NetworkType:          "wifi",
		DaemonReady:          true,
		DaemonTrustedDisplay: true,
	}
	a.picker = pickerState{Open: true, Kind: openAsApp, Device: "0123456789abcdef"}
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(a.view, float32(mainDefW), float32(mainDefH))
			tt.SetDark(dark)
			tt.Frame()
			if tt.Image().Bounds().Dx() != mainDefW {
				t.Fatalf("unexpected frame bounds: %v", tt.Image().Bounds())
			}
		}
	}
}

func TestDirectLANRoutesAndAdaptiveStreamProfile(t *testing.T) {
	a := testApp(t)
	hash := "hw-route-test"
	a.remembered = []RememberedDevice{
		{
			HardwareHash: hash,
			Name:         "Fold8",
			Endpoint:     "192.0.2.11:38102",
			Companion: &CompanionBinding{
				Port:     38200,
				MeshHost: "AF-p-01234567 Fold8",
			},
		},
	}
	a.peerStatus[hash] = companion.DeviceStatus{WifiIPv4: "192.0.2.10"}
	a.rt.meshCfgs = map[string]mesh.Config{
		"net1": {
			PortForwards: []mesh.PortForward{
				{LocalPort: 51234, RemoteHost: "10.126.126.2", RemotePort: 38200},
			},
		},
	}
	a.netViews = map[string]netView{
		"net1": {
			Info: mesh.Info{
				Peers: []mesh.Peer{
					{Hostname: "AF-p-01234567 Fold8", Direct: false, Latency: 95},
				},
			},
		},
	}
	a.diag.SelfCheck.HEVCHWDecoder = true

	routes, err := a.companionRoutes(context.Background(), hash, *a.remembered[0].Companion)
	if err != nil {
		t.Fatalf("companionRoutes returned error: %v", err)
	}
	if len(routes) < 2 || !routes[0].directLAN || routes[0].addr != "192.0.2.10:38200" {
		t.Fatalf("expected WifiIPv4 direct LAN route first, got %+v", routes)
	}
	if a.isMeshRoute(routes[0].addr) || !a.isMeshRoute("127.0.0.1:51234") {
		t.Fatalf("isMeshRoute misclassified directLAN=%v mesh=%v", a.isMeshRoute(routes[0].addr), a.isMeshRoute("127.0.0.1:51234"))
	}

	// Direct LAN / ADB stays full-speed regardless of relayed mesh peer state.
	br, fps, sz, codec, _, relayed := a.companionStreamProfile("AF-p-01234567 Fold8", "192.0.2.10:38200", false)
	if relayed || br != 6_000_000 || fps != 60 || sz != 0 || codec != "h264" {
		t.Fatalf("direct LAN mirror profile = (%d, %d, %d, %s, relayed=%v)", br, fps, sz, codec, relayed)
	}

	// Relayed 5G mesh path tightens bitrate/resolution and enables H.265.
	br, fps, sz, codec, _, relayed = a.companionStreamProfile("AF-p-01234567 Fold8", "127.0.0.1:51234", false)
	if !relayed || br != 1_000_000 || fps != 30 || sz != 960 || codec != "h265" {
		t.Fatalf("relayed 5G mirror profile = (%d, %d, %d, %s, relayed=%v)", br, fps, sz, codec, relayed)
	}
	brD, fpsD, _, codecD, _, relayedD := a.companionStreamProfile("AF-p-01234567 Fold8", "127.0.0.1:51234", true)
	if !relayedD || brD != 1_500_000 || fpsD != 30 || codecD != "h265" {
		t.Fatalf("relayed 5G desktop profile = (%d, %d, %s, relayed=%v)", brD, fpsD, codecD, relayedD)
	}

	// WAN P2P mesh path uses balanced 2.5/2.0 Mbps @ 30 fps.
	a.netViews["net1"].Info.Peers[0].Direct = true
	a.netViews["net1"].Info.Peers[0].Latency = 55
	brP, fpsP, szP, codecP, _, relayedP := a.companionStreamProfile("AF-p-01234567 Fold8", "127.0.0.1:51234", false)
	if relayedP || brP != 2_000_000 || fpsP != 30 || szP != 1080 || codecP != "h265" {
		t.Fatalf("WAN P2P mirror profile = (%d, %d, %d, %s, relayed=%v)", brP, fpsP, szP, codecP, relayedP)
	}
}

func TestUpdateBlocksADBAndCancelsWork(t *testing.T) {
	a := testApp(t)
	ctx, cancel := a.adbWorkContext(time.Minute)
	defer cancel()

	a.rt.updating.Store(true) // as stopBundledADBForUpdate does

	if _, _, err := a.ensureADBAndLeases(); !errors.Is(err, errUpdateInProgress) {
		t.Fatalf("expected errUpdateInProgress during update, got %v", err)
	}

	a.cancelADBWork()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("expected cancelADBWork to cancel active adbWorkContext")
	}
}

// TestLandscapeAutoFitAndRemoteResize verifies standalone window orientation fitting, aspect-preserving
// remote resize bounds, stale resize cancellation on app rotation, and trailing-frame protection.
func TestLandscapeAutoFitAndRemoteResize(t *testing.T) {
	// shouldAutoFitWindow: non-client updates on Mirror/App/Camera fit; client resizes & DeX do not.
	if shouldAutoFitWindow(SessionModeApp, true, 688, 1216, 1216, 688, true) {
		t.Fatal("client-initiated resize must not trigger auto window fit")
	}
	if !shouldAutoFitWindow(SessionModeApp, true, 688, 1216, 1216, 688, false) {
		t.Fatal("app landscape rotation must trigger auto window fit")
	}
	if shouldAutoFitWindow(SessionModeApp, false, 0, 0, 624, 1088, false) {
		t.Fatal("initial portrait app stream must keep default/restored portrait window size")
	}
	if !shouldAutoFitWindow(SessionModeApp, false, 0, 0, 1088, 624, false) {
		t.Fatal("initial landscape app stream must auto-fit landscape")
	}
	if !shouldAutoFitWindow(SessionModeMirror, true, 1080, 2340, 2340, 1080, false) {
		t.Fatal("mirror landscape rotation must trigger auto window fit")
	}
	if shouldAutoFitWindow(SessionModeDeX, true, 1920, 1080, 1280, 720, false) ||
		shouldAutoFitWindow(SessionModeDeXFallback, true, 1600, 900, 1280, 720, false) {
		t.Fatal("desktop modes must remain user-sized")
	}

	// Portrait -> Landscape -> Portrait round trip eliminates top/bottom letterboxing without drift.
	chromeH := int(paneHeaderH) + 1
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	stageH := 840 - chromeH
	stageW := int(math.Round(float64(stageH) * 688.0 / 1216.0))
	outer := mygo.Rectangle{X: 500, Y: 100, Width: stageW + 16, Height: 856}
	content := mygo.Rectangle{X: 508, Y: 108, Width: stageW, Height: 840}
	stage := ui.Rect{W: float32(stageW), H: float32(stageH)}

	landCB, landStage := fitWindowContentBounds(outer, content, stage, work, 688, 1216, 1216, 688, appMinResizePx, appMinResizePx)
	if landCB.Width <= landCB.Height || landStage.W <= landStage.H {
		t.Fatalf("expected landscape bounds after rotation, got cb=%+v stage=%+v", landCB, landStage)
	}
	gotRatio := float64(landStage.W) / float64(landStage.H)
	wantRatio := 1216.0 / 688.0
	if math.Abs(gotRatio-wantRatio) > 0.02 {
		t.Fatalf("landscape stage aspect ratio = %.4f, want %.4f (cb=%+v stage=%+v)", gotRatio, wantRatio, landCB, landStage)
	}
	// Verify centered on previous window center.
	if absDiff((landCB.X+landCB.Width/2)-(content.X+content.Width/2), 0) > 2 ||
		absDiff((landCB.Y+landCB.Height/2)-(content.Y+content.Height/2), 0) > 2 {
		t.Fatalf("landscape window not centered: old=%+v new=%+v", content, landCB)
	}

	landOuter := mygo.Rectangle{X: landCB.X - 8, Y: landCB.Y - 8, Width: landCB.Width + 16, Height: landCB.Height + 16}
	portCB, portStage := fitWindowContentBounds(landOuter, landCB, landStage, work, 1216, 688, 688, 1216, appMinResizePx, appMinResizePx)
	if absDiff(portCB.Width, content.Width) > 4 || absDiff(portCB.Height, content.Height) > 4 {
		t.Fatalf("portrait round trip drifted: start=%+v end=%+v stage=%+v", content, portCB, portStage)
	}

	// Secondary monitor with negative coordinates keeps window completely inside work area.
	negWork := mygo.Rectangle{X: -1920, Y: -120, Width: 1920, Height: 1040}
	negOuter := mygo.Rectangle{X: -1910, Y: -100, Width: 476, Height: 856}
	negContent := mygo.Rectangle{X: -1902, Y: -92, Width: 460, Height: 840}
	negCB, _ := fitWindowContentBounds(negOuter, negContent, stage, negWork, 688, 1216, 1216, 688, appMinResizePx, appMinResizePx)
	if negCB.X-8 < negWork.X || negCB.Y-8 < negWork.Y || negCB.X+negCB.Width+8 > negWork.X+negWork.Width || negCB.Y+negCB.Height+8 > negWork.Y+negWork.Height {
		t.Fatalf("negative-monitor bounds escaped work area: cb=%+v work=%+v", negCB, negWork)
	}

	// popOutSize matches landscape video aspect ratio rather than hardcoding portrait or 1180x720.
	pw, ph := popOutSize(SessionModeApp, 1920, 1080)
	if pw <= ph || math.Abs(float64(pw)/float64(ph-chromeH)-16.0/9.0) > 0.03 {
		t.Fatalf("unexpected landscape app popOutSize: %dx%d", pw, ph)
	}
	mw, mh := popOutSize(SessionModeMirror, 2340, 1080)
	if mw <= mh || math.Abs(float64(mw)/float64(mh-chromeH)-2340.0/1080.0) > 0.03 {
		t.Fatalf("unexpected landscape mirror popOutSize: %dx%d", mw, mh)
	}

	// fitRemoteSize uses orientation-aware caps and preserves aspect ratio cleanly.
	rw, rh := fitRemoteSize(460, 807, 1.5, appMinResizePx, appMinResizePx, 0)
	if rw >= rh || rw%2 != 0 || rh%2 != 0 {
		t.Fatalf("portrait fitRemoteSize invalid: %dx%d", rw, rh)
	}
	lw, lh := fitRemoteSize(807, 460, 1.5, appMinResizePx, appMinResizePx, 0)
	if lw <= lh || lw%2 != 0 || lh%2 != 0 || lw > 2560 || lh > 1600 {
		t.Fatalf("landscape fitRemoteSize invalid: %dx%d", lw, lh)
	}
	capW, capH := fitRemoteSize(1200, 675, 1.5, appMinResizePx, appMinResizePx, 1080)
	if max(capW, capH) > 1080 || math.Abs(float64(capW)/float64(capH)-16.0/9.0) > 0.03 {
		t.Fatalf("capped fitRemoteSize distorted ratio: %dx%d", capW, capH)
	}

	// onRemoteSession cancels pending portrait resizeTimer and ignores trailing old-orientation frames.
	sw := newSessionWindow(testApp(t), SessionSpec{
		ID:          "app-rot",
		Mode:        SessionModeApp,
		AllowResize: true,
	})
	sess := &scrcpy.Session{}
	sw.scrcpySess = sess
	sw.negotiatedW, sw.negotiatedH, sw.hasVideoSize = 688, 1216, true
	fired := make(chan struct{}, 1)
	sw.resizeTimer = time.AfterFunc(200*time.Millisecond, func() { fired <- struct{}{} })

	sw.onRemoteSession(sess, 1216, 688, false)
	if sw.resizeTimer != nil {
		t.Fatal("onRemoteSession(!clientResized) did not cancel pending resizeTimer")
	}
	if sw.negotiatedW != 1216 || sw.negotiatedH != 688 || !sw.hasSessionSize {
		t.Fatalf("unexpected session state after rotation: %dx%d hasSession=%v", sw.negotiatedW, sw.negotiatedH, sw.hasSessionSize)
	}
	// Trailing portrait frame from MFT pipeline must not revert negotiatedW/H to portrait.
	trailing := core.NV12Frame{Width: 688, Height: 1216, YStride: 688, UVStride: 688, Y: make([]byte, 688*1216), UV: make([]byte, 688*608)}
	sw.decoded(sess, trailing, scrcpy.SessionStats{LastClientResized: false})
	if sw.negotiatedW != 1216 || sw.negotiatedH != 688 {
		t.Fatalf("trailing portrait frame overwrote landscape session dimensions: %dx%d", sw.negotiatedW, sw.negotiatedH)
	}
	// Auto-resize settle suppresses bounce-back resize scheduling in onStageBounds.
	sw.autoResizeStage = ui.Rect{W: 808, H: 463}
	sw.autoResizeUntil = time.Now().Add(time.Second)
	sw.autoResizePending = true
	sw.onStageBounds(ui.Rect{W: 808, H: 463})
	if sw.resizeTimer != nil {
		sw.resizeTimer.Stop()
		t.Fatal("auto-resize settle scheduled a bounce-back remote resize")
	}
	select {
	case <-fired:
		t.Fatal("canceled portrait resize timer still fired")
	default:
	}

	// App window header exposes the Rotate action in its tools menu so users can rotate letterboxed players too.
	i18n.SetLocaleFunc(func() string { return "en" })
	tt := ui.NewTester(sw.view, 460, 840)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(L.PaneMore()); err != nil {
		t.Fatalf("failed to open app window menu: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText(L.ActionRotate()) {
		t.Fatalf("expected Rotate action in Independent App Window menu, got texts=%v menu=%v", tt.Texts(), tt.Menu())
	}
}

// TestNoOpPollEqualityHelpers checks that idle background poll comparators ignore timestamp and
// sub-unit noise while still detecting every user-visible change.
func TestNoOpPollEqualityHelpers(t *testing.T) {
	nv1 := netView{
		Status: mesh.Status{Running: true},
		Info: mesh.Info{
			IPv4: "10.126.126.1",
			NAT:  "FullCone",
			Peers: []mesh.Peer{
				{Hostname: "AF-p-01234567 Fold", IPv4: "10.126.126.2", Direct: true, Latency: 12.2},
			},
		},
	}
	nv2 := nv1
	nv2.Info.Peers = []mesh.Peer{{Hostname: "AF-p-01234567 Fold", IPv4: "10.126.126.2", Direct: true, Latency: 12.4}}
	if !netViewVisibleEqual(nv1, nv2) {
		t.Fatal("sub-ms latency jitter should compare equal")
	}
	nv2.Info.Peers[0].Latency = 18.0
	if netViewVisibleEqual(nv1, nv2) {
		t.Fatal("rounded latency change must compare unequal")
	}
	nv2.Info.Peers[0].Latency = 12.2
	nv2.Info.Peers[0].Direct = false
	if netViewVisibleEqual(nv1, nv2) {
		t.Fatal("direct/relayed switch must compare unequal")
	}

	p1 := companion.Permissions{Notifications: true, Clipboard: true, FileTransfer: true, ScreenShare: true}
	p2 := p1
	cs1 := companion.DeviceStatus{Permissions: &p1, BatteryPct: 80, TempC: 33.2, NetworkType: "wifi", DaemonReady: true, Timestamp: 100}
	cs2 := companion.DeviceStatus{Permissions: &p2, BatteryPct: 80, TempC: 33.4, NetworkType: "wifi", DaemonReady: true, Timestamp: 200}
	if !companionStatusEqual(cs1, cs2) {
		t.Fatal("Timestamp and sub-degree TempC jitter should compare equal")
	}
	cs2.BatteryPct = 79
	if companionStatusEqual(cs1, cs2) {
		t.Fatal("battery change must compare unequal")
	}
	cs2.BatteryPct = 80
	p2.FileTransfer = false
	if companionStatusEqual(cs1, cs2) {
		t.Fatal("permission change must compare unequal")
	}

	vs1 := vm.Status{State: vm.StateStopped, AVDName: "Pixel", AvailableAVDs: []string{"Pixel"}}
	vs2 := vm.Status{State: vm.StateStopped, AVDName: "Pixel", AvailableAVDs: []string{"Pixel"}}
	if !vmStatusEqual(vs1, vs2) {
		t.Fatal("identical vm.Status must compare equal")
	}
	vs2.State = vm.StateRunning
	if vmStatusEqual(vs1, vs2) {
		t.Fatal("VM state change must compare unequal")
	}
}

// TestDaemonAppAudioRequiresProtoAppAudio verifies that Companion app windows request audio only
// when the phone's daemon supports per-app UID audio isolation (DaemonProtoAppAudio), avoiding
// global REMOTE_SUBMIX audio hijacking on older daemons.
func TestDaemonAppAudioRequiresProtoAppAudio(t *testing.T) {
	tok, err := companion.GeneratePairingToken()
	if err != nil {
		t.Fatal(err)
	}
	var gotAudio []bool
	srv, err := companion.NewServer(tok, "Fold", "17", 37, companion.Handler{
		GetPermissions: func() companion.Permissions { return companion.Permissions{ScreenShare: true} },
		OnDaemonStream: func(req companion.DaemonStreamRequest) (companion.DaemonStream, error) {
			gotAudio = append(gotAudio, req.Audio)
			return companion.DaemonStream{}, errors.New("fixture stop")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	defer srv.Close()

	a := New("fixture", t.TempDir())
	a.prefs.MuteSound = false
	for _, proto := range []int{companion.DaemonProtoWindows, companion.DaemonProtoAppAudio} {
		d := &daemonReach{
			addr: srv.Addr(),
			tok:  tok,
			b:    CompanionBinding{Fingerprint: srv.Fingerprint()},
			st:   companion.DeviceStatus{DaemonReady: true, DaemonTrustedDisplay: true, DaemonProto: proto},
		}
		_, _, _, _, _ = a.daemonAppOpen(ctx, d, "com.android.chrome")
	}
	if len(gotAudio) != 2 || gotAudio[0] || !gotAudio[1] {
		t.Fatalf("daemonAppOpen requested audio=%v for protos [4, 5], want [false, true]", gotAudio)
	}
}

// TestHomeHeroStacksOnNarrowCJK ensures Home's hero stacks vertically on narrow viewports so CJK
// titles and subtitles never collapse into a 1-character vertical column beside toolbar buttons.
func TestHomeHeroStacksOnNarrowCJK(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	a := testApp(t)
	a.page = pagePhones
	tt := ui.NewTester(a.view, float32(mainMinW), float32(mainMinH))
	defer tt.Close()
	tt.Frame()
	tt.Frame()
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked reads on narrow zh-Hans Home: %v", reads)
	}
	if effects := tt.StaticEffects(); len(effects) > 0 {
		t.Fatalf("static effects on narrow zh-Hans Home: %v", effects)
	}
	addRect, ok := tt.Find("+ " + L.NavAddPhone())
	if !ok {
		t.Fatal("missing Add a phone button on narrow zh-Hans Home")
	}
	// When stacked cleanly, the toolbar row sits below the title + subtitle rather than beside a
	// crushed 1-char vertical tower (which pushed the button's Y down to the middle of the tower).
	if addRect.Y > 170 {
		t.Fatalf("Add a phone button Y=%v suggests hero title/subtitle were vertically crushed", addRect.Y)
	}
}
