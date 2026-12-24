package dex

import (
	"context"
	"encoding/xml"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/adb"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
	"github.com/YuanZhe-99/AndroFuse/internal/version"
)

// TestLiveEmulatorDaemon verifies the persistent UID 2000 daemon (`PLAN` §9.2 Phase 1 & 2) on
// an Android emulator (`Pixel_9a_API_36`):
//   - Install/start Companion APK, launch detached `dexhelper daemon` as UID 2000 shell
//   - Verify Binder handshake, `ADD_TRUSTED_DISPLAY`, `Os.socketpair` `ParcelFileDescriptor` echo,
//     and zero `avc: denied` for androfuse
//   - Stream interactive phone mirroring (`daemon.open` + `daemon.ctrl` -> `scrcpy.StartFromConns`)
//     with live NV12 decoding + `InjectKeycode(Home)`
//   - Stream a chromeless independent app window (`544x960/200`, `vd_system_decorations=false`,
//     `flex_display=true`, `StartApp("com.android.settings")`) and verify zero residual `scrcpy`
//     processes or virtual displays after close (`INV-03`).
//
// Run with `ANDROFUSE_LIVE_EMULATOR=1` against a running `emulator-*`.
func TestLiveEmulatorDaemon(t *testing.T) {
	if os.Getenv("ANDROFUSE_LIVE_EMULATOR") != "1" {
		t.Skip("set ANDROFUSE_LIVE_EMULATOR=1 to run the live emulator UID 2000 daemon test")
	}
	client, err := adb.FindClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	devs, err := client.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var serial string
	for _, d := range devs {
		if strings.HasPrefix(d.Serial, "emulator-") && d.State == "device" {
			serial = d.Serial
			break
		}
	}
	if serial == "" {
		t.Skip("no running Android emulator attached")
	}

	lib := openDaemonLiveCore(t)
	defer lib.Stop()
	if _, err := lib.Start(core.Config{Version: version.Version, StateDir: t.TempDir(), Profile: "live-daemon"}); err != nil {
		t.Fatal(err)
	}

	apk, err := filepath.Abs(filepath.Join("..", "..", "build", fmt.Sprintf("AndroFuse-%s-android-arm64.apk", version.Version)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(apk); err != nil {
		t.Fatalf("Companion APK missing (%v); run tools/buildapk first", err)
	}
	if _, err := client.Run(ctx, "-s", serial, "install", "-r", apk); err != nil {
		t.Fatalf("adb install -r: %v", err)
	}

	const pkg = "com.yuanzhe.androfuse"
	_, _ = client.Shell(ctx, serial, "logcat -c")
	_, _ = client.Shell(ctx, serial, "pkill -f com.androfuse.dexhelper.Main; pkill -f com.genymobile.scrcpy.Server; rm -f /data/local/tmp/androfuse-daemon.lock")
	if _, err := client.Shell(ctx, serial, "am start -a android.intent.action.VIEW -d androfuse://pair "+pkg); err != nil {
		t.Fatalf("am start Companion: %v", err)
	}

	var fwdPort int
	var pairRes companion.PairResponse
	var sasCode atomic.Value
	sasCode.Store("")
	stopTapping := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopTapping:
				return
			case <-time.After(1 * time.Second):
				// The phone shows three codes; the matching one approves (`INV-09`).
				if code := sasCode.Load().(string); len(code) == 6 {
					tapAllow(ctx, client, serial, code[:3]+" "+code[3:])
				}
			}
		}
	}()
	defer close(stopTapping)

	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(time.Second) {
		p, err := client.ForwardPort(ctx, serial, 0, "localabstract:"+companion.LocalSocket)
		if err == nil {
			fwdPort = p
			pr, pErr := companion.RequestPairingSAS(ctx, fmt.Sprintf("127.0.0.1:%d", fwdPort), "emulator-daemon-test", func(code string) { sasCode.Store(code) })
			if pErr == nil {
				pairRes = pr
				break
			}
			t.Logf("RequestPairing retrying: %v", pErr)
			_ = client.RemoveForward(ctx, serial, fwdPort)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out pairing Companion on %s", serial)
		}
	}
	defer func() { _ = client.RemoveForward(ctx, serial, fwdPort) }()
	addr := fmt.Sprintf("127.0.0.1:%d", fwdPort)

	if err := StartDaemon(ctx, client, serial, pkg); err != nil {
		t.Fatalf("StartDaemon: %v", err)
	}
	defer func() {
		_, _ = client.Shell(ctx, serial, "pkill -f com.androfuse.dexhelper.Main; pkill -f com.genymobile.scrcpy.Server; rm -f /data/local/tmp/androfuse-daemon.lock")
	}()

	comp, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatalf("companion.Dial: %v", err)
	}
	defer comp.Close()

	var st companion.DeviceStatus
	for deadline := time.Now().Add(25 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		st, err = comp.GetStatus(ctx)
		if err == nil && st.DaemonReady && st.DaemonPID > 0 && st.DaemonFDVerified {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon did not become ready+fd_verified; last status=%+v err=%v", st, err)
		}
	}
	t.Logf("UID 2000 daemon live: pid=%d trusted_display=%v fd_verified=%v", st.DaemonPID, st.DaemonTrustedDisplay, st.DaemonFDVerified)
	if !st.DaemonTrustedDisplay {
		t.Fatalf("expected DaemonTrustedDisplay=true on Android 16 emulator, got false (status=%+v)", st)
	}

	// Phase 2A: Interactive phone mirroring via `daemon.open` + `daemon.ctrl`.
	vidConn, ctrlConn, err := dialDaemonTest(ctx, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
		MaxSize: 720,
		BitRate: 4_000_000,
		MaxFPS:  30,
		Codec:   "h264",
		Control: true,
	})
	if err != nil {
		t.Fatalf("DialDaemonStream mirror: %v", err)
	}
	var mirrorFrames atomic.Int64
	mirrorSess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, vidConn, ctrlConn, true, scrcpy.LaunchConfig{
		SessionID:     "daemon-mirror",
		EnableControl: true,
		InitialWidth:  720,
		InitialHeight: 1280,
		OnFrame:       func(core.NV12Frame) { mirrorFrames.Add(1) },
	})
	if err != nil {
		t.Fatalf("StartFromConns mirror: %v", err)
	}
	if err := mirrorSess.InjectKeycode(scrcpy.KeyActionDown, scrcpy.KeycodeHome, 0, 0); err != nil {
		mirrorSess.Close()
		t.Fatalf("InjectKeycode(Home down): %v", err)
	}
	if err := mirrorSess.InjectKeycode(scrcpy.KeyActionUp, scrcpy.KeycodeHome, 0, 0); err != nil {
		mirrorSess.Close()
		t.Fatalf("InjectKeycode(Home up): %v", err)
	}
	for deadline := time.Now().Add(20 * time.Second); mirrorFrames.Load() < 5; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			mirrorSess.Close()
			t.Fatalf("mirror via daemon produced %d frames (< 5)", mirrorFrames.Load())
		}
	}
	t.Logf("Daemon interactive mirror: %d decoded frames", mirrorFrames.Load())
	mirrorSess.Close()

	// Phase 2B: Chromeless independent app window (`544x960/200`) via `daemon.open`.
	generation := scrcpy.NewGeneration()
	appConn, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	appStreams, err := companion.OpenDaemonStream(ctx, appConn, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
		AppDisplayPolicy: "isolated", Generation: generation, StartApp: "com.android.settings",
		BitRate:               4_000_000,
		MaxFPS:                30,
		Codec:                 "h264",
		NewDisplay:            "544x960/200",
		HideSystemDecorations: true,
		FlexDisplay:           true,
		Control:               true,
	})
	if err != nil {
		t.Fatalf("DialDaemonStream app window: %v", err)
	}
	var appFrames atomic.Int64
	appSess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, appStreams.Video, appStreams.Ctrl, true, scrcpy.LaunchConfig{
		Generation: generation, AppReceipt: appStreams.AppReceipt, DisplayID: appStreams.DisplayID,
		SessionID:             "daemon-app",
		NewDisplay:            "544x960/200",
		HideSystemDecorations: true,
		FlexDisplay:           true,
		StartAppPackage:       "com.android.settings",
		EnableControl:         true,
		InitialWidth:          544,
		InitialHeight:         960,
		OnFrame:               func(core.NV12Frame) { appFrames.Add(1) },
	})
	if err != nil {
		t.Fatalf("StartFromConns app window: %v", err)
	}
	for deadline := time.Now().Add(25 * time.Second); appFrames.Load() < 5; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			appSess.Close()
			t.Fatalf("app window via daemon produced %d frames (< 5)", appFrames.Load())
		}
	}
	stApp := appSess.Stats()
	t.Logf("Daemon app window live: frames=%d size=%dx%d hw=%v", appFrames.Load(), stApp.NegotiatedWidth, stApp.NegotiatedHeight, stApp.HardwareAccelerated)
	appSess.Close()

	liveDaemonProto2(ctx, t, client, serial, lib, addr, pairRes)

	// Verify clean teardown (`INV-03`): zero scrcpy processes or residual virtual displays.
	time.Sleep(1500 * time.Millisecond)
	if ps, _ := client.Shell(ctx, serial, "ps -A -o NAME,ARGS | grep scrcpy | grep -v grep"); strings.TrimSpace(ps) != "" {
		t.Fatalf("residual scrcpy process after daemon close:\n%s", ps)
	}
	if disp, _ := client.Shell(ctx, serial, "dumpsys display | grep -i scrcpy"); strings.TrimSpace(disp) != "" {
		t.Fatalf("residual scrcpy virtual display after daemon close:\n%s", disp)
	}

	out, _ := client.Shell(ctx, serial, "logcat -d -s auditd:* | grep -i avc || true")
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "androfuse") && strings.Contains(line, "avc:") {
			t.Fatalf("unexpected SELinux denial for androfuse: %s", line)
		}
	}
}

