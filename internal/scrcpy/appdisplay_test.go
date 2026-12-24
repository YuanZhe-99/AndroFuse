package scrcpy

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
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
	"github.com/YuanZhe-99/AndroFuse/internal/core"
	"github.com/YuanZhe-99/AndroFuse/internal/lease"
)

// TestGrantResult rejects partial, contradictory and unrelated Android approval messages.
func TestGrantResult(t *testing.T) {
	for input, want := range map[string]error{"log\r\nAFGRANT1|READY\r\n": nil, "AFGRANT1|READYx": ErrIsolation, "prefix AFGRANT1|READY": ErrIsolation, "AFGRANT1|READY\nAFGRANT1|DENIED": ErrIsolation, "AFGRANT1|REVOKED": ErrIsolation, "AFGRANT1|STALE": ErrGrantStale, "AFGRANT1|UNSUPPORTED": ErrGrantUnsupported, "AFGRANT1|LOCKED": ErrGrantLocked} {
		if got := grantResult(input, "AFGRANT1|READY"); got != want {
			t.Fatalf("%q: got %v, want %v", input, got, want)
		}
	}
}

// TestShortStream checks every waiter sees a premature end, even after a clean decoder flush.
func TestShortStream(t *testing.T) {
	s := &Session{doneCh: make(chan struct{}), lastErr: io.EOF, stats: SessionStats{FramesDecoded: 1}}
	close(s.doneCh)
	for range 2 {
		if _, err := s.WaitDecoded(2, time.Second); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("short stream returned %v", err)
		}
	}
	if _, err := s.WaitDecoded(1, time.Second); err != nil {
		t.Fatal(err)
	}
}

// TestWindowReceiptPolicy keeps the two backends distinct even if a transport sends stale data.
func TestWindowReceiptPolicy(t *testing.T) {
	const gen = "0123456789abcdef"
	const basic = "AFAPP2|" + gen + "|basic|44|0|interactive|stream|ok"
	for _, tc := range []struct {
		line  string
		allow bool
		want  error
	}{
		{basic, false, ErrIsolation}, {basic, true, nil}, {"AFAPP2|" + gen + "|locked", true, ErrGrantLocked},
		{"AFAPP2|" + gen + "|vdm|44|0|isolated|stream|ok", true, ErrIsolation},
		{"AFAPP2|" + gen + "|basic|44|0|isolated|stream|ok", true, ErrIsolation},
		{"AFAPP2|" + gen + "|basic|43|0|interactive|stream|ok", true, ErrIsolation},
		{"AFAPP2|0123456789abcdee|basic|44|0|interactive|stream|ok", true, ErrIsolation},
	} {
		client, server := net.Pipe()
		cfg := LaunchConfig{Generation: gen, AppReceipt: tc.line, DisplayID: 44, AllowInteractive: tc.allow, NewDisplay: "640x1120/220", StartAppPackage: "fixture.test"}
		s := &Session{cfg: cfg, ctrlConn: client, doneCh: make(chan struct{}), vdReadyCh: make(chan struct{})}
		got := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(server); got <- b }()
		err := s.launchApp()
		client.Close()
		data := <-got
		server.Close()
		if err != tc.want || (len(data) > 0) != (tc.want == nil) || (s.BasicGeneration() == gen) != (tc.want == nil) {
			t.Fatalf("bad disposition %q %v", tc.line, err)
		}
	}
}

// TestLaunchRequiresReceipt verifies no control bytes precede the authoritative child receipt.
func TestLaunchRequiresReceipt(t *testing.T) {
	for _, ok := range []bool{false, true} {
		client, server := net.Pipe()
		cfg := LaunchConfig{Generation: "0123456789abcdef", NewDisplay: "640x1120/220", StartAppPackage: "example.calculator", receipt: make(chan string, 1)}
		sess := &Session{cfg: cfg, ctrlConn: client, doneCh: make(chan struct{}), vdReadyCh: make(chan struct{})}
		result := make(chan error, 1)
		go func() { result <- sess.launchApp() }()
		if err := sess.InjectText("test"); err == nil {
			t.Fatal("accepted input before verification")
		}
		w := serverLogWriter{receipt: cfg.receipt}
		_, _ = w.Write([]byte("New display: 640x1120/220 (id=37)\nAFAPP2|0123456789abcdef|vdm|46|"))
		if ok {
			_, _ = w.Write([]byte("3|isolated|stream|ok\r\n"))
		} else {
			_, _ = w.Write([]byte("0|shared|stream|ok\r\n"))
		}
		_ = server.SetReadDeadline(time.Now().Add(2 * time.Second))
		want := EncodeStartApp(cfg.StartAppPackage)
		if ok {
			got := make([]byte, len(want))
			if _, err := io.ReadFull(server, got); err != nil || !bytes.Equal(got, want) || sess.VirtualDisplayID() != 46 {
				t.Fatal("invalid launch", err)
			}
		}
		if err := <-result; (err == nil) != ok {
			t.Fatalf("receipt accepted=%v, err=%v", ok, err)
		}
		if sess.SendControl(want) == nil || sess.SetDisplayPower(false) == nil {
			t.Fatal("permitted second launch or panel power")
		}
		client.Close()
		remaining, _ := io.ReadAll(server)
		server.Close()
		if len(remaining) > 0 {
			t.Fatal("unexpected input")
		}
	}
}

