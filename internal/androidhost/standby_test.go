package androidhost

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

// TestStandbyConnectionNotice exercises the same pinned TLS path as desktop status checks.
func TestStandbyConnectionNotice(t *testing.T) {
	h := New(t.TempDir(), nil)
	h.SetUseAppAssistant(false)
	h.SetForeground(false)
	token, err := h.issueToken(companion.PairRequest{ComputerID: "fixture-pc", ClientName: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.StartServer(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.StopServer() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	addr, pin := fmt.Sprintf("127.0.0.1:%d", h.ListenPort()), h.srv.Fingerprint()
	if c, err := companion.Dial(ctx, addr, "fixture-invalid", pin); err == nil {
		_ = c.Close()
		t.Fatal("invalid token accepted")
	}
	if title, _ := h.standbyNotice(); title != L.StandbyNotifTitle() {
		t.Fatal("pairing or rejected authentication counted as a connection")
	}
	c, err := companion.Dial(ctx, addr, token, pin)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.GetStatus(ctx); err != nil {
		t.Fatal(err)
	}
	if title, text := h.standbyNotice(); title != L.ComputerConnected() || text != L.StandbyConnectedText() {
		t.Fatal("missing authenticated connection notice")
	}
	h.ForgetComputer(h.Computers()[0].ID)
	if title, _ := h.standbyNotice(); title != L.StandbyNotifTitle() {
		t.Fatal("forgetting a computer retained the connection notice")
	}
	h.StopByUser()
	if h.Running() || len(h.connections) != 0 {
		t.Fatal("shutdown left live computer state")
	}
}

// TestComputerConnectionLifetime covers overlapping sessions, short checks, and replacement.
func TestComputerConnectionLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := New("", nil)
		h.srvCtx = t.Context()
		h.network = "wifi"
		pair := func(id string) string {
			token, err := h.issueToken(companion.PairRequest{ComputerID: id, ClientName: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			return tokenHash(token)
		}
		check := func(want int) {
			t.Helper()
			synctest.Wait()
			if len(h.connections) != want || h.streamCtx != nil || h.mesh.active != 0 {
				t.Fatalf("got %d computers, want %d without transfer activity", len(h.connections), want)
			}
		}
		a, b := pair("fixture-a"), pair("fixture-b")
		h.computerConnected(context.Background(), a)(time.Now())
		check(0)
		first, second := h.computerConnected(h.srvCtx, a), h.computerConnected(h.srvCtx, a)
		first(time.Time{})
		time.Sleep(time.Hour)
		check(1)
		h.computerConnected(h.srvCtx, b)(time.Now())
		check(2)
		second(time.Time{})
		check(1)
		time.Sleep(time.Minute)
		h.computerConnected(h.srvCtx, b)(time.Now())
		time.Sleep(statusLifetime - time.Millisecond)
		check(1)
		time.Sleep(time.Millisecond)
		check(0)
		// The desktop may fetch apps in parallel with status on another socket.
		probe, apps := h.computerConnected(h.srvCtx, b), h.computerConnected(h.srvCtx, b)
		probe(time.Now())
		apps(time.Time{})
		check(1)
		time.Sleep(time.Second)
		h.computerConnected(h.srvCtx, b)(time.Time{})
		check(1)
		time.Sleep(statusLifetime - time.Second)
		check(0)
		h.computerConnected(h.srvCtx, b)(time.Now())
		h.onNetworkChanged("cellular")
		check(0)
		old := h.computerConnected(h.srvCtx, a)
		replacement := pair("fixture-a")
		check(0)
		live := h.computerConnected(h.srvCtx, replacement)
		old(time.Now())
		h.computerConnected(h.srvCtx, a)(time.Now())
		check(1)
		live(time.Time{})
		check(0)
	})
}

// TestHeadlessStandbyRecovery proves a fresh host really answers pinned TLS after recreation.
func TestHeadlessStandbyRecovery(t *testing.T) {
	dir := t.TempDir()
	first := New(dir, nil)
	first.SetUseAppAssistant(false)
	token, err := first.issueToken(companion.PairRequest{ComputerID: "fixture-pc", ClientName: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	first.SetStandby(false)
	bg := New(dir, nil)
	bg.SetForeground(false)
	bg.AutoStart()
	if bg.Running() {
		t.Fatal("standby-off component started a listener")
	}
	bg.SetStandby(true)
	for range 2 {
		h := New(dir, nil)
		h.SetForeground(false)
		h.AutoStart()
		t.Cleanup(func() { _ = h.StopServer() })
		port := h.ListenPort()
		h.AutoStart()
		if !h.Running() || h.LANAdvertising() || port == 0 || h.ListenPort() != port {
			t.Fatal("invalid background listener")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		start := time.Now()
		c, err := companion.Dial(ctx, fmt.Sprintf("127.0.0.1:%d", port), token, h.srv.Fingerprint())
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		st, err := c.GetStatus(ctx)
		_ = c.Close()
		cancel()
		if err != nil || st.CompanionPort != port || st.StandbyRunning {
			t.Fatal("listener or Android service evidence incorrect", err)
		}
		t.Logf("restored host, pinned TLS and status in %s", time.Since(start))
		if err := h.StopServer(); err != nil {
			t.Fatal(err)
		}
		if h.Running() || h.Status().CompanionPort != 0 {
			t.Fatal("closed port still online")
		}
	}
	New(dir, nil).StopByUser()
	h := New(dir, nil)
	h.SetForeground(false)
	h.AutoStart()
	if err := h.StartPairing(); err != nil {
		t.Fatal(err)
	}
	if h.Running() || !h.Config().Stopped {
		t.Fatal("manual stop lost on component restart")
	}
}

// TestKeystoreFailurePreservesIdentity rejects replacement of an unreadable pinned certificate.
func TestKeystoreFailurePreservesIdentity(t *testing.T) {
	h := New(t.TempDir(), nil)
	path := filepath.Join(h.stateDir, identityFile)
	if err := os.WriteFile(path, []byte("fixture-unreadable"), 0600); err != nil {
		t.Fatal(err)
	}
	if h.identity() != nil {
		t.Fatal("unreadable identity replaced")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "fixture-unreadable" {
		t.Fatal("lost sealed identity")
	}
}

// TestTunnelLeaseIdle checks long quiet periods, immediate reuse and close racing expiration.
func TestTunnelLeaseIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := net.Pipe()
		defer right.Close()
		leases := 0
		c := &activityConn{Conn: left, acquire: func() func() { leases++; return func() { leases-- } }}
		c.touch()
		time.Sleep(tunnelIdle - time.Second)
		c.touch()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if leases != 1 {
			t.Fatal("active tunnel lost lease")
		}
		time.Sleep(12 * time.Hour)
		synctest.Wait()
		if leases != 0 || c.expiry != nil {
			t.Fatal("idle tunnel retained lease or timer")
		}
		go func() { _, _ = right.Write([]byte{1}) }()
		if _, err := c.Read(make([]byte, 1)); err != nil || leases != 1 {
			t.Fatal("traffic failed to resume", err)
		}
		_ = c.Close()
		c.touch()
		time.Sleep(time.Hour)
		if leases != 0 {
			t.Fatal("closed tunnel renewed lease")
		}
	})
}

// TestAssistantPackageIntent keeps user preference separate from installed-package state.
func TestAssistantPackageIntent(t *testing.T) {
	h := New(t.TempDir(), nil)
	h.SetForeground(false)
	h.assistantPackageChanged(false)
	if err := h.StartServer(); err != nil {
		t.Fatal(err)
	}
	defer h.StopServer()
	if !h.UseAppAssistant() || h.bridgeMgr.Snapshot().Enabled {
		t.Fatal("absent assistant caused retries or lost intent")
	}
	h.assistantPackageChanged(true)
	if !h.bridgeMgr.Snapshot().Enabled {
		t.Fatal("installation did not resume assistance")
	}
	h.SetUseAppAssistant(false)
	h.assistantPackageChanged(false)
	h.assistantPackageChanged(true)
	if h.UseAppAssistant() || h.bridgeMgr.Snapshot().Enabled {
		t.Fatal("package replacement overrode manual disable")
	}
}

// TestAuthWriteBatching keeps activity current in memory but does not rewrite the config every minute.
func TestAuthWriteBatching(t *testing.T) {
	h := New(t.TempDir(), nil)
	req := companion.AuthRequest{ComputerID: "fixture", ClientName: "fixture", Token: h.cfg.Token, AdvertisedEndpoints: []string{}}
	if !h.checkToken(req) {
		t.Fatal("auth failed")
	}
	path := filepath.Join(h.stateDir, "companion.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	h.cfg.Computers[0].LastSeen = time.Now().Add(-2 * time.Minute)
	for range 100 {
		if !h.checkToken(req) {
			t.Fatal("repeated auth failed")
		}
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("unchanged authentication rewrote config")
	}
	h.cfg.Computers[0].lastSaved = time.Now().Add(-time.Hour)
	if !h.checkToken(req) {
		t.Fatal("hourly auth failed")
	}
	if h.cfg.Computers[0].lastSaved != h.cfg.Computers[0].LastSeen {
		t.Fatal("activity was never checkpointed")
	}
}
