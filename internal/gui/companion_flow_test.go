package gui

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
)

// TestAuthenticatedEndpointWithdrawal preserves explicit empty snapshots through restart and merging.
func TestAuthenticatedEndpointWithdrawal(t *testing.T) {
	const hash = "fixture"
	a := New("fixture", t.TempDir())
	a.localLANAddrs = []string{"self.fixture.local"}
	old := []string{"fixture.local:12345"}
	b := CompanionBinding{Fingerprint: "fixture", SealedToken: []byte("fixture-current"), AdvertisedEndpoints: old}
	a.remembered = []RememberedDevice{{HardwareHash: hash, Companion: &b}}
	check := func(want []string) {
		t.Helper()
		got := a.remembered[0].Companion.AdvertisedEndpoints
		if (got == nil) != (want == nil) || !slices.Equal(got, want) {
			t.Fatal("unexpected endpoint snapshot")
		}
	}
	stale := b
	stale.SealedToken = []byte("fixture-previous")
	a.syncCompanionEndpoints(hash, stale, []string{})
	a.syncCompanionEndpoints(hash, b, nil)
	check(old)
	earlier := time.Now().Add(-time.Minute)
	a.syncCompanionEndpoints(hash, b, []string{})
	check([]string{})
	if routes, _ := a.companionRoutes(t.Context(), hash, b); len(routes) != 0 {
		t.Fatal("dialed withdrawn endpoints from a stale binding snapshot")
	}
	a.syncActiveCompanionEndpoints(t.Context(), hash, b, old, earlier)
	check([]string{})
	a.loadDevices()
	check([]string{})
	a.remembered = append(a.remembered, RememberedDevice{HardwareHash: "mesh:fixture", Companion: &b})
	if !a.mergeMeshRememberedLocked(hash, b.Fingerprint, "", "") {
		t.Fatal("merge failed")
	}
	check([]string{})
	a.syncCompanionEndpoints(hash, b, old)
	check(old)
	a.syncCompanionEndpoints(hash, b, []string{""})
	check([]string{})
	a.syncCompanionEndpoints(hash, stale, old)
	check([]string{})
}

// TestPairWithdrawal checks that a fresh authenticated empty list wins over an earlier receipt.
func TestPairWithdrawal(t *testing.T) {
	old := []string{"fixture.local:12345"}
	res := companion.PairResponse{AdvertisedEndpoints: old, Status: &companion.DeviceStatus{AdvertisedEndpoints: old}}
	if !confirmPairIdentity(&res, companion.AuthResponse{AdvertisedEndpoints: []string{}}) || res.AdvertisedEndpoints == nil || len(res.AdvertisedEndpoints) != 0 {
		t.Fatal("withdrawal lost during pairing")
	}
}

// TestManualPortCancellation drives the manual form with a worker that returns success after cancellation.
func TestManualPortCancellation(t *testing.T) {
	a := &App{}
	a.addWizard.Open = true
	a.connect = connectFlow{Host: "fixture.local", ManualPort: "12345"}
	started := make(chan context.Context, 1)
	done := make(chan struct{})
	a.connectManualPort(func(ctx context.Context, host string, port int) {
		defer close(done)
		started <- ctx
		<-ctx.Done()
		a.finishConnect(ctx, "fixture", false, nil)
	})
	a.CancelConnect()
	select {
	case ctx := <-started:
		if ctx.Err() == nil {
			t.Fatal("manual worker was not canceled")
		}
	case <-time.After(time.Second):
		t.Fatal("manual worker was not started")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("manual worker remained blocked")
	}
	if a.pendingOpen != nil || a.connect.Phase != connectIdle {
		t.Fatal("late manual result was published")
	}
}

// TestConnectAttemptOwnership covers cancellation before a late success and resubmission.
func TestConnectAttemptOwnership(t *testing.T) {
	a := &App{}
	a.connect.Input = "fixture"
	old, stop := a.beginConnect(time.Minute, "fixture", 0)
	defer stop()
	a.CancelConnect()
	if old.Err() == nil {
		t.Fatal("cancel did not reach the worker")
	}
	next, cancel := a.beginConnect(time.Minute, "fixture", 0)
	defer cancel()
	a.finishConnect(old, "fixture", false, nil)
	a.connectProgress(old, func() { a.connect.Port = 1234 })
	if a.pendingOpen != nil || a.connect.Phase != connectLooking || a.connect.Port != 0 || next.Err() != nil {
		t.Fatal("old attempt changed new request")
	}
	a.connect.Input = "other"
	a.finishConnect(next, "fixture", false, nil)
	if a.pendingOpen != nil {
		t.Fatal("opened a replaced target")
	}
	a.addWizard.Open = true
	closed, release := a.beginConnect(time.Minute, "fixture", 0)
	defer release()
	a.cancelWizardConnectLocked()
	a.finishConnect(closed, "fixture", false, nil)
	if closed.Err() == nil || a.pendingOpen != nil {
		t.Fatal("wizard closed with a live request")
	}
}