// TestLiveFold8Daemon probes One UI 9 / Android 17 capabilities on a live non-emulator device
// (`SM_F971U1`) without overwriting a mismatched release-signed Companion APK (`INSTALL_FAILED_UPDATE_INCOMPATIBLE`).
// When the installed Companion includes `AndroFuseDaemonProvider`, it launches `dexhelper daemon`
// and verifies Binder + `Os.socketpair` FD transfer, mirroring, and virtual desktop streaming
// cleanly without residual processes or virtual displays (`INV-03`).
func TestLiveFold8Daemon(t *testing.T) {
	if os.Getenv("ANDROFUSE_LIVE_DEVICE") != "1" {
		t.Skip("set ANDROFUSE_LIVE_DEVICE=1 to run the live Fold 8 UID 2000 daemon test")
	}
	client, err := adb.FindClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	devs, err := client.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var serial string
	for _, d := range devs {
		if !strings.HasPrefix(d.Serial, "emulator-") && d.State == "device" {
			serial = d.Serial
			break
		}
	}
	if serial == "" {
		t.Skip("no live physical Android device attached")
	}

	shellPerm, _ := client.Shell(ctx, serial, "dumpsys package com.android.shell | grep ADD_TRUSTED_DISPLAY || true")
	hasShellTrusted := strings.Contains(shellPerm, "ADD_TRUSTED_DISPLAY") && strings.Contains(shellPerm, "granted=true")
	t.Logf("Fold 8 (%s) shell ADD_TRUSTED_DISPLAY granted=%v (%s)", serial, hasShellTrusted, strings.TrimSpace(shellPerm))

	const pkg = "com.yuanzhe.androfuse"
	apk, err := filepath.Abs(filepath.Join("..", "..", "build", fmt.Sprintf("AndroFuse-%s-android-arm64.apk", version.Version)))
	if err == nil {
		if _, sErr := os.Stat(apk); sErr == nil {
			if out, iErr := client.Run(ctx, "-s", serial, "install", "-r", apk); iErr != nil {
				if strings.Contains(out, "INSTALL_FAILED_UPDATE_INCOMPATIBLE") || strings.Contains(iErr.Error(), "INSTALL_FAILED_UPDATE_INCOMPATIBLE") {
					t.Logf("skipping debug APK overwrite on %s (release-signed Companion kept intact)", serial)
				} else {
					t.Fatalf("adb install -r on %s: %v (%s)", serial, iErr, out)
				}
			}
		}
	}

	provOut, _ := client.Shell(ctx, serial, "dumpsys package "+pkg+" | grep -i AndroFuseDaemonProvider || true")
	if !strings.Contains(provOut, "AndroFuseDaemonProvider") {
		t.Logf("installed Companion on %s lacks AndroFuseDaemonProvider (release v0.1.0 APK kept intact); install v0.2.0-dev APK to complete Knox FD + DeX test", serial)
		return
	}

	lib := openDaemonLiveCore(t)
	defer lib.Stop()
	if _, err := lib.Start(core.Config{Version: version.Version, StateDir: t.TempDir(), Profile: "live-fold8-daemon"}); err != nil {
		t.Fatal(err)
	}

	_, _ = client.Shell(ctx, serial, "logcat -c")
	_, _ = client.Shell(ctx, serial, "pkill -f com.androfuse.dexhelper.Main; pkill -f com.genymobile.scrcpy.Server; rm -f /data/local/tmp/androfuse-daemon.lock")
	if _, err := client.Shell(ctx, serial, "am start -a android.intent.action.VIEW -d androfuse://pair "+pkg); err != nil {
		t.Fatalf("am start Companion: %v", err)
	}

	var fwdPort int
	var pairRes companion.PairResponse
	stopTapping := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopTapping:
				return
			case <-time.After(1 * time.Second):
				tapAllow(ctx, client, serial)
			}
		}
	}()
	defer close(stopTapping)

	for deadline := time.Now().Add(45 * time.Second); ; time.Sleep(time.Second) {
		p, err := client.ForwardPort(ctx, serial, 0, "localabstract:"+companion.LocalSocket)
		if err == nil {
			fwdPort = p
			pr, pErr := companion.RequestPairing(ctx, fmt.Sprintf("127.0.0.1:%d", fwdPort), "fold8-daemon-test", "123456")
			if pErr == nil {
				pairRes = pr
				break
			}
			t.Logf("RequestPairing retrying: %v", pErr)
			_ = client.RemoveForward(ctx, serial, fwdPort)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out pairing Companion on %s", serial)
		}
	}
	defer func() { _ = client.RemoveForward(ctx, serial, fwdPort) }()
	addr := fmt.Sprintf("127.0.0.1:%d", fwdPort)

	if err := StartDaemon(ctx, client, serial, pkg); err != nil {
		t.Fatalf("StartDaemon: %v", err)
	}
	defer func() {
		_, _ = client.Shell(ctx, serial, "pkill -f com.androfuse.dexhelper.Main; pkill -f com.genymobile.scrcpy.Server; rm -f /data/local/tmp/androfuse-daemon.lock")
	}()

	comp, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatalf("companion.Dial: %v", err)
	}
	defer comp.Close()

	var st companion.DeviceStatus
	for deadline := time.Now().Add(25 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		st, err = comp.GetStatus(ctx)
		if err == nil && st.DaemonReady && st.DaemonPID > 0 && st.DaemonFDVerified {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Fold 8 daemon did not become ready+fd_verified; last status=%+v err=%v", st, err)
		}
	}
	t.Logf("Fold 8 UID 2000 daemon live: pid=%d trusted_display=%v fd_verified=%v", st.DaemonPID, st.DaemonTrustedDisplay, st.DaemonFDVerified)

	vidConn, ctrlConn, err := dialDaemonTest(ctx, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
		MaxSize: 720,
		BitRate: 4_000_000,
		MaxFPS:  30,
		Codec:   "h264",
		Control: true,
	})
	if err != nil {
		t.Fatalf("DialDaemonStream Fold 8 mirror: %v", err)
	}
	var mirrorFrames atomic.Int64
	mirrorSess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, vidConn, ctrlConn, true, scrcpy.LaunchConfig{
		SessionID:     "fold8-daemon-mirror",
		EnableControl: true,
		InitialWidth:  720,
		InitialHeight: 1280,
		OnFrame:       func(core.NV12Frame) { mirrorFrames.Add(1) },
	})
	if err != nil {
		t.Fatalf("StartFromConns Fold 8 mirror: %v", err)
	}
	for deadline := time.Now().Add(20 * time.Second); mirrorFrames.Load() < 5; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			mirrorSess.Close()
			t.Fatalf("Fold 8 daemon mirror produced %d frames (< 5)", mirrorFrames.Load())
		}
	}
	t.Logf("Fold 8 daemon mirror: %d decoded frames", mirrorFrames.Load())
	mirrorSess.Close()

	if st.DaemonTrustedDisplay {
		nativeVid, nativeCtrl, nErr := dialDaemonTest(ctx, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
			BitRate:    8_000_000,
			MaxFPS:     60,
			Codec:      "h264",
			NewDisplay: "dex:1920x1080/160",
			Control:    true,
		})
		if nErr != nil {
			t.Fatalf("DialDaemonStream Fold 8 Native DeX: %v", nErr)
		}
		var nativeFrames atomic.Int64
		nativeSess, nErr := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, nativeVid, nativeCtrl, true, scrcpy.LaunchConfig{
			SessionID:     "fold8-daemon-native-dex",
			EnableControl: true,
			InitialWidth:  1920,
			InitialHeight: 1080,
			OnFrame:       func(core.NV12Frame) { nativeFrames.Add(1) },
		})
		if nErr != nil {
			t.Fatalf("StartFromConns Fold 8 Native DeX: %v", nErr)
		}
		for deadline := time.Now().Add(25 * time.Second); nativeFrames.Load() < 5; time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				nativeSess.Close()
				t.Fatalf("Fold 8 daemon Native DeX produced %d frames (< 5)", nativeFrames.Load())
			}
		}
		stN := nativeSess.Stats()
		t.Logf("Fold 8 daemon Native DeX: frames=%d size=%dx%d hw=%v", nativeFrames.Load(), stN.NegotiatedWidth, stN.NegotiatedHeight, stN.HardwareAccelerated)
		nativeSess.Close()

		dexVid, dexCtrl, err := dialDaemonTest(ctx, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
			BitRate:     8_000_000,
			MaxFPS:      60,
			Codec:       "h264",
			NewDisplay:  "1920x1080/200",
			FlexDisplay: true,
			Control:     true,
		})
		if err != nil {
			t.Fatalf("DialDaemonStream Fold 8 virtual desktop: %v", err)
		}
		var dexFrames atomic.Int64
		dexSess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, dexVid, dexCtrl, true, scrcpy.LaunchConfig{
			SessionID:     "fold8-daemon-desktop",
			NewDisplay:    "1920x1080/200",
			FlexDisplay:   true,
			EnableControl: true,
			InitialWidth:  1920,
			InitialHeight: 1080,
			OnFrame:       func(core.NV12Frame) { dexFrames.Add(1) },
		})
		if err != nil {
			t.Fatalf("StartFromConns Fold 8 desktop: %v", err)
		}
		for deadline := time.Now().Add(25 * time.Second); dexFrames.Load() < 5; time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				dexSess.Close()
				t.Fatalf("Fold 8 daemon virtual desktop produced %d frames (< 5)", dexFrames.Load())
			}
		}
		stD := dexSess.Stats()
		t.Logf("Fold 8 daemon virtual desktop: frames=%d size=%dx%d hw=%v", dexFrames.Load(), stD.NegotiatedWidth, stD.NegotiatedHeight, stD.HardwareAccelerated)
		dexSess.Close()
	}

	time.Sleep(1500 * time.Millisecond)
	if ps, _ := client.Shell(ctx, serial, "ps -A -o NAME,ARGS | grep scrcpy | grep -v grep"); strings.TrimSpace(ps) != "" {
		t.Fatalf("residual scrcpy process on Fold 8:\n%s", ps)
	}
	if disp, _ := client.Shell(ctx, serial, "dumpsys display | grep -i scrcpy"); strings.TrimSpace(disp) != "" {
		t.Fatalf("residual scrcpy display on Fold 8:\n%s", disp)
	}

	avcOut, _ := client.Shell(ctx, serial, "logcat -d -s auditd:* | grep -i avc || true")
	for _, line := range strings.Split(avcOut, "\n") {
		if strings.Contains(line, "androfuse") && strings.Contains(line, "avc:") {
			t.Fatalf("unexpected SELinux denial on Fold 8: %s", line)
		}
	}
}

