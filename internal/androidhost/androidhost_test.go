package androidhost

import (
	"context"
	"fmt"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/androidbridge"
	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"

	L "github.com/YuanZhe-99/AndroFuse/locales"
)

func TestHostLifecycleAndPermissions(t *testing.T) {
	dir := t.TempDir()
	h := New(dir, nil)
	h.mu.Lock()
	h.cfg.ListenPort = 0
	h.mu.Unlock()

	if err := h.StartServer(); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	if !h.Running() || h.ListenAddr() == "" {
		t.Fatalf("expected running server, addr=%q", h.ListenAddr())
	}

	h.SetPermission("file_transfer", true)
	h.SetPermission("media_bridge", true)
	h.SetWirelessADBPort(41235)
	oldTok := h.Config().Token
	newTok, err := h.RotateToken()
	if err != nil || newTok == "" || newTok == oldTok {
		t.Fatalf("RotateToken: new=%q old=%q err=%v", newTok, oldTok, err)
	}

	reloaded := New(dir, nil)
	if !reloaded.Config().Permissions.FileTransfer || !reloaded.Config().Permissions.MediaBridge || reloaded.Config().WirelessADBPort != 41235 || reloaded.Config().Token != newTok {
		t.Fatalf("persisted config mismatch: %+v", reloaded.Config())
	}

	if err := h.StopServer(); err != nil {
		t.Fatalf("StopServer: %v", err)
	}
	if h.Running() {
		t.Fatal("expected server stopped")
	}

	_, _ = h.issueToken(companion.PairRequest{ComputerID: "pc1", ClientName: "STUDIO-PC"})
	_, _ = h.issueToken(companion.PairRequest{ComputerID: "pc2", ClientName: "LAPTOP"})
	h.RenameComputer("pc2", "Travel laptop")
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(func() {
				RenderCompanionView(h)
			}, 412, 1600)
			tt.SetDark(dark)
			tt.Frame()
			if tt.Image().Bounds().Dx() != 412 {
				t.Fatalf("unexpected mobile frame bounds: %v", tt.Image().Bounds())
			}
			if dir := os.Getenv("SCREENSHOT_DIR"); dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("phone-%s-dark%v.png", lang, dark)))
				if err == nil {
					_ = png.Encode(f, tt.Image())
					_ = f.Close()
				}
			}
			tt.Close()
		}
	}
}