// TestScopedAssistantPorts ensures sibling paths cannot borrow service registrations.
func TestScopedAssistantPorts(t *testing.T) {
	id, err := nodeid.Parse("0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	peer := bridge.PeerRecord{NodeID: id, Paths: []bridge.PeerPath{
		{NetworkID: "a", ScopedDomain: "fixture-a.local", Services: []bridge.ServiceRegistration{{Service: mesh.AssistantService, Port: 12345}}},
		{NetworkID: "b", ScopedDomain: "fixture-b.local", Services: []bridge.ServiceRegistration{{Service: mesh.AssistantService, Port: 12346}}, RTTMs: 53},
	}}
	routes := assistantPhoneRoutes(mesh.AssistantSnapshot{Enabled: true, Available: true, Peers: []bridge.PeerRecord{peer}}, CompanionBinding{NodeID: id.Hex()})
	if len(routes) != 2 || routes[0].network != "a" || routes[0].port != 12345 || routes[1].network != "b" || routes[1].port != 12346 || routes[1].latencyMs != 53 {
		t.Fatal("path and service association lost")
	}
}

// TestAuthenticatedWinner returns the successful candidate's measurements after a TLS failure.
func TestAuthenticatedWinner(t *testing.T) {
	const token = "fixture-network"
	srv, err := companion.NewServer(token, "fixture", "17", 37, companion.Handler{
		AdvertisedEndpoints: func() []string { return []string{} },
		GetPermissions:      func() companion.Permissions { return companion.Permissions{Telemetry: true} },
		GetStatus:           func() companion.DeviceStatus { return companion.DeviceStatus{AdvertisedEndpoints: []string{}} },
	})
	if err != nil {
		t.Fatal(err)
	}
	listen := net.JoinHostPort(net.IPv4(127, 0, 0, 1).String(), "0")
	if err = srv.Listen(listen); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go srv.Serve(ctx)
	dead, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	go func() {
		if c, e := dead.Accept(); e == nil {
			_ = c.Close()
		}
	}()
	b := CompanionBinding{Fingerprint: srv.Fingerprint(), AdvertisedEndpoints: []string{"fixture.local:12345"}}
	a := New("fixture", t.TempDir())
	a.localLANAddrs = []string{"self.fixture.local"}
	a.remembered = []RememberedDevice{{HardwareHash: "fixture", Companion: &b}}
	paths := []companionRoute{{addr: dead.Addr().String(), network: "a", isMesh: true, direct: true, latencyMs: 9}, {addr: srv.Addr(), network: "b", isMesh: true, latencyMs: 64}}
	c, addr, winner, err := a.dialCompanionRoutes(ctx, "fixture", b, token, paths, false)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if addr != srv.Addr() || winner != paths[1] {
		t.Fatal("returned a different path from the authenticated socket")
	}
	if eps := a.remembered[0].Companion.AdvertisedEndpoints; eps == nil || len(eps) != 0 {
		t.Fatal("auth withdrawal lost")
	}
	a.syncCompanionEndpoints("fixture", b, b.AdvertisedEndpoints)
	if _, err := a.authenticatedStatus(ctx, a.remembered[0], c); err != nil {
		t.Fatal(err)
	}
	if eps := a.remembered[0].Companion.AdvertisedEndpoints; eps == nil || len(eps) != 0 {
		t.Fatal("status withdrawal lost")
	}
}

// TestStreamProfileForRoute keeps unknown RTT and unverified directness out of the fast tier.
func TestStreamProfileForRoute(t *testing.T) {
	a := &App{}
	a.diag.SelfCheck.HEVCHWDecoder = true
	for _, tc := range []struct {
		route     companionRoute
		rate, fps int
		relay     bool
	}{
		{companionRoute{directLAN: true}, 6_000_000, 60, false},
		{companionRoute{isMesh: true, builtin: true, direct: true, latencyMs: 9}, 5_000_000, 60, false},
		{companionRoute{isMesh: true, builtin: true, direct: true}, 2_000_000, 30, false},
		{companionRoute{isMesh: true, viaAssistant: true, latencyMs: 9}, 2_000_000, 30, false},
		{companionRoute{isMesh: true, builtin: true, latencyMs: 50}, 1_000_000, 30, true},
	} {
		rate, fps, _, codec, _, relay := a.streamProfileForRoute(tc.route, false)
		if rate != tc.rate || fps != tc.fps || relay != tc.relay || relay && codec != "h265" {
			t.Fatalf("unexpected profile %d/%d/%s/%t", rate, fps, codec, relay)
		}
	}
}