// TestLiveAppWindowScreenOffAndBoundedBack verifies on an attached emulator (`ANDROFUSE_LIVE_EMULATOR=1`)
// or opt-in physical device (`ANDROFUSE_LIVE_DEVICE=1`) that an Independent App Window
// (`SessionModeApp` equivalent) with AppGuard:
//   - Keeps the virtual display awake and decoding frames while physical Display 0 is OFF (`Dozing` / `STATE_OFF`),
//   - Prevents root-level Back from finishing the app into an empty black virtual display,
//   - Releases all displays, wakelocks, and processes cleanly on close (`INV-03`).
func TestLiveAppWindowScreenOffAndBoundedBack(t *testing.T) {
	liveEmu := os.Getenv("ANDROFUSE_LIVE_EMULATOR") == "1"
	liveDev := os.Getenv("ANDROFUSE_LIVE_DEVICE") == "1"
	if !liveEmu && !liveDev {
		t.Skip("set ANDROFUSE_LIVE_EMULATOR=1 or ANDROFUSE_LIVE_DEVICE=1 to run the live app-window screen-off + bounded back test")
	}
	client, err := adb.FindClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	devs, err := client.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var serial string
	for _, d := range devs {
		if d.State != "device" {
			continue
		}
		isEmu := strings.HasPrefix(d.Serial, "emulator-")
		if liveEmu && isEmu {
			serial = d.Serial
			break
		}
		if liveDev && !isEmu {
			serial = d.Serial
			break
		}
	}
	if serial == "" {
		t.Skip("no matching Android emulator or live device attached")
	}

	lib := openDaemonLiveCore(t)
	defer lib.Stop()
	if _, err := lib.Start(core.Config{Version: version.Version, StateDir: t.TempDir(), Profile: "live-appguard"}); err != nil {
		t.Fatal(err)
	}

	// Never change the user's power state to set up a test. Inspect every internal panel.
	panels := func() int {
		out, err := client.Shell(ctx, serial, "dumpsys display")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for line := range strings.SplitSeq(out, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "DisplayDeviceInfo{") || !strings.Contains(line, "type INTERNAL") {
				continue
			}
			n++
			if !strings.Contains(line, "state OFF, committedState OFF") {
				t.Fatalf("internal panel %d is not fully off", n)
			}
		}
		if n == 0 {
			t.Fatal("no physical panel state")
		}
		return n
	}
	before := panels()
	targetPkg := os.Getenv("ANDROFUSE_TEST_APP")
	if targetPkg == "" {
		targetPkg = "com.sec.android.app.popupcalculator"
	}
	sess, err := scrcpy.StartADB(ctx, client, lib, nil, scrcpy.LaunchConfig{
		SessionID:             "live-appguard-test",
		Serial:                serial,
		NewDisplay:            "640x1120/220",
		FlexDisplay:           true,
		HideSystemDecorations: true,
		StartAppPackage:       targetPkg,
		MaxFPS:                60,
		VideoBitRate:          6_000_000,
		EnableControl:         true,
		InitialWidth:          640,
		InitialHeight:         1120,
	})
	if err != nil {
		t.Fatalf("scrcpy.StartADB app window: %v", err)
	}
	defer sess.Close()

	vdID, ok := sess.WaitVirtualDisplayID(6 * time.Second)
	if !ok || vdID <= 0 {
		t.Fatalf("WaitVirtualDisplayID = (%d, %v), want >0", vdID, ok)
	}
	t.Logf("Verified virtual display %d with %d physical panels off", vdID, before)

	var rootBlocked atomic.Int32
	guard, err := StartAppGuard(ctx, client, serial, vdID, targetPkg, func() {
		rootBlocked.Add(1)
	})
	if err != nil {
		t.Fatalf("StartAppGuard: %v", err)
	}
	defer guard.Stop()

	st, err := sess.WaitDecoded(3, 12*time.Second)
	if err != nil {
		t.Fatalf("WaitDecoded with physical screen off: %v (stats=%+v)", err, st)
	}

	if panels() != before {
		t.Fatal("physical topology changed")
	}
	t.Logf("Decoded %d frames (%dx%d hw=%v)", st.FramesDecoded, st.NegotiatedWidth, st.NegotiatedHeight, st.HardwareAccelerated)
	// Exercise Bounded Back twice on root screen and confirm activity on vdID does not vanish.
	acted1, bErr1 := guard.Back(3 * time.Second)
	if bErr1 != nil {
		t.Fatalf("guard.Back #1: %v", bErr1)
	}
	time.Sleep(400 * time.Millisecond)
	acted2, bErr2 := guard.Back(3 * time.Second)
	if bErr2 != nil {
		t.Fatalf("guard.Back #2: %v", bErr2)
	}
	actOut, _ := client.Shell(ctx, serial, fmt.Sprintf(`dumpsys activity activities | awk '/Display #%d/{flag=1; next} /Display #/{flag=0} flag' | grep -E 'Hist #|Task\{|mResumedActivity|%s' | head -n 12 || true`, vdID, targetPkg))
	t.Logf("Bounded Back acted=%v/%v rootBlocked=%d", acted1, acted2, rootBlocked.Load())
	if acted1 || acted2 {
		t.Fatalf("expected root-screen Bounded Back to block exit (acted1=%v acted2=%v), rootBlocked=%d", acted1, acted2, rootBlocked.Load())
	}
	if rootBlocked.Load() < 1 {
		t.Fatalf("expected rootBlocked >= 1 on root screen, got %d", rootBlocked.Load())
	}
	if strings.TrimSpace(actOut) == "" {
		t.Fatalf("expected >= 1 activity remaining on virtual display %d after Bounded Back", vdID)
	}

	guard.Stop()
	sess.Close()
	time.Sleep(1500 * time.Millisecond)
	if panels() != before {
		t.Fatal("physical topology changed after close")
	}
	if disp, err := client.Shell(ctx, serial, "dumpsys display"); err != nil || strings.Contains(disp, fmt.Sprintf("displayId %d, displayGroupId", vdID)) {
		t.Fatal("virtual display not released")
	}
	if wl, _ := client.Shell(ctx, serial, `dumpsys power | awk '/^Wake Locks:/{flag=1; next} flag && /^[[:space:]]*$/{flag=0} flag' | grep -i 'androfuse:app-' || true`); strings.TrimSpace(wl) != "" {
		t.Fatalf("residual active AppGuard wakelock after close:\n%s", wl)
	}
}