// TestSharingControlsAcrossFold checks that only file permission reveals the folder controls.
func TestSharingControlsAcrossFold(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			var refresh func()
			h := New(t.TempDir(), func() {
				if refresh != nil {
					refresh()
				}
			})
			tt := ui.NewTester(func() {
				ctx := ui.Current()
				rev := ui.NewSignal(0)
				refresh = func() { ctx.Post(func() { rev.Set(rev.Peek() + 1) }) }
				ui.Dynamic(func() { rev.Get(); RenderCompanionView(h) })
			}, 412, 920)
			tt.SetDark(dark)
			tt.Frame()
			tt.Frame()
			if err := tt.Click(L.PhoneTabPermissions()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Frame()
			if !tt.HasText(L.PermFileTransfer()) || tt.HasText(L.ChooseFolder()) {
				t.Fatal("folder exposed without permission", tt.Texts())
			}
			h.SetPermission("file_transfer", true)
			tt.Frame()
			tt.Frame()
			if !tt.HasText(L.ChooseFolder()) || !tt.HasText(L.StopFolder()) {
				t.Fatal("missing folder actions")
			}
			tt.Resize(840, 1024)
			tt.Frame()
			tt.Frame()
			if !tt.HasText(L.ChooseFolder()) || !tt.HasText(L.PhoneTagline()) {
				t.Fatal("missing unfolded column")
			}
			h.SetPermission("file_transfer", false)
			tt.Frame()
			tt.Frame()
			tt.Resize(360, 760)
			tt.Frame()
			tt.Frame()
			if tt.HasText(L.ChooseFolder()) || tt.HasText(L.StopFolder()) || !tt.HasText(L.PermFileTransfer()) {
				t.Fatal("stale folded permission state")
			}
			if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
				t.Fatal(tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}
}

// TestPhoneEditsItsOwnNetwork checks that the phone's own network editor keeps the form open with
// the reason when the network cannot be joined (outside Android there is no Keystore or embedded
// mesh), and that the Companion allocates an OS dynamic TCP port via endpoints.ListenDynamicTCP,
// reuses it across restarts when free, and falls back to a fresh free port when occupied.
func TestPhoneEditsItsOwnNetwork(t *testing.T) {
	dir := t.TempDir()
	h := New(dir, nil)
	h.editMesh()
	h.saveMeshForm(meshForm{Name: "home", Secret: "s3cret-network", Servers: " tcp://relay.example:11010 \n\n"})
	h.mu.Lock()
	f := h.meshForm
	h.mu.Unlock()
	if f == nil || f.Err == "" {
		t.Fatalf("the editor should stay open with the reason: %+v", f)
	}
	if err := h.StartServer(); err != nil {
		t.Fatal(err)
	}
	port := h.Config().ListenPort
	if port <= 0 || port > 65535 {
		t.Fatalf("invalid dynamic listen port %d", port)
	}
	// Channel 2 meshHost must encode NodeID and actual bound dynamic port via peerdisc.FormatMeshHostname.
	if kind, id, _, parsedPort, ok := mesh.ParseHostnameWithPort(h.meshHost()); !ok || kind != mesh.KindPhone || id != h.meshID() || int(parsedPort) != port {
		t.Fatalf("meshHost() = %q -> (%q,%q,%d,ok=%v), want phone id=%q port=%d", h.meshHost(), kind, id, parsedPort, ok, h.meshID(), port)
	}
	_ = h.StopServer()

	// Restart while port is still free -> reuses saved dynamic port.
	h2 := New(dir, nil)
	if err := h2.StartServer(); err != nil {
		t.Fatal(err)
	}
	if got := h2.Config().ListenPort; got != port {
		t.Fatalf("restart with free saved port = %d, want %d", got, port)
	}
	_ = h2.StopServer()

	// Occupy saved port (simulating another sibling app colliding on the old port) -> auto-fallback to :0!
	blocker, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		t.Fatalf("occupy saved port %d: %v", port, err)
	}
	defer blocker.Close()

	h3 := New(dir, nil)
	if err := h3.StartServer(); err != nil {
		t.Fatalf("StartServer with occupied saved port: %v", err)
	}
	defer func() { _ = h3.StopServer() }()
	newPort := h3.Config().ListenPort
	if newPort <= 0 || newPort == port {
		t.Fatalf("expected fresh OS dynamic port after collision on %d, got %d", port, newPort)
	}
}

// TestPairedComputers checks one pairing per computer: each gets its own token, the old shared
// token still works once and puts its computer on the list, a rename survives pairing again,
// and forgetting a computer stops its token (and the shared one) at once.
func TestPairedComputers(t *testing.T) {
	h := New(t.TempDir(), nil)
	shared := h.Config().Token
	if !h.checkToken(companion.AuthRequest{Token: shared, ComputerID: "aa", ClientName: "OLD-PC"}) {
		t.Fatal("the shared token of an earlier pairing was refused")
	}
	tok, err := h.issueToken(companion.PairRequest{ComputerID: "bb", ClientName: "STUDIO"})
	if err != nil || tok == shared {
		t.Fatalf("issueToken = %q, %v", tok, err)
	}
	if !h.checkToken(companion.AuthRequest{Token: tok, ComputerID: "bb"}) || h.checkToken(companion.AuthRequest{Token: "wrong"}) {
		t.Fatal("token check is wrong")
	}
	h.RenameComputer("bb", "Desk")
	tok2, _ := h.issueToken(companion.PairRequest{ComputerID: "bb", ClientName: "STUDIO"})
	if h.checkToken(companion.AuthRequest{Token: tok}) || !h.checkToken(companion.AuthRequest{Token: tok2}) {
		t.Fatal("pairing again must replace the computer's token")
	}
	list := h.Computers()
	if len(list) != 2 {
		t.Fatalf("computers = %+v", list)
	}
	for _, c := range list {
		if c.ID == "bb" && c.shownName() != "Desk" {
			t.Fatalf("rename lost on pairing again: %+v", c)
		}
	}
	h.ForgetComputer("aa")
	if h.checkToken(companion.AuthRequest{Token: shared}) {
		t.Fatal("the shared token still works after its computer was forgotten")
	}
	if !h.checkToken(companion.AuthRequest{Token: tok2}) || len(h.Computers()) != 1 {
		t.Fatal("forgetting one computer touched another")
	}
}

