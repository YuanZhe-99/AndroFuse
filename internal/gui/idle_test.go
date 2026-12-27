package gui

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/egoist/mygo"
)

// TestDesktopIdleDeadlines drives the production scheduler for a virtual day. A fixture
// without a route counts how often discovery is requested without touching a phone.
func TestDesktopIdleDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		visible, locked, auto, session bool
		period                         time.Duration
	}{
		{"tray-off", false, false, false, false, 0},
		{"minimized", false, false, true, false, trayHealth},
		{"locked", true, true, true, false, trayHealth},
		{"visible", true, false, true, false, visibleHealth},
		{"stream", false, true, false, true, activeHealth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := RememberedDevice{HardwareHash: "fixture", AutoReconnect: tc.auto, Companion: &CompanionBinding{Fingerprint: "fixture"}}
				a := &App{remembered: []RememberedDevice{r}}
				a.desktop.changed = make(chan struct{}, 1)
				a.desktop.healthWake = make(chan struct{}, 1)
				a.desktop.locked = tc.locked
				if tc.visible {
					a.desktop.visible = map[*mygo.Window]bool{new(mygo.Window): true}
				}
				if tc.session {
					a.sessions = map[string]*SessionWindow{"fixture": newSessionWindow(a, SessionSpec{DeviceKey: r.HardwareHash})}
				}
				if a.healthIntervalLocked(r) != tc.period {
					t.Fatal("wrong consumer")
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				start := time.Now()
				go a.watchDesktopHealth(ctx, false)
				synctest.Wait()
				if tc.period == 0 || tc.period == trayHealth {
					for range 100 {
						a.update(func() {})
					}
					time.Sleep(80 * time.Second)
					synctest.Wait()
					if !a.remembered[0].schedule.checked.IsZero() {
						t.Fatal("idle state change probed phone")
					}
				} else if !a.remembered[0].schedule.checked.Equal(start) {
					t.Fatal("missing immediate foreground check")
				}
				time.Sleep(start.Add(24*time.Hour).Sub(time.Now()) - time.Second)
				synctest.Wait()
				last := a.remembered[0].schedule.checked
				if tc.period == 0 {
					if !last.IsZero() {
						t.Fatal("disabled reconnect woke the host")
					}
				} else if !last.Equal(start.Add(24*time.Hour - tc.period)) {
					t.Fatal("deadline drift", last)
				}
				cancel()
				synctest.Wait()
			})
		})
	}
}

// TestHealthRetryAndRestore checks jitter bounds, the cap and event overrides.
func TestHealthRetryAndRestore(t *testing.T) {
	now := time.Now()
	for n := 1; n <= 100; n++ {
		limit := min(15*time.Minute, visibleHealth<<min(n, 6))
		if got := retryDelay(visibleHealth, n); got < limit*3/4 || got > limit {
			t.Fatalf("failure %d backed off by %s", n, got)
		}
	}
	s := healthSchedule{checked: now.Add(-time.Minute), retry: now.Add(14 * time.Minute), failures: 8}
	if !s.due(now, trayHealth, false).Equal(s.retry) || !s.due(now, trayHealth, true).Equal(now) || !s.due(now, visibleHealth, false).Equal(now) {
		t.Fatal("route or user event lost to background retry")
	}
	if got := s.due(now.Add(-time.Hour), visibleHealth, false); !got.Equal(s.retry) {
		t.Fatal("routine wake bypassed retry")
	}
}

