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
)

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
