package companion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSanitizeFileNameAndToken(t *testing.T) {
	tok, err := GeneratePairingToken()
	if err != nil || len(tok) != 32 {
		t.Fatalf("GeneratePairingToken = %q (len=%d) err=%v", tok, len(tok), err)
	}
	if got := SanitizeClientName("AndroFuse\r\n · \x00Bad\tPC"); got != "AndroFuse · Bad PC" {
		t.Fatalf("SanitizeClientName = %q", got)
	}
	if len([]rune(SanitizeClientName(strings.Repeat("X", 80)))) != 64 {
		t.Fatalf("SanitizeClientName exceeded 64 runes")
	}
	if SanitizeComputerID("af-pc-01_test:ok") == "" || SanitizeComputerID("bad/id") != "" {
		t.Fatalf("unexpected SanitizeComputerID behavior")
	}
	if _, err := SanitizeFileName("../secret.txt"); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	if _, err := SanitizeFileName("dir/file.apk"); err == nil {
		t.Fatal("expected slash path to be rejected")
	}
	got, err := SanitizeFileName("notes.txt")
	if err != nil || got != "notes.txt" {
		t.Fatalf("SanitizeFileName(notes.txt) = %q err=%v", got, err)
	}
}

func TestTLSCompanionAuthAndP1Roundtrip(t *testing.T) {
	perms := Permissions{
		Telemetry:     true,
		Clipboard:     true,
		Notifications: false, // Intentionally disabled first to verify INV-09 permission gate
		FileTransfer:  true,
		AppContinuity: true,
		DisplayGuard:  true,
		ADBBeacon:     true,
		ScreenShare:   true,
	}
	var gotClip ClipboardMessage
	srv, err := NewServer("PAIR8888", "SM-F971U1", "17", 37, Handler{
		GetPermissions: func() Permissions { return perms },
		GetStatus: func() DeviceStatus {
			return DeviceStatus{
				BatteryPct:        87,
				Charging:          true,
				TempC:             34.5,
				NetworkType:       "wifi",
				ForegroundPackage: "com.android.chrome",
				WirelessADBPort:   41235,
				Timestamp:         time.Now().Unix(),
			}
		},
		OnClipboard: func(m ClipboardMessage) error {
			gotClip = m
			return nil
		},
		OnNotificationReply: func(rep NotificationReply) error {
			if rep.ID != "n1" || rep.ReplyText != "ok" {
				return errors.New("unexpected reply")
			}
			return nil
		},
		OnAppContinuity: func(req AppContinuityRequest) (AppContinuityResponse, error) {
			return AppContinuityResponse{OK: true, Package: "com.android.chrome", Message: req.Action}, nil
		},
		OnFilePush: func(name string, data []byte, shaHex string) (FilePushResponse, error) {
			return FilePushResponse{SavedPath: "/sdcard/Download/" + name, SHA256: shaHex, BytesWritten: int64(len(data))}, nil
		},
		OnDisplayGuard: func(_ DisplayGuardRequest) (DisplayGuardResponse, error) {
			return DisplayGuardResponse{CleanedCount: 1, Message: "cleaned residual overlay"}, nil
		},
		OnListApps: func(req AppListRequest) ([]DaemonAppEntry, error) {
			if len(req.KnownIcons) > 0 && req.KnownIcons[0] == "com.whatsapp" {
				return []DaemonAppEntry{{Package: "com.whatsapp", Label: "WhatsApp", Resizeable: true}}, nil
			}
			return []DaemonAppEntry{{Package: "com.whatsapp", Label: "WhatsApp", Resizeable: true, IconB64: "iVBORw0KGgo="}}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()

	callCtx, callCancel := context.WithTimeout(ctx, 5*time.Second)
	defer callCancel()

	if _, err := Dial(callCtx, srv.Addr(), "WRONGTKN", srv.Fingerprint()); err == nil {
		t.Fatal("expected invalid token to be rejected")
	}
	if _, err := Dial(callCtx, srv.Addr(), "PAIR8888", "00:11:22"); err == nil {
		t.Fatal("expected mismatched cert fingerprint to be rejected")
	}

	c, err := Dial(callCtx, srv.Addr(), "PAIR8888", srv.Fingerprint())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()

	if c.PeerInfo().DeviceModel != "SM-F971U1" || c.PeerInfo().SDKInt != 37 {
		t.Fatalf("unexpected PeerInfo: %+v", c.PeerInfo())
	}
	st, err := c.GetStatus(callCtx)
	if err != nil || st.BatteryPct != 87 || st.WirelessADBPort != 41235 || st.ForegroundPackage != "com.android.chrome" {
		t.Fatalf("unexpected GetStatus: %+v err=%v", st, err)
	}
	if err := c.SendClipboard(callCtx, 7, "hello from windows"); err != nil || gotClip.Text != "hello from windows" {
		t.Fatalf("SendClipboard mismatch: got=%+v err=%v", gotClip, err)
	}
	if err := c.ReplyNotification(callCtx, "n1", "ok"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected notification reply disabled when permission off, got %v", err)
	}
	perms.Notifications = true
	if err := c.ReplyNotification(callCtx, "n1", "ok"); err != nil {
		t.Fatalf("ReplyNotification after opt-in: %v", err)
	}
	cont, err := c.RequestContinuity(callCtx, "handoff_to_pc", "")
	if err != nil || !cont.OK || cont.Package != "com.android.chrome" {
		t.Fatalf("RequestContinuity: %+v err=%v", cont, err)
	}
	apps, err := c.ListApps(callCtx)
	if err != nil || len(apps) != 1 || apps[0].Package != "com.whatsapp" || apps[0].IconB64 == "" {
		t.Fatalf("ListApps: %+v err=%v", apps, err)
	}
	cachedApps, err := c.ListAppsWithKnown(callCtx, []string{"com.whatsapp"})
	if err != nil || len(cachedApps) != 1 || cachedApps[0].IconB64 != "" {
		t.Fatalf("ListAppsWithKnown: %+v err=%v", cachedApps, err)
	}
	payload := []byte("androfuse-p1-file-transfer")
	fRes, err := c.PushFile(callCtx, "sample.txt", payload)
	wantSum := sha256.Sum256(payload)
	if err != nil || fRes.SHA256 != hex.EncodeToString(wantSum[:]) || fRes.BytesWritten != int64(len(payload)) {
		t.Fatalf("PushFile: %+v err=%v", fRes, err)
	}
	guard, err := c.RunDisplayGuard(callCtx)
	if err != nil || guard.CleanedCount != 1 {
		t.Fatalf("RunDisplayGuard: %+v err=%v", guard, err)
	}
}

// TestADBPairingAndMeshJoin checks the adb pairing path end to end over loopback: the phone's
// answer gates the token, a declined request gets nothing, and an authenticated desktop can hand
// over its mesh.
func TestADBPairingAndMeshJoin(t *testing.T) {
	allow := true
	var asked PairRequest
	var joined MeshJoinRequest
	srv, err := NewServer("PAIRADB1", "SM-F971U1", "17", 37, Handler{
		GetPermissions: func() Permissions { return DefaultPermissions() },
		OnPairRequest: func(r PairRequest) bool {
			asked = r
			return allow
		},
		OnMeshJoin: func(r MeshJoinRequest) (MeshJoinResponse, error) {
			joined = r
			return MeshJoinResponse{Running: true}, nil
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

	res, err := RequestPairing(ctx, srv.Addr(), "Desk", "123456")
	if err != nil {
		t.Fatalf("RequestPairing: %v", err)
	}
	if res.Token != "PAIRADB1" || res.CertFingerprint != srv.Fingerprint() || asked.Code != "123456" || asked.ClientName != "Desk" {
		t.Fatalf("pairing result %+v asked %+v", res, asked)
	}

	allow = false
	if _, err := RequestPairing(ctx, srv.Addr(), "Desk", "654321"); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("declined pairing must fail, got %v", err)
	}

	c, err := Dial(ctx, srv.Addr(), res.Token, res.CertFingerprint)
	if err != nil {
		t.Fatalf("Dial with paired token: %v", err)
	}
	defer c.Close()
	jr, err := c.JoinMesh(ctx, MeshJoinRequest{NetworkName: "home", NetworkSecret: "s3cret", Peers: []string{"tcp://relay:11010"}})
	if err != nil || !jr.Running || joined.NetworkName != "home" || joined.NetworkSecret != "s3cret" {
		t.Fatalf("JoinMesh = %+v, %v; handler got %+v", jr, err, joined)
	}
}

// TestComputerIdentityCompatibility keeps older computer names but rejects conflicting IDs.
func TestComputerIdentityCompatibility(t *testing.T) {
	const id = "0123456789abcdef"
	if !compatibleComputerIDs("fixture-pc", id) || !compatibleComputerIDs(id, "") || !compatibleComputerIDs("0123 4567 89ab cdef", id) || compatibleComputerIDs(id, "0123456789abcdee") {
		t.Fatal("computer identity compatibility mismatch")
	}
}

// TestForwardGuardTracksTLSLifetime protects streams even after Client hands off the socket.
func TestForwardGuardTracksTLSLifetime(t *testing.T) {
	srv, err := NewServer("fixture-token", "fixture", "17", 37, Handler{})
	if err != nil {
		t.Fatal(err)
	}
	if err = srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	c, err := Dial(ctx, srv.Addr(), "fixture-token", srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	if release := ReserveIdleForwards([]string{srv.Addr()}); release != nil {
		release()
		t.Fatal("active socket allowed restart")
	}
	_ = c.hijackConn().Close()
	release := ReserveIdleForwards([]string{srv.Addr()})
	if release == nil {
		t.Fatal("closed socket still busy")
	}
	defer release()
	if c, err := Dial(ctx, srv.Addr(), "fixture-token", srv.Fingerprint()); err == nil {
		c.Close()
		t.Fatal("dial entered during restart")
	}
}

// TestTunnelReachesOnlyTheWirelessDebuggingPort checks that ServeTunnels pipes bytes to the port
// the phone allows, and that another port or a phone without the permission is refused.
func TestTunnelReachesOnlyTheWirelessDebuggingPort(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); c.Close() }()
		}
	}()
	adbPort := echo.Addr().(*net.TCPAddr).Port
	perms := Permissions{ADBBeacon: true}
	const token = "fixture-tunnel"
	srv, err := NewServer(token, "Pixel", "16", 36, Handler{
		GetPermissions: func() Permissions { return perms },
		OnTunnel: func(port int) (net.Conn, error) {
			if port != adbPort {
				return nil, fmt.Errorf("port %d is not Wireless debugging", port)
			}
			return net.Dial("tcp", echo.Addr().String())
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx) }()
	defer srv.Close()

	if addr, err := ServeTunnels(ctx, srv.Addr(), "fixture-invalid", srv.Fingerprint(), adbPort); err == nil || addr != "" {
		t.Fatal("published tunnel before application authentication")
	}
	if addr, err := ServeTunnels(ctx, srv.Addr(), token, srv.Fingerprint(), adbPort+1); err == nil || addr != "" {
		t.Fatal("published tunnel before remote port approval")
	}
	tunnelCtx, stopTunnel := context.WithCancel(ctx)
	defer stopTunnel()
	local, err := ServeTunnels(tunnelCtx, srv.Addr(), token, srv.Fingerprint(), adbPort)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", local)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte("CNXN")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "CNXN" {
		t.Fatalf("tunnel echo = %q, %v", buf, err)
	}
	stopTunnel()
	if _, err := c.Read(buf); err == nil || os.IsTimeout(err) {
		t.Fatal("canceled tunnel left an idle stream open")
	}

	if _, err := DialTunnel(ctx, srv.Addr(), token, srv.Fingerprint(), adbPort+1); err == nil {
		t.Fatal("a port other than Wireless debugging must be refused")
	}
	perms.ADBBeacon = false
	if _, err := DialTunnel(ctx, srv.Addr(), token, srv.Fingerprint(), adbPort); err == nil {
		t.Fatal("a tunnel without the port helper permission must be refused")
	}
}

func TestPairingSASAndMITMRejection(t *testing.T) {
	allow := true
	var asked PairRequest
	calls := 0
	srv, err := NewServer("", "SM-F971U1", "17", 37, Handler{
		OnPairRequest: func(r PairRequest) bool {
			calls++
			asked = r
			return allow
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

	var clientSAS string
	res, err := RequestPairingSAS(ctx, srv.Addr(), "Desk\nEvil\x07Name", func(code string) {
		clientSAS = code
	})
	if err != nil {
		t.Fatalf("RequestPairingSAS: %v", err)
	}
	if !ValidPairCode(clientSAS) || !asked.UseSAS || !asked.ScreenOff || asked.Code != clientSAS || asked.ClientName != "Desk EvilName" || len(res.Token) != 32 {
		t.Fatalf("unexpected SAS pairing result: sas=%q asked=%+v tokenLen=%d", clientSAS, asked, len(res.Token))
	}

	// Simulate an active TLS MITM sending a mismatched SAS code with UseSAS=true.
	var peerDER []byte
	dialer := &tls.Dialer{Config: &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // test validates MITM SAS mismatch behavior
		VerifyConnection: func(cs tls.ConnectionState) error {
			peerDER = cs.PeerCertificates[0].Raw
			return nil
		},
	}}
	raw, err := dialer.DialContext(ctx, "tcp", srv.Addr())
	if err != nil {
		t.Fatalf("raw TLS dial: %v", err)
	}
	tconn := raw.(*tls.Conn)
	realSAS, err := DerivePairSAS(tconn.ConnectionState(), peerDER)
	if err != nil {
		tconn.Close()
		t.Fatal(err)
	}
	wrongSAS := "000000"
	if realSAS == wrongSAS {
		wrongSAS = "111111"
	}
	payload, _ := json.Marshal(PairRequest{ClientName: "MitM", Code: wrongSAS, UseSAS: true})
	_ = json.NewEncoder(tconn).Encode(Envelope{ID: "m1", Type: "pair.request", Payload: payload})
	var env Envelope
	_ = json.NewDecoder(tconn).Decode(&env)
	tconn.Close()
	if !strings.Contains(env.Error, "mismatch") || calls != 1 {
		t.Fatalf("expected TLS session mismatch before OnPairRequest, got env=%+v calls=%d", env, calls)
	}

	// Two declined requests must activate cooldown and reject the third immediately.
	allow = false
	if _, err := RequestPairingSAS(ctx, srv.Addr(), "Desk", nil); err == nil {
		t.Fatal("expected declined pairing to fail")
	}
	if _, err := RequestPairingSAS(ctx, srv.Addr(), "Desk", nil); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("expected cooldown after repeated pairing failures, got %v", err)
	}
}

func TestPreAuthLineLimitAndAuthRateLimit(t *testing.T) {
	srv, err := NewServer("RATELIMIT", "Pixel", "16", 36, Handler{})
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

	// Oversized pre-auth payload (> 8 KiB) must be dropped cleanly before buffering 24 MiB.
	dialer := &tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true}}
	oversizedConn, err := dialer.DialContext(ctx, "tcp", srv.Addr())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = oversizedConn.Write([]byte(`{"type":"auth","padding":"` + strings.Repeat("a", maxPreAuthLineBytes+512) + `"}` + "\n"))
	var eofBuf [16]byte
	_ = oversizedConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, rErr := oversizedConn.Read(eofBuf[:]); rErr == nil {
		oversizedConn.Close()
		t.Fatal("expected server to close connection on oversized pre-auth frame")
	}
	oversizedConn.Close()

	// Five bad auth attempts trigger rate limiting on the sixth.
	for range 5 {
		if _, err := Dial(ctx, srv.Addr(), "BADTKN00", srv.Fingerprint()); err == nil {
			t.Fatal("expected invalid token failure")
		}
	}
	if _, err := Dial(ctx, srv.Addr(), "RATELIMIT", srv.Fingerprint()); err == nil || !strings.Contains(err.Error(), "too many authentication failures") {
		t.Fatalf("expected IP rate limit error on 6th attempt, got %v", err)
	}
}

func TestScreenShareGatesDaemonAndAppsAndCtrlOwnership(t *testing.T) {
	perms := Permissions{
		Telemetry:   true,
		ADBBeacon:   false,
		ScreenShare: false,
	}
	tokA := "tokA-owner-0001" //gitleaks:allow
	tokB := "tokB-other-0002" //gitleaks:allow
	srv, err := NewServer("", "SM-F971U1", "17", 37, Handler{
		GetPermissions: func() Permissions { return perms },
		GetStatus: func() DeviceStatus {
			return DeviceStatus{
				BatteryPct:          80,
				NetworkType:         "wifi",
				WifiIPv4:            "192.168.1.50",
				WirelessADBPort:     41235,
				WirelessADBPairPort: 42345,
			}
		},
		CheckToken: func(req AuthRequest) bool {
			return req.Token == tokA || req.Token == tokB
		},
		OnListApps: func(_ AppListRequest) ([]DaemonAppEntry, error) {
			return []DaemonAppEntry{{Package: "com.example.app", Label: "App"}}, nil
		},
		OnDaemonStream: func(_ DaemonStreamRequest) (DaemonStream, error) {
			va, vb := net.Pipe()
			ca, cb := net.Pipe()
			// The session lasts while its video stream is open.
			go func() { _, _ = va.Write([]byte("VID")) }()
			return DaemonStream{SessionID: "sess1234", Video: vb, Ctrl: cb, Close: func() { _ = ca.Close(); _ = va.Close() }}, nil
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

	cA, err := Dial(ctx, srv.Addr(), tokA, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer cA.Close()

	st, err := cA.GetStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.WirelessADBPort != 0 || st.WirelessADBPairPort != 0 || st.WifiIPv4 != "" {
		t.Fatalf("expected wireless ADB fields scrubbed when ADBBeacon=false, got %+v", st)
	}
	if _, err := cA.ListApps(ctx); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected apps.list gated by ScreenShare, got %v", err)
	}
	if _, err := DialDaemonStream(ctx, srv.Addr(), tokA, srv.Fingerprint(), DaemonStreamRequest{}); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected daemon.open gated by ScreenShare, got %v", err)
	}

	// Now enable ScreenShare and test pendingCtrl owner verification between tokA and tokB.
	perms.ScreenShare = true
	vc, err := Dial(ctx, srv.Addr(), tokA, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer vc.Close()
	var openRes DaemonStreamResponse
	if err := vc.call(ctx, "daemon.open", DaemonStreamRequest{Control: true}, &openRes); err != nil {
		t.Fatal(err)
	}

	cB, err := Dial(ctx, srv.Addr(), tokB, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer cB.Close()
	if err := cB.call(ctx, "daemon.ctrl", DaemonCtrlRequest{SessionID: openRes.SessionID}, nil); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected other paired token to be rejected from attaching daemon.ctrl, got %v", err)
	}

	// Original owner tokA must still succeed on the pending session.
	ccA, err := Dial(ctx, srv.Addr(), tokA, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer ccA.Close()
	if err := ccA.call(ctx, "daemon.ctrl", DaemonCtrlRequest{SessionID: openRes.SessionID}, nil); err != nil {
		t.Fatalf("expected rightful owner tokA to attach daemon.ctrl after hijack attempt, got %v", err)
	}
}

// TestScreenCapabilitiesWithoutTelemetry verifies that screen access never implies telemetry access.
func TestScreenCapabilitiesWithoutTelemetry(t *testing.T) {
	srv, err := NewServer("fixture-phone", "fixture", "17", 37, Handler{
		GetPermissions: func() Permissions { return Permissions{ScreenShare: true, ADBBeacon: true} },
		GetStatus: func() DeviceStatus {
			return DeviceStatus{BatteryPct: 74, TempC: 33, WifiIPv4: "192.0.2.15", WirelessDebugOn: true, ForegroundPackage: "fixture.app", ScreenShareAllowed: true, DaemonReady: true, DaemonProto: DaemonProtoWindows}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := srv.dispatch(Envelope{ID: "fixture", Type: "status.get"})
	var st DeviceStatus
	if err = json.Unmarshal(resp.Payload, &st); err != nil {
		t.Fatal(err)
	}
	if !st.DaemonReady || !st.ScreenShareAllowed || st.DaemonProto != DaemonProtoWindows || st.BatteryPct != -1 || st.TempC != 0 || st.WifiIPv4 != "" || st.WirelessDebugOn || st.ForegroundPackage != "" {
		t.Fatal("screen or privacy boundary changed")
	}
}

// TestCancelPairing invalidates the phone prompt when the desktop cancels its pending TLS request.
func TestCancelPairing(t *testing.T) {
	shown := make(chan struct{})
	dismissed := make(chan struct{})
	var issued atomic.Bool
	srv, err := NewServer("fixture-pair", "fixture", "17", 37, Handler{
		OnPairRequest: func(req PairRequest) bool { close(shown); <-req.Disconnected; close(dismissed); return false },
		IssueToken:    func(PairRequest) (string, error) { issued.Store(true); return "", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go srv.Serve(ctx)
	defer srv.Close()
	request, abort := context.WithCancel(ctx)
	defer abort()
	result := make(chan error, 1)
	go func() { _, err := RequestPairingSAS(request, srv.Addr(), "fixture-pc", nil); result <- err }()
	select {
	case <-shown:
		abort()
	case <-ctx.Done():
		t.Fatal("no pairing prompt")
	}
	select {
	case <-dismissed:
	case <-ctx.Done():
		t.Fatal("cancel did not dismiss phone prompt")
	}
	if <-result == nil || issued.Load() {
		t.Fatal("abandoned pairing was authorized")
	}
}

// TestTrayScreenActions checks TLS delivery, permission changes during capture, and truncated PNG data.
func TestTrayScreenActions(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	var allowed, revoke, truncate atomic.Bool
	var sleeps, captures atomic.Int32
	srv, err := NewServer("fixture-tray", "fixture", "17", 37, Handler{
		GetPermissions: func() Permissions { return Permissions{ScreenShare: allowed.Load()} },
		SleepScreen:    func() bool { sleeps.Add(1); return true },
		CaptureScreen: func() ([]byte, error) {
			captures.Add(1)
			if revoke.Load() {
				allowed.Store(false)
			}
			if truncate.Load() {
				return picture.Bytes()[:10], nil
			}
			return picture.Bytes(), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = srv.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	go srv.Serve(ctx)
	defer srv.Close()
	c, err := Dial(ctx, srv.Addr(), "fixture-tray", srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = c.CaptureScreen(ctx); err == nil || c.SleepScreen(ctx) == nil || sleeps.Load() != 0 || captures.Load() != 0 {
		t.Fatal("actions available without screen permission")
	}
	allowed.Store(true)
	if out, err := c.CaptureScreen(ctx); err != nil || !bytes.Equal(out, picture.Bytes()) || c.SleepScreen(ctx) != nil || sleeps.Load() != 1 {
		t.Fatal("authorized tray actions failed", err)
	}
	truncate.Store(true)
	if _, err = c.CaptureScreen(ctx); err == nil {
		t.Fatal("truncated screenshot accepted")
	}
	truncate.Store(false)
	revoke.Store(true)
	if _, err = c.CaptureScreen(ctx); err == nil || c.SleepScreen(ctx) == nil || sleeps.Load() != 1 {
		t.Fatal("access persisted after revocation")
	}
}

// TestDaemonStreamsAudioFileAndWirelessOff opens a session with control and audio on the same
// connection the status came over, streams a file to the daemon handler with its SHA-256 checked,
// and asks for Wireless debugging off and a parked DeX to go.
func TestDaemonStreamsAudioFileAndWirelessOff(t *testing.T) {
	tok, _ := GeneratePairingToken()
	var (
		mu                             sync.Mutex
		gotFile                        []byte
		gotKind                        string
		dropped                        string
		resizedToken                   string
		resizedW, resizedH, resizedDPI int
		offAsked                       bool
	)
	srv, err := NewServer(tok, "Pixel", "16", 36, Handler{
		GetPermissions: func() Permissions { return Permissions{Telemetry: true, ScreenShare: true} },
		GetStatus:      func() DeviceStatus { return DeviceStatus{DaemonReady: true, DaemonProto: DaemonProtoAV} },
		OnDaemonStream: func(req DaemonStreamRequest) (DaemonStream, error) {
			if !req.Audio || !req.Control {
				return DaemonStream{}, errors.New("expected audio and control")
			}
			vPhone, vSrv := net.Pipe()
			cPhone, cSrv := net.Pipe()
			aPhone, aSrv := net.Pipe()
			go func() { _, _ = vPhone.Write([]byte("VID")) }()
			go func() { _, _ = aPhone.Write([]byte("AUD")); _ = aPhone.Close() }()
			go func() {
				buf := make([]byte, 4)
				n, _ := io.ReadFull(cPhone, buf)
				_, _ = cPhone.Write(buf[:n])
				_ = cPhone.Close()
			}()
			return DaemonStream{SessionID: "sessabcd", Video: vSrv, Ctrl: cSrv, Audio: aSrv, DisplayID: 7, Close: func() { _ = vPhone.Close() }, DexToken: "0123456789abcdef"}, nil
		},
		OnDaemonFile: func(req DaemonFileRequest, r io.Reader) error {
			b, err := io.ReadAll(r)
			mu.Lock()
			gotFile, gotKind = b, req.Kind
			mu.Unlock()
			return err
		},
		OnDaemonDropDeX: func(token string) { mu.Lock(); dropped = token; mu.Unlock() },
		OnDaemonResizeDeX: func(token string, w, h, dpi int) bool {
			mu.Lock()
			resizedToken, resizedW, resizedH, resizedDPI = token, w, h, dpi
			mu.Unlock()
			return true
		},
		OnWirelessDebugOff: func() bool { mu.Lock(); offAsked = true; mu.Unlock(); return true },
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

	c, err := Dial(ctx, srv.Addr(), tok, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetStatus(ctx); err != nil {
		t.Fatal(err)
	}
	ds, err := OpenDaemonStream(ctx, c, srv.Addr(), tok, srv.Fingerprint(), DaemonStreamRequest{Control: true, Audio: true})
	if err != nil {
		t.Fatal(err)
	}
	if ds.DisplayID != 7 || ds.DexToken != "0123456789abcdef" || ds.Ctrl == nil || ds.Audio == nil {
		t.Fatalf("unexpected streams %+v", ds)
	}
	for name, conn := range map[string]net.Conn{"VID": ds.Video, "AUD": ds.Audio} {
		got := make([]byte, 3)
		if _, err := io.ReadFull(conn, got); err != nil || string(got) != name {
			t.Fatalf("%s stream carried %q", name, got)
		}
	}
	if _, err := ds.Ctrl.Write([]byte("PING")); err != nil {
		t.Fatal(err)
	}
	echo := make([]byte, 4)
	if _, err := io.ReadFull(ds.Ctrl, echo); err != nil || string(echo) != "PING" {
		t.Fatalf("control stream echo %q, %v", echo, err)
	}

	payload := bytes.Repeat([]byte("apk-fixture"), 50_000)
	fc, err := Dial(ctx, srv.Addr(), tok, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	if err := fc.SendDaemonFile(ctx, "apk", payload); err != nil {
		t.Fatal(err)
	}
	_ = fc.Close()
	mu.Lock()
	if gotKind != "apk" || !bytes.Equal(gotFile, payload) {
		t.Fatalf("daemon file kind %q, %d bytes", gotKind, len(gotFile))
	}
	mu.Unlock()

	oc, err := Dial(ctx, srv.Addr(), tok, srv.Fingerprint())
	if err != nil {
		t.Fatal(err)
	}
	defer oc.Close()
	if off, err := oc.WirelessDebugOff(ctx); err != nil || !off {
		t.Fatalf("wireless off = %v, %v", off, err)
	}
	if ok, err := oc.ResizeDaemonDeX(ctx, "0123456789abcdef", 1600, 900, 160); err != nil || !ok {
		t.Fatalf("resize dex = %v, %v", ok, err)
	}
	if ok, err := oc.ResizeDaemonDeX(ctx, "0123456789abcdef", 100, 100, 160); err != nil || ok {
		t.Fatalf("expected out-of-bounds resize rejection, got ok=%v err=%v", ok, err)
	}
	if err := oc.DropDaemonDeX(ctx, "0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !offAsked || dropped != "0123456789abcdef" || resizedToken != "0123456789abcdef" || resizedW != 1600 || resizedH != 900 || resizedDPI != 160 {
		t.Fatalf("off=%v dropped=%q resized=(%q,%d,%d,%d)", offAsked, dropped, resizedToken, resizedW, resizedH, resizedDPI)
	}
}

// TestDaemonFileRejectsWrongDigest checks that bytes not matching the announced SHA-256 fail.
func TestDaemonFileRejectsWrongDigest(t *testing.T) {
	r := &digestReader{r: strings.NewReader("fake-copy"), h: sha256.New(), want: strings.Repeat("0", 64), size: 9}
	if _, err := io.ReadAll(r); err == nil {
		t.Fatal("expected a digest mismatch")
	}
	r = &digestReader{r: strings.NewReader("fake"), h: sha256.New(), want: strings.Repeat("0", 64), size: 9}
	if _, err := io.ReadAll(r); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected a short read error, got %v", err)
	}
}

// TestOverlayAndPrivateLANPairingSecurity checks that:
//   - ServeBridgeListener (Android Mode B ListenInbound) accepts TLS 1.3 SAS pairing and returns
//     NodeID + AdvertisedEndpoints after approval, while strictly rejecting non-SAS pairing;
//   - isPrivateLAN accepts RFC 1918 / normal ULA and rejects Fake-IP, carrier CGNAT, EasyTier
//     Fusion sentinels (100.100.100.x, fd4d:7947:6f00::/48), loopback, and public WAN;
//   - AdvertisedEndpoints are exchanged bidirectionally only after token auth (zero pre-auth leak).
func TestOverlayAndPrivateLANPairingSecurity(t *testing.T) {
	// isPrivateLAN boundary matrix.
	for _, tc := range []struct {
		addr string
		want bool
	}{
		{"192.168.1.20:51234", true},
		{"10.0.0.5:51234", true},
		{"172.16.4.2:51234", true},
		{"127.0.0.1:51234", false},
		{"198.18.0.1:51234", false},
		{"100.64.0.9:51234", false},
		{"100.100.100.2:51234", false},
		{"169.254.1.2:51234", false},
		{"8.8.8.8:51234", false},
		{"[fd4d:7947:6f00::1]:51234", false},
		{"[fd12:3456:789a::1]:51234", true},
	} {
		a, err := net.ResolveTCPAddr("tcp", tc.addr)
		if err != nil {
			t.Fatalf("ResolveTCPAddr(%q): %v", tc.addr, err)
		}
		if got := isPrivateLAN(a); got != tc.want {
			t.Errorf("isPrivateLAN(%s) = %v, want %v", tc.addr, got, tc.want)
		}
	}

	var gotPeerID string
	var gotPeerEps []string
	var mu sync.Mutex
	phoneEps := []string{"192.168.1.50:34567", "phone.tail9999.ts.net:34567"}

	srv, err := NewServer("TOK-OVERLAY-1", "SM-F971U1", "17", 37, Handler{
		NodeID:   func() string { return "0123456789abcdef" },
		MeshHost: func() string { return "AF-p-0123456789abcdef Fold8" },
		AdvertisedEndpoints: func() []string {
			return phoneEps
		},
		OnPeerEndpoints: func(computerID string, endpoints []string) {
			mu.Lock()
			gotPeerID = computerID
			gotPeerEps = append([]string(nil), endpoints...)
			mu.Unlock()
		},
		GetPermissions: func() Permissions { return DefaultPermissions() },
		GetStatus: func() DeviceStatus {
			return DeviceStatus{BatteryPct: 90, NetworkType: "wifi", NodeID: "0123456789abcdef"}
		},
		OnPairRequest: func(r PairRequest) bool {
			return r.UseSAS && ValidPairCode(r.Code)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// Serve over a dedicated listener simulating Android Mode B bridge.ListenInbound.
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() { _ = srv.ServeBridgeListener(ctx, rawLn) }()

	// SAS pairing over bridge listener succeeds and returns NodeID + AdvertisedEndpoints.
	var shownCode string
	pairRes, err := RequestPairingSAS(ctx, rawLn.Addr().String(), "Desktop-PC", func(code string) {
		shownCode = code
	})
	if err != nil {
		t.Fatalf("RequestPairingSAS over bridge listener: %v", err)
	}
	if !ValidPairCode(shownCode) || pairRes.NodeID != "0123456789abcdef" || len(pairRes.AdvertisedEndpoints) != 2 {
		t.Fatalf("unexpected PairResponse: %+v code=%q", pairRes, shownCode)
	}

	// Failed auth must never receive AdvertisedEndpoints or trigger OnPeerEndpoints.
	SetClient("fedcba9876543210", "Desktop-PC")
	SetLocalEndpointsProvider(func() []string { return []string{"192.168.1.10:35000", "pc.tail9999.ts.net:35000"} })
	defer SetLocalEndpointsProvider(nil)

	if _, err := Dial(ctx, rawLn.Addr().String(), "WRONG-TOKEN", srv.Fingerprint()); err == nil {
		t.Fatal("expected wrong token to fail")
	}
	mu.Lock()
	if len(gotPeerEps) != 0 {
		mu.Unlock()
		t.Fatalf("OnPeerEndpoints fired on unauthenticated connection: %v", gotPeerEps)
	}
	mu.Unlock()

	// Valid auth exchanges AdvertisedEndpoints bidirectionally.
	cl, err := Dial(ctx, rawLn.Addr().String(), pairRes.Token, pairRes.CertFingerprint)
	if err != nil {
		t.Fatalf("Dial over bridge listener: %v", err)
	}
	defer cl.Close()
	if cl.PeerInfo().NodeID != "0123456789abcdef" || len(cl.PeerInfo().AdvertisedEndpoints) != 2 {
		t.Fatalf("unexpected PeerInfo: %+v", cl.PeerInfo())
	}
	st, err := cl.GetStatus(ctx)
	if err != nil || len(st.AdvertisedEndpoints) != 2 {
		t.Fatalf("unexpected GetStatus endpoints: %+v err=%v", st, err)
	}
	mu.Lock()
	if gotPeerID != "fedcba9876543210" || len(gotPeerEps) != 2 {
		mu.Unlock()
		t.Fatalf("unexpected OnPeerEndpoints: id=%q eps=%v", gotPeerID, gotPeerEps)
	}
	mu.Unlock()
}