func openDaemonLiveCore(t *testing.T) *core.Lib {
	t.Helper()
	name := core.LibraryName()
	for _, rel := range []string{
		filepath.Join("..", "..", "core", "target", "debug", name),
		filepath.Join("..", "..", "core", "target", "release", name),
		filepath.Join("..", "..", "build", name),
	} {
		p, err := filepath.Abs(rel)
		if err != nil {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			lib, err := core.Open(p)
			if err == nil {
				return lib
			}
		}
	}
	t.Fatalf("could not locate or open %s", name)
	return nil
}

func tapAllow(ctx context.Context, client *adb.Client, serial string, extra ...string) {
	if _, err := client.Shell(ctx, serial, "uiautomator dump /sdcard/af-daemon-ui.xml >/dev/null 2>&1"); err != nil {
		return
	}
	raw, err := client.Shell(ctx, serial, "cat /sdcard/af-daemon-ui.xml")
	if err != nil {
		return
	}
	type node struct {
		Text   string `xml:"text,attr"`
		Desc   string `xml:"content-desc,attr"`
		Bounds string `xml:"bounds,attr"`
		Nodes  []node `xml:"node"`
	}
	var root node
	if xml.Unmarshal([]byte(raw), &root) != nil {
		return
	}
	re := regexp.MustCompile(`\[(\d+),(\d+)\]\[(\d+),(\d+)\]`)
	var walk func(n node) bool
	walk = func(n node) bool {
		for _, w := range append([]string{"Allow", "允许"}, extra...) {
			if strings.EqualFold(strings.TrimSpace(n.Text), w) || strings.EqualFold(strings.TrimSpace(n.Desc), w) {
				if m := re.FindStringSubmatch(n.Bounds); m != nil {
					x1, _ := strconv.Atoi(m[1])
					y1, _ := strconv.Atoi(m[2])
					x2, _ := strconv.Atoi(m[3])
					y2, _ := strconv.Atoi(m[4])
					_, _ = client.Shell(ctx, serial, fmt.Sprintf("input tap %d %d", (x1+x2)/2, (y1+y2)/2))
					return true
				}
			}
		}
		for _, c := range n.Nodes {
			if walk(c) {
				return true
			}
		}
		return false
	}
	walk(root)
}