// TestHealthRouteAttempts counts real TCP attempts to a failed address followed by a pinned
// winning path. Different RTTs for one destination cannot cause multiple TCP handshakes.
func TestHealthRouteAttempts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	var attempts, auth, statuses atomic.Int32
	go func() {
		for {
			c, e := dead.Accept()
			if e != nil {
				return
			}
			attempts.Add(1)
			_ = c.Close()
		}
	}()
	server, err := companion.NewServer("fixture-route", "fixture", "17", 37, companion.Handler{
		CheckToken: func(req companion.AuthRequest) bool { auth.Add(1); return req.Token == "fixture-route" },
		GetStatus:  func() companion.DeviceStatus { statuses.Add(1); return companion.DeviceStatus{BatteryPct: 77} },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go server.Serve(ctx)
	b := CompanionBinding{Fingerprint: server.Fingerprint()}
	r := RememberedDevice{HardwareHash: "fixture", Companion: &b}
	a := &App{remembered: []RememberedDevice{r}}
	paths := []companionRoute{{addr: dead.Addr().String(), network: "a", latencyMs: 2}, {addr: dead.Addr().String(), network: "a", latencyMs: 45, direct: true}, {addr: server.Addr(), network: "b", isMesh: true}}
	start := time.Now()
	c, _, winner, err := a.tryCompanionRoutes(ctx, r.HardwareHash, b, "fixture-route", paths, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = a.authenticatedStatus(ctx, r, c); err != nil {
		t.Fatal(err)
	}
	if winner.network != "b" || auth.Load() != 1 || statuses.Load() != 1 || attempts.Load() != 1 {
		t.Fatal("duplicate probes", attempts.Load(), auth.Load(), statuses.Load())
	}
	t.Logf("failed route, fallback, pinned authentication and status in %s", time.Since(start))
}

// TestUpdateDeadlines verifies that idle update checks do not wake every minute.
func TestUpdateDeadlines(t *testing.T) {
	now := time.Date(2026, 12, 27, 19, 0, 0, 0, time.UTC)
	if !(updatePlan{}).next(now).IsZero() {
		t.Fatal("disabled updates scheduled work")
	}
	p := updatePlan{daily: true, last: now, mode: autoNight, pending: true}
	if p.next(now).Sub(now) != 8*time.Hour {
		t.Fatal("wrong overnight install")
	}
	p.busy = true
	if p.next(now).Sub(now) != 24*time.Hour {
		t.Fatal("foreground work interrupted")
	}
}

// TestNoticeWatchLifetime covers explicit stop, suspend and stale results without network I/O.
func TestNoticeWatchLifetime(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := RememberedDevice{HardwareHash: "fixture", Companion: &CompanionBinding{Fingerprint: "fixture"}}
	a := &App{remembered: []RememberedDevice{r}, sharing: map[string]sharingState{r.HardwareHash: {SyncNotices: true, watch: &noticeWatch{cancel: cancel}, Notices: []companion.NotificationEvent{{ID: "fixture"}}}}}
	a.desktop.changed = make(chan struct{}, 1)
	if a.healthIntervalLocked(r) != trayHealth {
		t.Fatal("active subscription scheduled legacy polling")
	}
	a.setDesktopSleep(true)
	if ctx.Err() == nil || a.sharing[r.HardwareHash].watch != nil || !a.sharing[r.HardwareHash].SyncNotices {
		t.Fatal("suspend did not retire the old connection")
	}
	a.setDesktopSleep(false)
	if a.healthIntervalLocked(r) != activeHealth {
		t.Fatal("resume lost notification demand")
	}
	a.changeShare(r.HardwareHash, (*sharingState).stopNotifications)
	if a.healthIntervalLocked(r) != 0 || len(a.sharing[r.HardwareHash].Notices) > 0 {
		t.Fatal("stopped subscription retained data or probes")
	}
	now := time.Now()
	s := healthSchedule{checked: now, retry: now.Add(2 * time.Second), watchRetry: true}
	if s.due(now.Add(-time.Minute), activeHealth, false) != s.retry {
		t.Fatal("lost subscription deadline")
	}
}

// TestHealthSuppressesFailedOverlay rejects stale telemetry while retaining the route for retry.
func TestHealthSuppressesFailedOverlay(t *testing.T) {
	a, hash := foldNetworkOnlineFixture(t)
	a.mu.Lock()
	i := a.rememberedIndexLocked(hash)
	if i < 0 {
		a.mu.Unlock()
		t.Fatal("missing fixture")
	}
	r := a.remembered[i]
	a.companionSeen[hash] = time.Now()
	a.compConnected, a.compHash = true, hash
	a.mu.Unlock()
	if !a.recentCompanionReady(r, "", false) || a.recentCompanionReady(r, "fixture-network", true) {
		t.Fatal("did not distinguish satisfied and pending maintenance")
	}
	a.mu.Lock()
	a.failHealthLocked(hash)
	a.mu.Unlock()
	if a.recentCompanionReady(r, "", false) {
		t.Fatal("reused failed observation")
	}
	if p, ok := a.phoneByHash(hash); ok && p.online {
		t.Fatal("failed listener still online")
	}
}

// TestPassiveBuiltInArrival checks a standalone directory change between identical
// Assistant events. This must refresh the passive snapshot without a new LAN query.
func TestPassiveBuiltInArrival(t *testing.T) {
	a := New("fixture", t.TempDir())
	update := bridge.ManagerSnapshot{Enabled: true}
	a.onBridgeManagerUpdate(update)
	a.mu.Lock()
	a.peerDiscSnap.ValidUntil = time.Now().Add(time.Hour)
	a.netViews["fixture"] = netView{Status: mesh.Status{Running: true}, Info: mesh.Info{Peers: []mesh.Peer{
		{Hostname: mesh.PhoneMeshHostname("0123456789abcdef", 41000), IPv4: "10.12.0.11"},
	}}}
	a.mu.Unlock()
	a.onBridgeManagerUpdate(update)
	phones := a.othersInNetworks()
	if len(phones) != 1 || phones[0].Port != 41000 || phones[0].ViaAssistant || a.rt.lanRefreshing.Load() {
		t.Fatal("standalone change was hidden by the cached Assistant directory")
	}
}