// TestRePairRevokesConnectedClient checks both the legacy token and a replacement over live TLS.
func TestRePairRevokesConnectedClient(t *testing.T) {
	h := New(t.TempDir(), nil)
	if err := h.StartServer(); err != nil {
		t.Fatal(err)
	}
	defer h.StopServer()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	old := h.Config().Token
	for range 2 {
		c, err := companion.Dial(ctx, fmt.Sprintf("127.0.0.1:%d", h.ListenPort()), old, h.srv.Fingerprint())
		if err != nil {
			t.Fatal(err)
		}
		list := h.Computers()
		if len(list) != 1 {
			c.Close()
			t.Fatalf("paired count %d", len(list))
		}
		fresh, err := h.issueToken(companion.PairRequest{ComputerID: list[0].ID, ClientName: "fixture-pc"})
		if err != nil {
			c.Close()
			t.Fatal(err)
		}
		_, statusErr := c.GetStatus(ctx)
		c.Close()
		if statusErr == nil || h.checkToken(companion.AuthRequest{Token: old}) {
			t.Fatal("superseded client remained authorized")
		}
		old = fresh
	}
}

// TestAutoStart checks that a paired phone starts the Companion service with the app, that one
// its user stopped stays off after a restart, and that an unpaired one does not start by itself.
func TestAutoStart(t *testing.T) {
	dir := t.TempDir()
	h := New(dir, nil)
	h.AutoStart()
	if h.Running() {
		t.Fatal("an unpaired phone started the service by itself")
	}
	_, _ = h.issueToken(companion.PairRequest{ComputerID: "pc1", ClientName: "PC"})
	h.AutoStart()
	if !h.Running() {
		t.Fatal("a paired phone did not start the service")
	}
	h.StopByUser()
	again := New(dir, nil)
	again.AutoStart()
	if again.Running() {
		t.Fatal("the service started although its user stopped it")
	}
	if err := again.StartServer(); err != nil || !again.Running() {
		t.Fatalf("starting by hand failed: %v", err)
	}
	_ = again.StopServer()
	third := New(dir, nil)
	third.AutoStart()
	defer func() { _ = third.StopServer() }()
	if !third.Running() {
		t.Fatal("starting by hand did not clear the stop")
	}
}

func TestDaemonStatusAndView(t *testing.T) {
	h := New(t.TempDir(), nil)
	h.mu.Lock()
	h.daemonReady = true
	h.daemonPID = 4321
	h.daemonTrustedDisplay = true
	h.daemonFDVerified = true
	h.mu.Unlock()

	st := h.Status()
	if !st.DaemonReady || st.DaemonPID != 4321 || !st.DaemonTrustedDisplay || !st.DaemonFDVerified {
		t.Fatalf("unexpected daemon status fields: %+v", st)
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			for _, sz := range [][2]int{{360, 780}, {760, 780}} {
				tt := ui.NewTester(func() {
					RenderCompanionView(h)
				}, float32(sz[0]), float32(sz[1]))
				tt.SetDark(dark)
				tt.Frame()
				if tt.Image().Bounds().Dx() != sz[0] {
					t.Fatalf("unexpected Companion frame bounds: %v", tt.Image().Bounds())
				}
			}
		}
	}
}