// dialDaemonTest opens a daemon session and returns its video and control streams.
func dialDaemonTest(ctx context.Context, addr, token, fingerprint string, req companion.DaemonStreamRequest) (net.Conn, net.Conn, error) {
	ds, err := companion.DialDaemonStream(ctx, addr, token, fingerprint, req)
	return ds.Video, ds.Ctrl, err
}

// liveDaemonProto2 checks what DaemonProtoAV adds on a live phone or emulator: a mirror whose
// first frame arrives on the connection the status came over, with sound; a scrcpy-server copy
// deleted on the phone and restored through the Companion; Wireless debugging turned off with the
// daemon still running; and a Companion update installed by the daemon, after which the daemon
// attaches to the new Companion again.
func liveDaemonProto2(ctx context.Context, t *testing.T, client *adb.Client, serial string, lib *core.Lib, addr string, pairRes companion.PairResponse) {
	t.Helper()
	status := func() companion.DeviceStatus {
		c, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
		if err != nil {
			return companion.DeviceStatus{}
		}
		defer c.Close()
		st, _ := c.GetStatus(ctx)
		return st
	}
	if st := status(); st.DaemonProto < companion.DaemonProtoAV {
		t.Fatalf("daemon proto = %d, want >= %d", st.DaemonProto, companion.DaemonProtoAV)
	}

	mirror := func(label string, audio bool) (time.Duration, bool) {
		start := time.Now()
		c, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
		if err != nil {
			t.Fatalf("%s: dial: %v", label, err)
		}
		if _, err := c.GetStatus(ctx); err != nil {
			t.Fatalf("%s: status: %v", label, err)
		}
		ds, err := companion.OpenDaemonStream(ctx, c, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
			MaxSize: 720, BitRate: 4_000_000, MaxFPS: 30, Codec: "h264", Control: true, Audio: audio,
		})
		if err != nil {
			t.Fatalf("%s: open: %v", label, err)
		}
		var frames atomic.Int64
		first := make(chan time.Duration, 1)
		var pcm atomic.Int64
		sess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, ds.Video, ds.Ctrl, true, scrcpy.LaunchConfig{
			SessionID: label, EnableControl: true, InitialWidth: 720, InitialHeight: 1280,
			OnFrame: func(core.NV12Frame) {
				if frames.Add(1) == 1 {
					first <- time.Since(start)
				}
			},
			OnAudioPCM: func(b []byte) { pcm.Add(int64(len(b))) },
		})
		if err != nil {
			t.Fatalf("%s: start: %v", label, err)
		}
		defer sess.Close()
		sess.AttachAudio(ds.Audio)
		var ttff time.Duration
		select {
		case ttff = <-first:
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: no frame", label)
		}
		// Sound needs something playing; a key click or the launcher may not produce any, so
		// only the audio stream's presence is required, and PCM bytes are reported.
		_ = sess.InjectKeycode(scrcpy.KeyActionDown, scrcpy.KeycodeHome, 0, 0)
		_ = sess.InjectKeycode(scrcpy.KeyActionUp, scrcpy.KeycodeHome, 0, 0)
		time.Sleep(3 * time.Second)
		t.Logf("%s: first frame %v, %d frames, audio stream=%v, %d PCM bytes", label, ttff, frames.Load(), ds.Audio != nil, pcm.Load())
		return ttff, ds.Audio != nil
	}
	if _, hasAudio := mirror("proto2-mirror-audio", true); !hasAudio {
		t.Fatal("daemon session carried no audio stream")
	}

	// The camera through the daemon; reported, not required (an emulator may have no camera).
	if cam, err := companion.DialDaemonStream(ctx, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{
		BitRate: 4_000_000, Codec: "h264", VideoSource: "camera", CameraFacing: "back", CameraSize: "1280x720", CameraFPS: 30,
	}); err != nil {
		t.Logf("camera via daemon: %v", err)
	} else {
		var camFrames atomic.Int64
		camSess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, cam.Video, nil, true, scrcpy.LaunchConfig{
			SessionID: "proto2-camera", VideoSource: "camera", InitialWidth: 1280, InitialHeight: 720,
			OnFrame: func(core.NV12Frame) { camFrames.Add(1) },
		})
		if err != nil {
			t.Logf("camera via daemon: %v", err)
		} else {
			for deadline := time.Now().Add(10 * time.Second); camFrames.Load() < 3 && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			}
			st := camSess.Stats()
			t.Logf("camera via daemon: %d frames at %dx%d hw=%v", camFrames.Load(), st.NegotiatedWidth, st.NegotiatedHeight, st.HardwareAccelerated)
			camSess.Close()
		}
	}

	// A deleted scrcpy-server copy fails the next session and is restored through the Companion.
	if _, err := client.Shell(ctx, serial, "rm -f "+scrcpy.RemoteServerPath); err != nil {
		t.Fatal(err)
	}
	if _, err := companion.DialDaemonStream(ctx, addr, pairRes.Token, pairRes.CertFingerprint, companion.DaemonStreamRequest{Codec: "h264"}); err == nil {
		t.Fatal("expected a session without scrcpy-server to fail")
	} else {
		t.Logf("session without scrcpy-server failed as expected: %v", err)
	}
	srv, err := scrcpy.FindCachedServer()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(srv)
	if err != nil {
		t.Fatal(err)
	}
	fc, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if err := fc.SendDaemonFile(ctx, "scrcpy", raw); err != nil {
		t.Fatalf("restore scrcpy-server: %v", err)
	}
	_ = fc.Close()
	// A copy other than the pinned one is refused.
	fc, err = companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if err := fc.SendDaemonFile(ctx, "scrcpy", []byte("fake-scrcpy-server-fixture")); err == nil {
		t.Fatal("daemon accepted a scrcpy-server that is not the pinned release")
	}
	_ = fc.Close()
	mirror("proto2-after-restore", false)

	// Wireless debugging off: the setting reads 0 and the daemon keeps running.
	oc, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	off, err := oc.WirelessDebugOff(ctx)
	_ = oc.Close()
	if err != nil || !off {
		t.Fatalf("WirelessDebugOff = %v, %v", off, err)
	}
	if v, _ := client.Shell(ctx, serial, "settings get global adb_wifi_enabled"); strings.TrimSpace(v) != "0" {
		t.Fatalf("adb_wifi_enabled = %q after WirelessDebugOff", v)
	}
	if st := status(); !st.DaemonReady {
		t.Fatal("daemon stopped after Wireless debugging went off")
	}

	// A Companion update installed by the daemon (no adb install).
	apk, err := filepath.Abs(filepath.Join("..", "..", "build", fmt.Sprintf("AndroFuse-%s-android-arm64.apk", version.Version)))
	if err != nil {
		t.Fatal(err)
	}
	apkRaw, err := os.ReadFile(apk)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := client.Shell(ctx, serial, "dumpsys package com.yuanzhe.androfuse | grep lastUpdateTime")
	uc, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	upStart := time.Now()
	if err := uc.SendDaemonFile(ctx, "apk", apkRaw); err != nil {
		t.Fatalf("daemon Companion update: %v", err)
	}
	_ = uc.Close()
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(time.Second) {
		after, _ := client.Shell(ctx, serial, "dumpsys package com.yuanzhe.androfuse | grep lastUpdateTime")
		if st := status(); after != before && st.DaemonReady {
			t.Logf("Companion updated by the daemon and Enhanced mode back in %v (%s)", time.Since(upStart).Round(time.Second), strings.TrimSpace(after))
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Companion update did not finish with the daemon attached again (before %q after %q)", before, after)
		}
	}
	mirror("proto2-after-update", true)
}