// TestAudioLoopDisabledStreamClosesCleanly verifies that when the app-only server disables audio
// (0x00000000, e.g. on Android 11/12 where per-app AudioPolicy routing is unavailable), audioLoop
// closes the audio channel cleanly without invoking OnAudioPCM or disrupting the session.
func TestAudioLoopDisabledStreamClosesCleanly(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()

	var pcmCalls atomic.Int32
	s := &Session{
		cfg: LaunchConfig{
			OnAudioPCM: func([]byte) { pcmCalls.Add(1) },
		},
		audioConn: client,
		doneCh:    make(chan struct{}),
		vdReadyCh: make(chan struct{}),
	}
	done := make(chan struct{})
	go func() {
		s.audioLoop()
		close(done)
	}()

	var disabled [4]byte
	binary.BigEndian.PutUint32(disabled[:], 0)
	if _, err := server.Write(disabled[:]); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("audioLoop did not exit on disabled codec marker")
	}
	if pcmCalls.Load() != 0 {
		t.Fatalf("OnAudioPCM called %d times for disabled stream", pcmCalls.Load())
	}
}

// TestLiveIsolatedAppAudio verifies on an attached Android 13+ device that independent app windows
// register a per-UID loopback AudioPolicy (leaving other apps on speaker/Bluetooth), support
// concurrent app windows with disjoint UID rules, and unregister all mixes cleanly on close.
//
// Run with ANDROFUSE_LIVE_SERIAL=<adb serial> (or ANDROFUSE_LIVE_DEVICE=1).
func TestLiveIsolatedAppAudio(t *testing.T) {
	serial := os.Getenv("ANDROFUSE_LIVE_SERIAL")
	if serial == "" && os.Getenv("ANDROFUSE_LIVE_DEVICE") != "1" {
		t.Skip("set ANDROFUSE_LIVE_SERIAL=<adb serial> or ANDROFUSE_LIVE_DEVICE=1 to run live app audio isolation test")
	}
	libPath, err := filepath.Abs(filepath.Join("..", "..", "core", "target", "debug", core.LibraryName()))
	if err != nil {
		t.Fatal(err)
	}
	lib, err := core.Open(libPath)
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer lib.Stop()
	if _, err := lib.Start(core.Config{Version: "0.0.0", StateDir: t.TempDir(), Profile: "app-audio"}); err != nil {
		t.Fatal(err)
	}
	client, err := adb.FindClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if serial == "" {
		devs, err := client.Devices(ctx)
		if err != nil || len(devs) == 0 {
			t.Fatalf("no ADB device found: devs=%+v err=%v", devs, err)
		}
		serial = devs[0].Serial
	}

	pkgUID := func(pkg string) int {
		out, err := client.Shell(ctx, serial, "pm list packages -U --user 0 "+pkg)
		if err != nil {
			t.Fatalf("query uid for %s: %v", pkg, err)
		}
		re := regexp.MustCompile(`package:` + regexp.QuoteMeta(pkg) + `\s+uid:(\d+)`)
		m := re.FindStringSubmatch(out)
		if m == nil {
			t.Skipf("package %s not installed on device (%q)", pkg, strings.TrimSpace(out))
		}
		uid, _ := strconv.Atoi(m[1])
		return uid
	}
	dumpPolicy := func() string {
		out, err := client.Shell(ctx, serial, "dumpsys media.audio_policy")
		if err != nil {
			t.Fatalf("dumpsys media.audio_policy: %v", err)
		}
		return out
	}
	hasUIDLoopbackMix := func(dump string, uid int) (string, bool) {
		needle := "RULE_MATCH_UID"
		uidStr := strconv.Itoa(uid)
		lines := strings.Split(dump, "\n")
		for i, line := range lines {
			if strings.Contains(line, needle) && strings.Contains(line, uidStr) {
				// Confirm surrounding mix block uses LOOP_BACK (not LOOP_BACK_RENDER or global submix).
				start := max(0, i-10)
				end := min(len(lines), i+6)
				block := strings.Join(lines[start:end], "\n")
				if strings.Contains(block, "LOOP_BACK") && !strings.Contains(block, "LOOP_BACK_RENDER") {
					return block, true
				}
			}
		}
		return "", false
	}

	chromePkg := "com.android.chrome"
	clockPkg := "com.sec.android.app.clockpackage"
	chromeUID := pkgUID(chromePkg)
	clockUID := pkgUID(clockPkg)
	t.Logf("probed UIDs: %s=%d %s=%d", chromePkg, chromeUID, clockPkg, clockUID)
	before := dumpPolicy()
	if _, ok := hasUIDLoopbackMix(before, chromeUID); ok {
		t.Fatalf("unexpected preexisting UID mix for %d", chromeUID)
	}

	store, err := lease.Open(filepath.Join(t.TempDir(), "leases.json"))
	if err != nil {
		t.Fatal(err)
	}
	openApp := func(id, pkg string) *Session {
		s, err := StartADB(ctx, client, lib, store, LaunchConfig{
			SessionID:             id,
			Serial:                serial,
			NewDisplay:            "640x1120/220",
			FlexDisplay:           true,
			HideSystemDecorations: true,
			StartAppPackage:       pkg,
			AllowInteractive:      true,
			MaxFPS:                30,
			Audio:                 true,
			InitialWidth:          640,
			InitialHeight:         1120,
			OnAudioPCM:            func([]byte) {},
		})
		if err != nil {
			t.Fatalf("StartADB(%s): %v", pkg, err)
		}
		return s
	}

	s1 := openApp("live-audio-chrome", chromePkg)
	defer s1.Close()
	if st, err := s1.WaitDecoded(1, 10*time.Second); err != nil {
		t.Fatalf("chrome WaitDecoded: %v (%+v)", err, st)
	}

	// Wait briefly for the per-UID AudioPolicy to appear after AppDisplay.ready().
	var d1, b1 string
	var ok1 bool
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d1 = dumpPolicy()
		if b1, ok1 = hasUIDLoopbackMix(d1, chromeUID); ok1 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !ok1 {
		t.Fatalf("expected RULE_MATCH_UID(%d) LOOP_BACK policy mix while Chrome window is active", chromeUID)
	}
	t.Logf("verified Chrome per-UID AudioPolicy mix:\n%s", b1)
	if strings.Contains(d1, "RULE_MATCH_ATTRIBUTE_USAGE") && !strings.Contains(before, "RULE_MATCH_ATTRIBUTE_USAGE") {
		t.Fatalf("unexpected global usage-matching AudioPolicy mix registered")
	}

	// Open a second independent app window simultaneously and verify disjoint per-UID AudioPolicies.
	s2 := openApp("live-audio-clock", clockPkg)
	defer s2.Close()
	if st, err := s2.WaitDecoded(1, 10*time.Second); err != nil {
		t.Fatalf("clock WaitDecoded: %v (%+v)", err, st)
	}
	var d2 string
	var ok2a, ok2b bool
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d2 = dumpPolicy()
		_, ok2a = hasUIDLoopbackMix(d2, chromeUID)
		_, ok2b = hasUIDLoopbackMix(d2, clockUID)
		if ok2a && ok2b {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !ok2a || !ok2b {
		t.Fatalf("expected concurrent RULE_MATCH_UID mixes for both %d and %d", chromeUID, clockUID)
	}

	closeStart := time.Now()
	s2.Close()
	s1.Close()
	closeElapsed := time.Since(closeStart)
	t.Logf("closed both isolated app windows in %v", closeElapsed)

	deadline = time.Now().Add(5 * time.Second)
	var after string
	var leak1, leak2 bool
	for time.Now().Before(deadline) {
		after = dumpPolicy()
		_, leak1 = hasUIDLoopbackMix(after, chromeUID)
		_, leak2 = hasUIDLoopbackMix(after, clockUID)
		if !leak1 && !leak2 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if leak1 || leak2 {
		t.Fatalf("leaked AudioPolicy mix after close (chrome=%v clock=%v)", leak1, leak2)
	}
	if rem := store.List(); len(rem) != 0 {
		t.Fatalf("expected zero residual leases after close, got %+v", rem)
	}
}