func TestStartServerConcurrentNoBindConflict(t *testing.T) {
	h := New(t.TempDir(), nil)
	defer func() { _ = h.StopServer() }()

	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- h.StartServer()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent StartServer returned error: %v", err)
		}
	}
	if got := h.LastError(); got != "" {
		t.Fatalf("expected empty LastError, got %q", got)
	}
	if !h.Running() || h.ListenPort() <= 0 {
		t.Fatalf("expected running server with bound port, running=%v port=%d", h.Running(), h.ListenPort())
	}
	if err := h.StopServer(); err != nil {
		t.Fatalf("StopServer: %v", err)
	}
}

func TestOnNetworkChangedDebounce(t *testing.T) {
	h := New(t.TempDir(), nil)
	var rebinds atomic.Int32
	h.mu.Lock()
	h.running = true
	h.cfg.Mesh = &MeshSettings{NetworkName: "test-mesh"}
	h.meshRebindDelay = 40 * time.Millisecond
	h.onMeshRebind = func() { rebinds.Add(1) }
	h.mu.Unlock()

	// Initial network discovery should not trigger a rebind.
	h.onNetworkChanged("cellular")
	time.Sleep(80 * time.Millisecond)
	if got := rebinds.Load(); got != 0 {
		t.Fatalf("initial network callback triggered %d rebinds, want 0", got)
	}

	// Dropping to "none" should not trigger a rebind either.
	h.onNetworkChanged("none")
	time.Sleep(80 * time.Millisecond)
	if got := rebinds.Load(); got != 0 {
		t.Fatalf("none callback triggered %d rebinds, want 0", got)
	}

	// Rapid flutter -> wifi should debounce to 1 rebind after meshRebindDelay.
	h.onNetworkChanged("cellular")
	h.onNetworkChanged("wifi")
	time.Sleep(120 * time.Millisecond)
	if got := rebinds.Load(); got != 1 {
		t.Fatalf("transition triggered %d rebinds, want 1", got)
	}
}

func TestStatusReportsWirelessPortEvenWhenTunnelDisabled(t *testing.T) {
	h := New(t.TempDir(), nil)
	if !h.Config().Permissions.ADBBeacon || !h.Config().Permissions.ScreenShare {
		t.Fatalf("expected ADBBeacon and ScreenShare enabled by default: %+v", h.Config().Permissions)
	}
	h.SetPermission("adb_beacon", false)
	h.SetWirelessADBPort(38102)
	h.mu.Lock()
	h.cfg.ListenPort = 38200
	h.cfg.Standby = true
	h.apkHash = "deadbeef"
	h.mu.Unlock()
	st := h.Status()
	if st.WirelessADBPort != 38102 || st.ADBTunnelAllowed || !st.ScreenShareAllowed || st.AppVersion == "" || st.CompanionPort != 38200 || !st.StandbyRunning || st.AppBuildHash != "deadbeef" {
		t.Fatalf("Status() missing full phone state: %+v", st)
	}
}