// TestLiveFold8EnhancedOverMesh checks daemon feature level 2 on a real phone reached over adb
// (Wireless debugging or USB) for setup and over the EasyTier mesh for everything after it:
// install the release-signed Companion over the old one (pairings kept), pair this test once,
// start the new daemon, then over the mesh address only: a mirror with sound, Native DeX kept
// through a dropped stream and resumed, an app window, and finally Wireless debugging off with
// Enhanced mode still answering. Run with ANDROFUSE_LIVE_DEVICE=1 and
// ANDROFUSE_LIVE_MESH_HOST=<the phone's mesh or LAN address>; the phone must be unlocked (the
// test taps the pairing code) and loses Wireless debugging at the end, as the feature intends.
func TestLiveFold8EnhancedOverMesh(t *testing.T) {
	host := os.Getenv("ANDROFUSE_LIVE_MESH_HOST")
	if os.Getenv("ANDROFUSE_LIVE_DEVICE") != "1" || host == "" {
		t.Skip("set ANDROFUSE_LIVE_DEVICE=1 and ANDROFUSE_LIVE_MESH_HOST to run")
	}
	client, err := adb.FindClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	devs, err := client.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var serial string
	for _, d := range devs {
		if !strings.HasPrefix(d.Serial, "emulator-") && d.State == "device" {
			serial = d.Serial
		}
	}
	if serial == "" {
		t.Skip("no physical phone online over adb")
	}
	const pkg = "com.yuanzhe.androfuse"
	apk, _ := filepath.Abs(filepath.Join("..", "..", "build", fmt.Sprintf("AndroFuse-%s-android-arm64.apk", version.Version)))
	if out, err := client.Run(ctx, "-s", serial, "install", "-r", apk); err != nil || !strings.Contains(out, "Success") {
		t.Fatalf("install -r (needs the release-signed APK): %v %s", err, out)
	}
	lib := openDaemonLiveCore(t)
	defer lib.Stop()
	if _, err := lib.Start(core.Config{Version: version.Version, StateDir: t.TempDir(), Profile: "live-fold8-mesh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Shell(ctx, serial, "input keyevent KEYCODE_WAKEUP; am start -a android.intent.action.VIEW -d androfuse://pair "+pkg); err != nil {
		t.Fatal(err)
	}
	var sasCode atomic.Value
	sasCode.Store("")
	stopTapping := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopTapping:
				return
			case <-time.After(time.Second):
				if code := sasCode.Load().(string); len(code) == 6 {
					tapAllow(ctx, client, serial, code[:3]+" "+code[3:])
				}
			}
		}
	}()
	var pairRes companion.PairResponse
	// ANDROFUSE_LIVE_CRED names a file with an existing pairing (token, fingerprint, port lines),
	// for a locked phone whose pairing code nobody can tap.
	if credPath := os.Getenv("ANDROFUSE_LIVE_CRED"); credPath != "" {
		raw, err := os.ReadFile(credPath)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Fields(string(raw))
		if len(lines) != 3 {
			t.Fatal("credential file needs token, fingerprint and port")
		}
		pairRes.Token, pairRes.CertFingerprint = lines[0], lines[1]
		pairRes.Port, _ = strconv.Atoi(lines[2])
	}
	for deadline := time.Now().Add(90 * time.Second); pairRes.Token == ""; time.Sleep(2 * time.Second) {
		p, err := client.ForwardPort(ctx, serial, 0, "localabstract:"+companion.LocalSocket)
		if err == nil {
			pr, pErr := companion.RequestPairingSAS(ctx, fmt.Sprintf("127.0.0.1:%d", p), "AndroFuse live test", func(code string) { sasCode.Store(code) })
			_ = client.RemoveForward(ctx, serial, p)
			if pErr == nil {
				pairRes = pr
				break
			}
			t.Logf("pairing retrying: %v", pErr)
		}
		if time.Now().After(deadline) {
			close(stopTapping)
			t.Fatal("timed out pairing")
		}
	}
	close(stopTapping)
	if err := StartDaemon(ctx, client, serial, pkg); err != nil {
		t.Fatalf("StartDaemon: %v", err)
	}
	addr := net.JoinHostPort(host, strconv.Itoa(pairRes.Port))
	status := func() (companion.DeviceStatus, error) {
		c, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
		if err != nil {
			return companion.DeviceStatus{}, err
		}
		defer c.Close()
		return c.GetStatus(ctx)
	}
	var st companion.DeviceStatus
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Second) {
		st, err = status()
		if err == nil && st.DaemonReady && st.DaemonProto >= companion.DaemonProtoAV {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon over the mesh at %s: %+v %v", addr, st, err)
		}
	}
	t.Logf("over the mesh: daemon pid=%d proto=%d trusted_display=%v app %s", st.DaemonPID, st.DaemonProto, st.DaemonTrustedDisplay, st.AppVersion)

	run := func(label string, req companion.DaemonStreamRequest, cfg scrcpy.LaunchConfig, hold time.Duration) companion.DaemonStreams {
		start := time.Now()
		c, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
		if err != nil {
			t.Fatalf("%s: dial: %v", label, err)
		}
		if _, err := c.GetStatus(ctx); err != nil {
			t.Fatalf("%s: status: %v", label, err)
		}
		if req.StartApp != "" {
			req.Generation = scrcpy.NewGeneration()
			req.AppDisplayPolicy = "isolated"
		}
		ds, err := companion.OpenDaemonStream(ctx, c, addr, pairRes.Token, pairRes.CertFingerprint, req)
		if req.StartApp != "" {
			cfg.AppReceipt = ds.AppReceipt
			cfg.Generation = req.Generation
			cfg.DisplayID = ds.DisplayID
		}
		if err != nil {
			t.Fatalf("%s: open: %v", label, err)
		}
		var frames, pcm atomic.Int64
		first := make(chan time.Duration, 1)
		cfg.SessionID = label
		cfg.OnFrame = func(core.NV12Frame) {
			if frames.Add(1) == 1 {
				first <- time.Since(start)
			}
		}
		cfg.OnAudioPCM = func(b []byte) { pcm.Add(int64(len(b))) }
		sess, err := scrcpy.StartFromConns(lib, nil, nil, 0, 0, nil, ds.Video, ds.Ctrl, true, cfg)
		if err != nil {
			t.Fatalf("%s: start: %v", label, err)
		}
		sess.AttachAudio(ds.Audio)
		var ttff time.Duration
		select {
		case ttff = <-first:
		case <-time.After(25 * time.Second):
			sess.Close()
			t.Fatalf("%s: no frame", label)
		}
		time.Sleep(hold)
		s := sess.Stats()
		t.Logf("%s: first frame %v, %d frames, %.1f fps measured, %dx%d hw=%v decode %dus, display %d resumed=%v, audio=%v %d PCM bytes",
			label, ttff.Round(time.Millisecond), frames.Load(), float64(frames.Load())/(hold.Seconds()+0.001), s.NegotiatedWidth, s.NegotiatedHeight,
			s.HardwareAccelerated, s.AvgDecodeUs, ds.DisplayID, ds.DexResumed, ds.Audio != nil, pcm.Load())
		sess.Close()
		return ds
	}
	run("mesh-mirror", companion.DaemonStreamRequest{MaxSize: 1280, BitRate: 6_000_000, MaxFPS: 60, Codec: "h264", Control: true, Audio: true},
		scrcpy.LaunchConfig{EnableControl: true, InitialWidth: 720, InitialHeight: 1280}, 5*time.Second)
	dexCfg := scrcpy.LaunchConfig{EnableControl: true, InitialWidth: 1920, InitialHeight: 1080}
	dexReq := companion.DaemonStreamRequest{BitRate: 8_000_000, MaxFPS: 60, Codec: "h264", NewDisplay: "dex:1920x1080/160", Control: true, Audio: true}
	first := run("mesh-dex", dexReq, dexCfg, 4*time.Second)
	// The stream ended without daemon.dex.drop: the next DeX session resumes the same desktop.
	time.Sleep(2 * time.Second)
	again := run("mesh-dex-resume", dexReq, dexCfg, 3*time.Second)
	if !again.DexResumed || again.DisplayID != first.DisplayID {
		t.Fatalf("DeX not resumed: first display %d, again %d resumed=%v", first.DisplayID, again.DisplayID, again.DexResumed)
	}
	dc, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if err := dc.DropDaemonDeX(ctx, again.DexToken); err != nil {
		t.Fatal(err)
	}
	_ = dc.Close()
	run("mesh-app", companion.DaemonStreamRequest{BitRate: 6_000_000, MaxFPS: 60, Codec: "h264", NewDisplay: "640x1120/220", HideSystemDecorations: true, FlexDisplay: true, StartApp: "com.android.settings", Control: true, Audio: true},
		scrcpy.LaunchConfig{NewDisplay: "640x1120/220", FlexDisplay: true, HideSystemDecorations: true, StartAppPackage: "com.android.settings", EnableControl: true, InitialWidth: 640, InitialHeight: 1120}, 3*time.Second)

	// Last: Wireless debugging off (this test's adb connection goes with it), Enhanced mode stays.
	oc, err := companion.Dial(ctx, addr, pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	off, err := oc.WirelessDebugOff(ctx)
	_ = oc.Close()
	if err != nil || !off {
		t.Fatalf("WirelessDebugOff = %v, %v", off, err)
	}
	time.Sleep(5 * time.Second)
	st, err = status()
	if err != nil || !st.DaemonReady || st.WirelessDebugOn {
		t.Fatalf("after Wireless debugging off: %+v %v", st, err)
	}
	t.Logf("Wireless debugging off; daemon pid=%d still attached", st.DaemonPID)
	run("mesh-mirror-after-off", companion.DaemonStreamRequest{MaxSize: 1280, BitRate: 6_000_000, MaxFPS: 60, Codec: "h264", Control: true, Audio: true},
		scrcpy.LaunchConfig{EnableControl: true, InitialWidth: 720, InitialHeight: 1280}, 3*time.Second)
}