// TestHealthFlightOwnership rejects late results after cancellation or a newer observation.
func TestHealthFlightOwnership(t *testing.T) {
	r := RememberedDevice{HardwareHash: "fixture", Companion: &CompanionBinding{Fingerprint: "fixture"}}
	a := &App{remembered: []RememberedDevice{r}}
	ctx, cancel := context.WithCancel(t.Context())
	old := a.beginHealth(ctx, r)
	if old == nil || a.beginHealth(t.Context(), r) != nil {
		t.Fatal("concurrent checks were not merged")
	}
	cancel()
	next := a.beginHealth(t.Context(), r)
	if next == nil || a.healthCurrentLocked(r, old) {
		t.Fatal("canceled request still owns health")
	}
	a.finishHealth(r, old)
	if !a.healthCurrentLocked(r, next) {
		t.Fatal("old cleanup removed new owner")
	}
	a.companionSeen = map[string]time.Time{r.HardwareHash: time.Now()}
	if a.healthCurrentLocked(r, next) {
		t.Fatal("stale failure can erase newer observation")
	}
	a.remembered[0].AutoReconnect = true
	changed := a.reserveHealth(t.Context(), r, healthTopology)
	if changed == nil || next.ctx.Err() == nil {
		t.Fatal("topology change lost to older probe")
	}
	a.finishHealth(r, next)
	if !a.healthCurrentLocked(r, changed) {
		t.Fatal("superseded cleanup removed newer probe")
	}
	a.finishHealth(r, changed)
}

// TestHealthSyncedOnly checks opt-out and endpoint filtering without dialing.
func TestHealthSyncedOnly(t *testing.T) {
	a := &App{}
	r := RememberedDevice{HardwareHash: "fixture", Companion: &CompanionBinding{AdvertisedEndpoints: []string{"fixture.local:12345"}}}
	if a.shouldPollCompanion(r) {
		t.Fatal("disabled reconnect")
	}
	r.AutoReconnect = true
	if !a.shouldPollCompanion(r) {
		t.Fatal("synced route ignored")
	}
	r.Companion.AdvertisedEndpoints = []string{""}
	if a.shouldPollCompanion(r) {
		t.Fatal("empty endpoint scheduled")
	}
}

// TestBuiltinRouteQuality keeps overlapping destinations separate by network.
func TestBuiltinRouteQuality(t *testing.T) {
	const id = "0123456789abcdef"
	a := &App{netViews: map[string]netView{}}
	for _, n := range []string{"b", "a"} {
		a.netViews[n] = netView{Status: mesh.Status{Running: true}, Info: mesh.Info{Peers: []mesh.Peer{{Hostname: mesh.PhoneMeshHostname(id, 12345), IPv4: "192.0.2.1", Direct: n == "a", Latency: 48}}}}
	}
	paths := a.builtinPhoneRoutes(CompanionBinding{NodeID: id})
	if len(paths) != 2 || paths[0].network != "a" || !paths[0].direct || paths[1].network != "b" || paths[1].direct || paths[1].latencyMs != 48 {
		t.Fatal("lost network or borrowed route quality")
	}
}

// TestAssistantPhoneRoutes preserves IPv6-only peers and unknown measurements.
func TestAssistantPhoneRoutes(t *testing.T) {
	id, err := nodeid.Parse("0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	snap := mesh.AssistantSnapshot{Enabled: true, Available: true, Peers: []bridge.PeerRecord{
		{NodeID: id, NetworkIDs: []string{"a"}, ScopedDomain: "fixture.local", RTTMs: 9},
		{NodeID: id, NetworkIDs: []string{"b"}, IPv6s: []string{net.IP{0xfd, 15: 1}.String()}},
	}}
	paths := assistantPhoneRoutes(snap, CompanionBinding{NodeID: id.Hex(), Port: 12345})
	if len(paths) != 2 || paths[0].network != "a" || paths[1].network != "b" || paths[0].latencyMs != 9 || paths[1].latencyMs != 0 || paths[1].direct {
		t.Fatal("lost peer or assumed direct path")
	}
}

// TestDiscoveryOnlyHealth checks the LAN candidate used after authenticated presence expires.
func TestDiscoveryOnlyHealth(t *testing.T) {
	id, err := nodeid.Parse("0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	b := CompanionBinding{NodeID: id.Hex()}
	snap := peerdisc.Snapshot{ByNetwork: map[string][]peerdisc.DiscoveredPeer{peerdisc.LANNetworkID: {{NodeID: id, Endpoints: []peerdisc.DiscoveredEndpoint{{Channel: peerdisc.ChannelLAN, Host: "fixture.local", Port: 12345}}}}}}
	routes := discoveredLANRoutes(snap, b)
	if len(routes) != 1 || !routes[0].directLAN || routes[0].port != 12345 {
		t.Fatal("missing LAN endpoint")
	}
	if len(discoveredLANRoutes(peerdisc.Snapshot{}, b)) != 0 {
		t.Fatal("expired LAN endpoint retained")
	}
	snap.ValidUntil = time.Now().Add(time.Minute)
	r := RememberedDevice{HardwareHash: "fixture", Companion: &b, AutoReconnect: true}
	a := &App{peerDiscSnap: snap, companionSeen: map[string]time.Time{r.HardwareHash: time.Now().Add(-time.Minute)}}
	if !a.shouldPollCompanion(r) || a.compHashConnected(r.HardwareHash) {
		t.Fatal("LAN discovery must schedule authentication without asserting presence")
	}
	r.AutoReconnect = false
	if a.shouldPollCompanion(r) {
		t.Fatal("discovery bypassed reconnect preference")
	}
}