func TestPairingPortTunnelAndStatusFields(t *testing.T) {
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
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	pairPort := echo.Addr().(*net.TCPAddr).Port

	h := New(t.TempDir(), nil)
	if err := h.StartServer(); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer func() { _ = h.StopServer() }()

	h.SetWirelessADBPairPort(pairPort)
	st := h.Status()
	if st.WirelessADBPairPort != pairPort || !st.ADBTunnelAllowed || !st.ScreenShareAllowed {
		t.Fatalf("unexpected pairing/permission telemetry: %+v", st)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addr := fmt.Sprintf("127.0.0.1:%d", h.ListenPort())
	c, err := companion.DialTunnel(ctx, addr, h.Config().Token, h.srv.Fingerprint(), pairPort)
	if err != nil {
		t.Fatalf("DialTunnel on active pairing port failed: %v", err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("PAIR")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "PAIR" {
		t.Fatalf("tunnel echo = %q, err=%v", buf, err)
	}
	if _, err := companion.DialTunnel(ctx, addr, h.Config().Token, h.srv.Fingerprint(), pairPort+1); err == nil {
		t.Fatal("expected arbitrary port to be rejected by OnTunnel")
	}
}

// TestOfflineRevocation retains a pending removal through restart without storing any approval.
func TestOfflineRevocation(t *testing.T) {
	dir := t.TempDir()
	h := New(dir, nil)
	if _, err := h.issueToken(companion.PairRequest{ComputerID: "fixture-pc", UseSAS: true, ScreenOff: true}); err != nil {
		t.Fatal(err)
	}
	h.ForgetComputer("fixture-pc")
	restored := New(dir, nil)
	if !restored.Config().RevokeWindows || restored.windowConsent != "" {
		t.Fatal("offline revocation lost or approval persisted")
	}
	restored.SetPermission("screen_share", true)
	if !restored.Config().RevokeWindows {
		t.Fatal("permission toggle approved setup")
	}
	if _, err := restored.issueToken(companion.PairRequest{ComputerID: "fixture-pc", UseSAS: true, ScreenOff: true}); err != nil {
		t.Fatal(err)
	}
	if restored.Config().RevokeWindows {
		t.Fatal("new confirmation ignored")
	}
}

// TestWindowConsent checks a single local decision across both daemon startup orders.
func TestWindowConsent(t *testing.T) {
	for _, reason := range []string{"success", "unverified", "expired", "forgotten", "revoked", "old-service", "legacy"} {
		t.Run(reason, func(t *testing.T) {
			h := New(t.TempDir(), nil)
			req := companion.PairRequest{ClientName: "fixture-pc", ComputerID: "fixture-pc", UseSAS: reason != "legacy", ScreenOff: true}
			if _, err := h.issueToken(req); err != nil {
				t.Fatal(err)
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			now := time.Now()
			if h.takeWindowConsentLocked(now) {
				t.Fatal("approval used before service startup")
			}
			h.running, h.daemonReady, h.daemonFDVerified = true, true, true
			h.daemonProto = companion.DaemonProtoWindows
			switch reason {
			case "unverified":
				h.daemonFDVerified = false
			case "expired":
				now = now.Add(3 * time.Minute)
			case "forgotten":
				h.cfg.Computers = nil
			case "revoked":
				h.cfg.Permissions.ScreenShare = false
			case "old-service":
				h.daemonProto = companion.DaemonProtoApp
			}
			if got := h.takeWindowConsentLocked(now); got != (reason == "success") {
				t.Fatalf("approval=%t", got)
			}
			if h.takeWindowConsentLocked(now) {
				t.Fatal("approval consumed twice")
			}
		})
	}
}

// TestPairPromptChoicesAndMeshOverwriteGuard checks that the visible choice is the one that authorizes pairing.
func TestPairPromptChoicesAndMeshOverwriteGuard(t *testing.T) {
	h := New(t.TempDir(), nil)
	if got := h.Config().Token; got == "ANDROFUS" || len(got) != 32 {
		t.Fatalf("expected 32-char CSPRNG token on fresh host, got len=%d (%q)", len(got), got)
	}

	// Correct 3-choice confirmation succeeds and renders cleanly across locales and themes.
	resCh := make(chan bool, 1)
	go func() {
		resCh <- h.askPair(companion.PairRequest{ClientName: "STUDIO-PC", Code: "428193", UseSAS: true, ScreenOff: true})
	}()
	var choices [3]string
	var ok bool
	for range 40 {
		_, choices, ok = h.PendingPairChoices()
		if ok {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !ok || !slices.Contains(choices[:], "428193") {
		t.Fatalf("PendingPairChoices missing real code: ok=%v choices=%v", ok, choices)
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(func() {
				RenderCompanionView(h)
			}, 360, 780)
			tt.SetDark(dark)
			tt.Frame()
			if !tt.HasText(L.PairScreenOff()) || len(tt.Untracked()) > 0 {
				t.Fatal("missing permission scope", tt.Untracked())
			}
			tt.Close()
		}
	}
	h.answerPrompt(companion.PairRequest{ClientName: "stale", Code: "428193"}, "428193")
	if _, ok := h.PendingPair(); !ok {
		t.Fatal("stale prompt completed a new request")
	}
	h.AnswerPairChoice("428193")
	if !<-resCh {
		t.Fatal("expected matching AnswerPairChoice to succeed")
	}

	// Tapping a decoy number rejects pairing.
	go func() {
		resCh <- h.askPair(companion.PairRequest{ClientName: "STUDIO-PC", Code: "112233"})
	}()
	ok = false
	for range 40 {
		_, choices, ok = h.PendingPairChoices()
		if ok {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !ok {
		t.Fatal("expected second pairing prompt")
	}
	decoy := ""
	for _, c := range choices {
		if c != "112233" {
			decoy = c
			break
		}
	}
	h.AnswerPairChoice(decoy)
	if <-resCh {
		t.Fatal("expected decoy choice to reject pairing")
	}

	// Remote JoinMesh must refuse silently overwriting a different already-joined network.
	h.mu.Lock()
	h.cfg.Mesh = &MeshSettings{NetworkName: "net-a"}
	h.mu.Unlock()
	jRes, err := h.JoinMesh(companion.MeshJoinRequest{NetworkName: "net-b", NetworkSecret: "other-secret"})
	if err != nil {
		t.Fatalf("JoinMesh error: %v", err)
	}
	if jRes.Running || !strings.Contains(jRes.Message, "net-a") {
		t.Fatalf("expected overwrite guard naming net-a, got %+v", jRes)
	}
	if h.Config().Mesh == nil || h.Config().Mesh.NetworkName != "net-a" {
		t.Fatalf("expected net-a preserved, got %+v", h.Config().Mesh)
	}

	// Pairing port TTL expires after 3 minutes cleanly.
	h.SetWirelessADBPairPort(42345)
	if st := h.Status(); st.WirelessADBPairPort != 42345 {
		t.Fatalf("expected active pair port 42345, got %d", st.WirelessADBPairPort)
	}
	h.mu.Lock()
	h.wirelessADBPairAt = time.Now().Add(-4 * time.Minute)
	h.mu.Unlock()
	if st := h.Status(); st.WirelessADBPairPort != 0 {
		t.Fatalf("expected expired pair port to read as 0, got %d", st.WirelessADBPairPort)
	}
}

func TestStandbyOnByDefaultAndMigratedOnce(t *testing.T) {
	if !New(t.TempDir(), nil).Config().Standby {
		t.Fatal("a new Companion should start with Standby on")
	}
	dir := t.TempDir()
	// A phone upgraded from a build where Standby was off by default.
	if err := os.WriteFile(filepath.Join(dir, "companion.json"), []byte(`{"token":"0123456789abcdefABCDEF","perm_defaults_v2":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := New(dir, nil)
	if !h.Config().Standby {
		t.Fatal("an upgraded Companion should turn Standby on once")
	}
	h.SetStandby(false)
	if New(dir, nil).Config().Standby {
		t.Fatal("Standby turned off by the phone's user must stay off")
	}
}

// TestMeshLabelShownOnPhone checks that the phone shows the network under the name its computer
// gave it (MeshSettings.Label), keeps the EasyTier name in its status, and offers the name in its
// network editor.
func TestMeshLabelShownOnPhone(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	h := New(t.TempDir(), nil)
	h.mu.Lock()
	h.cfg.Mesh = &MeshSettings{NetworkName: "androfuse", Label: "Home Network"}
	h.mu.Unlock()
	if st := h.Status(); st.MeshNetwork != "androfuse" {
		t.Fatalf("status must keep the EasyTier name, got %q", st.MeshNetwork)
	}
	tt := ui.NewTester(func() { RenderCompanionView(h) }, 760, 2400)
	tt.Frame()
	if !tt.HasText("Home Network") {
		t.Fatalf("the network's label is not shown: %v", tt.Texts())
	}
	h.editMesh()
	h.mu.Lock()
	f := h.meshForm
	h.mu.Unlock()
	if f == nil || f.Name != "androfuse" || f.Label != "Home Network" {
		t.Fatalf("editor = %+v", f)
	}
}

// TestCompanionScrollSurvivesRefresh verifies that background Host notifications (such as periodic
// LastSeen updates or daemon heartbeats) do not remount companion-scroll or jump back to the top.
func TestCompanionScrollSurvivesRefresh(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	h := New(t.TempDir(), nil)
	for i := range 10 {
		_, _ = h.issueToken(companion.PairRequest{
			ComputerID: fmt.Sprintf("fixture-pc-%d", i),
			ClientName: fmt.Sprintf("Workstation-%d", i),
		})
	}
	tt := ui.NewTester(func() { RenderCompanionView(h) }, 360, 620)
	defer tt.Close()
	tt.Frame()
	tt.Frame()

	before, ok := tt.Find("Workstation-0")
	if !ok {
		t.Fatalf("expected Workstation-0 in companion view: %v", tt.Texts())
	}
	tt.Scroll(ui.Point{X: 180, Y: 300}, 0, 260)
	tt.Frame()
	scrolled, ok := tt.Find("Workstation-0")
	if !ok {
		// Top item scrolled out of view; verify a lower item moved up instead.
		beforeLow, okLow := tt.Find("Workstation-6")
		if !okLow {
			t.Fatalf("expected Workstation-6 visible after scroll: %v", tt.Texts())
		}
		h.notify()
		tt.Frame()
		tt.Frame()
		afterLow, okAfter := tt.Find("Workstation-6")
		if !okAfter || afterLow.Y != beforeLow.Y {
			t.Fatalf("scroll jumped after h.notify(): before=%+v after=%+v (ok=%v)", beforeLow, afterLow, okAfter)
		}
	} else {
		if scrolled.Y >= before.Y {
			t.Fatalf("expected scroll to move Workstation-0 upward: before=%+v scrolled=%+v", before, scrolled)
		}
		h.notify()
		tt.Frame()
		tt.Frame()
		after, okAfter := tt.Find("Workstation-0")
		if !okAfter || after.Y != scrolled.Y {
			t.Fatalf("scroll jumped after h.notify(): scrolled=%+v after=%+v (ok=%v)", scrolled, after, okAfter)
		}
	}
	if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactive issues: untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}

// TestCompanionNoOpNotifySuppressed checks that unchanged daemon, port, and network callbacks do
// not fire spurious UI notifications.
func TestCompanionNoOpNotifySuppressed(t *testing.T) {
	var hits atomic.Int32
	h := New(t.TempDir(), func() { hits.Add(1) })
	h.SetWirelessADBPort(41235)
	first := hits.Load()
	h.SetWirelessADBPort(41235)
	if hits.Load() != first {
		t.Fatalf("duplicate SetWirelessADBPort triggered notify: %d -> %d", first, hits.Load())
	}
	ds := androidbridge.DaemonStatus{Ready: true, PID: 1234, HasTrustedDisplay: true, FDVerified: true, Proto: companion.DaemonProtoWindows}
	h.updateDaemonStatus(ds)
	afterDaemon := hits.Load()
	h.updateDaemonStatus(ds)
	if hits.Load() != afterDaemon {
		t.Fatalf("duplicate updateDaemonStatus triggered notify: %d -> %d", afterDaemon, hits.Load())
	}
	h.onNetworkChanged("wifi")
	afterNet := hits.Load()
	h.onNetworkChanged("wifi")
	if hits.Load() != afterNet {
		t.Fatalf("duplicate onNetworkChanged triggered notify: %d -> %d", afterNet, hits.Load())
	}
}