// TestLiveDaemonUpgradeInPlace verifies that StartDaemon replaces an older UID 2000 daemon and its
// pinned helper/app-server JARs in place without touching the installed Companion APK or pairings,
// and that DaemonOutdated reports clean afterwards.
//
// Run with ANDROFUSE_LIVE_DEVICE=1 against an attached physical device with Companion installed.
func TestLiveDaemonUpgradeInPlace(t *testing.T) {
	if os.Getenv("ANDROFUSE_LIVE_DEVICE") != "1" && os.Getenv("ANDROFUSE_LIVE_SERIAL") == "" {
		t.Skip("set ANDROFUSE_LIVE_DEVICE=1 or ANDROFUSE_LIVE_SERIAL to run live daemon upgrade verification")
	}
	client, err := adb.FindClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	serial := strings.TrimSpace(os.Getenv("ANDROFUSE_LIVE_SERIAL"))
	if serial == "" {
		devs, err := client.Devices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range devs {
			if d.State == "device" && !strings.HasPrefix(d.Serial, "emulator-") {
				serial = d.Serial
				break
			}
		}
	}
	if serial == "" {
		t.Skip("no physical ADB device attached")
	}
	before, err := DaemonOutdated(ctx, client, serial)
	if err != nil {
		t.Fatalf("DaemonOutdated(before): %v", err)
	}
	t.Logf("DaemonOutdated before upgrade: %q", before)
	if err := StartDaemon(ctx, client, serial, "com.yuanzhe.androfuse"); err != nil {
		t.Fatalf("StartDaemon: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	after, err := DaemonOutdated(ctx, client, serial)
	if err != nil {
		t.Fatalf("DaemonOutdated(after): %v", err)
	}
	if after != "" {
		t.Fatalf("DaemonOutdated after StartDaemon = %q, want empty", after)
	}
	ps, err := client.Shell(ctx, serial, "pgrep -af 'com.androfuse.dexhelper.Main [d]aemon'")
	if err != nil || strings.TrimSpace(ps) == "" {
		t.Fatalf("daemon not running after StartDaemon: ps=%q err=%v", ps, err)
	}
	t.Logf("UID 2000 daemon live after upgrade: %s", strings.TrimSpace(ps))
}
