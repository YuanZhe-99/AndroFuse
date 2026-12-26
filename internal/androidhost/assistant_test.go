package androidhost

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YuanZhe-99/MyGo-Helper/localipc"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/landisc"
	"github.com/YuanZhe-99/MyGo-Network/netaddr"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

type mockPhoneBridge struct {
	mu           sync.Mutex
	status       bridge.Status
	peers        []bridge.PeerRecord
	services     map[string]bridge.ServiceRegistration
	leases       map[string]bridge.LeaseRequest
	inbound      chan net.Conn
	watchCount   atomic.Int32
	activeWatch  atomic.Int32
	inboundReady atomic.Int32
}

func newMockPhoneBridge(st bridge.Status, peers []bridge.PeerRecord) *mockPhoneBridge {
	return &mockPhoneBridge{
		status:   st,
		peers:    peers,
		services: make(map[string]bridge.ServiceRegistration),
		leases:   make(map[string]bridge.LeaseRequest),
		inbound:  make(chan net.Conn, 4),
	}
}

func (m *mockPhoneBridge) Status(_ context.Context, _ bridge.Caller) (bridge.Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, nil
}

func (m *mockPhoneBridge) Peers(_ context.Context, _ bridge.Caller) ([]bridge.PeerRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.peers), nil
}

func (m *mockPhoneBridge) Resolve(_ context.Context, _ bridge.Caller, _ bridge.ResolveQuery) ([]bridge.PeerRecord, error) {
	return m.Peers(context.Background(), bridge.Caller{})
}

func (m *mockPhoneBridge) Watch(ctx context.Context, _ bridge.Caller, send func(bridge.WatchEvent) error) error {
	m.watchCount.Add(1)
	m.activeWatch.Add(1)
	defer m.activeWatch.Add(-1)
	m.mu.Lock()
	st := m.status
	peers := slices.Clone(m.peers)
	m.mu.Unlock()
	if err := send(bridge.WatchEvent{Kind: "snapshot", Status: &st, Peers: peers}); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func (m *mockPhoneBridge) RegisterService(_ context.Context, _ bridge.Caller, connID string, reg bridge.ServiceRegistration) error {
	m.mu.Lock()
	m.services[connID] = reg
	m.mu.Unlock()
	return nil
}

func (m *mockPhoneBridge) UnregisterService(_ context.Context, _ bridge.Caller, connID string, _ bridge.ServiceRegistration) error {
	m.mu.Lock()
	delete(m.services, connID)
	m.mu.Unlock()
	return nil
}

func (m *mockPhoneBridge) AcquireLease(_ context.Context, _ bridge.Caller, connID string, req bridge.LeaseRequest) error {
	m.mu.Lock()
	m.leases[connID] = req
	m.mu.Unlock()
	return nil
}

func (m *mockPhoneBridge) ReleaseLease(_ context.Context, _ bridge.Caller, connID string, _ string) error {
	m.mu.Lock()
	delete(m.leases, connID)
	m.mu.Unlock()
	return nil
}

func (m *mockPhoneBridge) HandleSOCKS5(_ context.Context, _ bridge.Caller, conn net.Conn) error {
	return conn.Close()
}

func (m *mockPhoneBridge) HandleListenAccept(ctx context.Context, _ bridge.Caller, _ string, req bridge.ListenRequest, conn net.Conn) error {
	m.inboundReady.Add(1)
	defer m.inboundReady.Add(-1)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case peerConn := <-m.inbound:
		defer peerConn.Close()
		defer conn.Close()
		if err := bridge.WriteForwardAck(conn, bridge.ForwardHeader{
			Service:    req.Service,
			Proto:      "tcp",
			LocalPort:  req.Port,
			RemoteAddr: "100.88.2.5:54321",
		}); err != nil {
			return err
		}
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(peerConn, conn)
			close(done)
		}()
		_, _ = io.Copy(conn, peerConn)
		<-done
		return nil
	}
}

func (m *mockPhoneBridge) HandleForward(_ context.Context, _ bridge.Caller, _ bridge.ForwardHeader, _ net.Conn) error {
	return nil
}

func (m *mockPhoneBridge) OnDisconnect(connID string) {
	m.mu.Lock()
	delete(m.services, connID)
	delete(m.leases, connID)
	m.mu.Unlock()
}

func newPipeClientForTest(t *testing.T, h bridge.Handler) *bridge.Client {
	t.Helper()
	srv := bridge.NewServer(h, localipc.Permissions{})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return bridge.NewClient(func(_ context.Context) (net.Conn, error) {
		c1, c2 := net.Pipe()
		go srv.ServeConn(ctx, c2, bridge.Caller{UID: 1000, PID: 1})
		return c1, nil
	})
}

func TestUnifiedNodeIDHotUpdateAndLegacyPCUpgrade(t *testing.T) {
	dir := t.TempDir()
	h := New(dir, nil)

	// Seed a pre-v0.4.0 legacy 8-hex MeshID and a legacy 8-hex paired PC with stale invalid endpoints.
	h.mu.Lock()
	h.cfg.MeshID = "deadbeef"
	h.saveConfigLocked()
	h.mu.Unlock()

	tok, err := h.issueToken(companion.PairRequest{ComputerID: "aa11bb22", ClientName: "LegacyPC"})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate live Android MyGoIdentityConsensus convergence without restarting Host.
	converged := nodeid.Derive("android", "converged-phone-id")
	h.OnNodeIDConverged(converged)
	if h.NodeIDHex() != converged.Hex() || h.NodeIDFormatted() != converged.Format() {
		t.Fatalf("OnNodeIDConverged did not update live NodeID: hex=%q fmt=%q", h.NodeIDHex(), h.NodeIDFormatted())
	}
	if h.Config().LegacyMeshID != "deadbeef" {
		t.Fatalf("LegacyMeshID = %q, want deadbeef", h.Config().LegacyMeshID)
	}

	// Legacy PC connects with its existing token and new 16-hex NodeID -> upgraded in place!
	pcNode := nodeid.Derive("desktop", "upgraded-pc")
	if !h.checkToken(companion.AuthRequest{
		Token:      tok,
		ComputerID: pcNode.Hex(),
		NodeID:     pcNode.Hex(),
		ClientName: "UpgradedPC",
	}) {
		t.Fatal("existing legacy PC token must remain valid on upgrade")
	}
	comps := h.Computers()
	if len(comps) != 1 || comps[0].ID != pcNode.Hex() || comps[0].NodeID != pcNode.Hex() {
		t.Fatalf("expected in-place upgrade to unified NodeID, got %+v", comps)
	}

	// Synced PC endpoints must strip sentinels/Fake-IPs/bare zones and survive reload cleanly.
	if !h.checkToken(companion.AuthRequest{Token: tok, NodeID: pcNode.Hex(), AdvertisedEndpoints: []string{
		"192.168.1.44:35000",
		"pc.tail1234.ts.net:35000",
		"100.100.100.2:35000",
		"198.18.0.1:35000",
		"tail1234.ts.net:35000",
	}}) {
		t.Fatal("endpoint sync failed")
	}
	comps = h.Computers()
	wantEps := []string{"192.168.1.44:35000", "pc.tail1234.ts.net:35000"}
	if !slices.Equal(comps[0].AdvertisedEndpoints, wantEps) {
		t.Fatalf("noteComputerEndpoints = %v, want %v", comps[0].AdvertisedEndpoints, wantEps)
	}

	// Inject a stale invalid endpoint directly on disk to verify loadConfig purges it.
	cfgPath := filepath.Join(dir, "companion.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var diskCfg Config
	if err := json.Unmarshal(raw, &diskCfg); err != nil {
		t.Fatal(err)
	}
	diskCfg.Computers[0].AdvertisedEndpoints = append(diskCfg.Computers[0].AdvertisedEndpoints, "100.100.100.53:35000", "et.net:35000")
	patched, _ := json.MarshalIndent(diskCfg, "", "  ")
	if err := os.WriteFile(cfgPath, patched, 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded := New(dir, nil)
	if !slices.Equal(reloaded.Computers()[0].AdvertisedEndpoints, wantEps) {
		t.Fatalf("loadConfig failed to purge stale invalid endpoints: %v", reloaded.Computers()[0].AdvertisedEndpoints)
	}
}

func TestAndroidHostAssistantArbitrationAndModeBInbound(t *testing.T) {
	dir := t.TempDir()
	h := New(dir, nil)
	h.mu.Lock()
	h.cfg.ListenPort = 0
	h.cfg.Standby = true
	h.cfg.Mesh = &MeshSettings{
		NetworkName: "family-net",
		Label:       "Family",
	}
	h.mu.Unlock()

	pubID := mesh.PublicNetID("family-net", "")
	mockHub := newMockPhoneBridge(bridge.Status{
		Capabilities: []string{bridge.CapabilityListenTCP},
		Dataplane:    bridge.DataplaneAndroidUserspace,
		CallerRouted: false,
		Networks: []bridge.NetworkStatus{
			{ID: "hub-et", Name: "Family", Kind: "easytier", PublicNetID: pubID, Connected: true, SelfIPv4: "10.126.126.9", MagicDNSDomain: "phone.et.net", ScopedDomain: "phone.family.mygo.internal", PeerCount: 2},
			{ID: "hub-ts", Name: "Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.88.2.9", MagicDNSDomain: "phone.tail8888.ts.net", PeerCount: 3},
		},
	}, nil)
	h.SetAssistantClient(newPipeClientForTest(t, mockHub), arbitrator.Options{Debounce: 100 * time.Millisecond})

	if err := h.StartServer(); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer func() { _ = h.StopServer() }()

	// Wait briefly for event-driven bridge.Manager OpWatch to reconcile Mode B inbound,
	// service registration, and duplicate-network arbitration — with ZERO idle AcquireLease!
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mockHub.mu.Lock()
		nSvc := len(mockHub.services)
		mockHub.mu.Unlock()
		if h.MeshDelegated() && nSvc > 0 && mockHub.inboundReady.Load() > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !h.MeshDelegated() {
		t.Fatal("expected matching built-in EasyTier network to be delegated to EasyTier MyGo")
	}
	snap := h.AssistantSnapshot()
	if !snap.Available || !snap.AndroidNonVPN {
		t.Fatalf("expected Android non-VPN coexistence mode in snapshot: %+v", snap)
	}
	mockHub.mu.Lock()
	nSvc, nLease := len(mockHub.services), len(mockHub.leases)
	var registered bridge.ServiceRegistration
	for _, s := range mockHub.services {
		registered = s
	}
	mockHub.mu.Unlock()
	if nSvc == 0 || registered.Port != uint16(h.ListenPort()) || registered.Meta["kind"] != mesh.KindPhone {
		t.Fatalf("unexpected service registration: count=%d reg=%+v listenPort=%d", nSvc, registered, h.ListenPort())
	}
	if nLease != 0 {
		t.Fatalf("idle Android Companion must hold 0 hub AcquireLease (got %d)", nLease)
	}

	// Acquiring stream activity holds a hub AcquireLease strictly while active and releases immediately.
	rel := h.acquireStreamActivity()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mockHub.mu.Lock()
		nLease = len(mockHub.leases)
		mockHub.mu.Unlock()
		if nLease > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if nLease == 0 {
		t.Fatal("expected active stream to acquire hub wake lease")
	}
	rel()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mockHub.mu.Lock()
		nLease = len(mockHub.leases)
		mockHub.mu.Unlock()
		if nLease == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if nLease != 0 {
		t.Fatalf("expected hub wake lease released immediately after stream end, got %d", nLease)
	}

	// Verify Channel 3 AdvertisedEndpoints STILL broadcast Tailscale & EasyTier IPs and FQDNs
	// (100.x.y.z, 10.x.y.z, *.ts.net, *.et.net) even while Channel 1 (EasyTier MyGo) is active!
	addrs := h.DetectedLocalAddresses()
	for _, want := range []string{"phone.tail8888.ts.net", "phone.et.net", "phone.family.mygo.internal", "100.88.2.9", "10.126.126.9"} {
		if !slices.Contains(addrs, want) {
			t.Fatalf("DetectedLocalAddresses missing %q (Channel 3 must broadcast overlay IP/FQDN even when Channel 1 active): %v", want, addrs)
		}
	}

	// Push a virtual inbound TLS connection through Mode B ListenInbound and authenticate!
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		mockHub.inbound <- c
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := companion.Dial(ctx, ln.Addr().String(), h.Config().Token, h.srv.Fingerprint())
	if err != nil {
		t.Fatalf("Dial over Mode B ListenInbound: %v", err)
	}
	defer cl.Close()
	st, err := cl.GetStatus(ctx)
	if err != nil || !st.MeshRunning || st.NodeID == "" || len(st.AdvertisedEndpoints) == 0 {
		t.Fatalf("unexpected status over Mode B ListenInbound: %+v err=%v", st, err)
	}

	// Render Companion view across en/zh-Hans, light/dark with Assistant + non-VPN + delegated state.
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(func() { RenderCompanionView(h) }, 412, 1600)
			tt.SetDark(dark)
			tt.Frame()
			tt.Frame()
			if !tt.HasText(h.NodeIDFormatted()) {
				t.Fatalf("%s dark=%v: missing unified 4x4 NodeID %q", lang, dark, h.NodeIDFormatted())
			}
			if !tt.HasText(L.NetAssistantNonVPN()) {
				t.Fatalf("%s dark=%v: missing Android non-VPN coexistence pill", lang, dark)
			}
			if !tt.HasText(L.NetDelegatedBadge()) {
				t.Fatalf("%s dark=%v: missing Managed by EasyTier MyGo badge", lang, dark)
			}
			if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
				t.Fatalf("%s dark=%v: reactive issues untracked=%v static=%v", lang, dark, tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}
}

// TestAndroidHostInboundForwardOnVPNExclusion verifies that when EasyTier MyGo runs in
// DataplaneAndroidVPN with CallerRouted=false (AndroFuse excluded from VPN), ListenInbound
// still accepts and serves TLS 1.3 Companion connections cleanly.
func TestAndroidHostInboundForwardOnVPNExclusion(t *testing.T) {
	h := New(t.TempDir(), nil)
	h.mu.Lock()
	h.cfg.ListenPort = 0
	h.mu.Unlock()

	mockHub := newMockPhoneBridge(bridge.Status{
		Dataplane:    bridge.DataplaneAndroidVPN,
		Capabilities: []string{bridge.CapabilityListenTCP},
		CallerRouted: false,
		Networks: []bridge.NetworkStatus{
			{ID: "hub-ts", Name: "Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.88.2.9", PeerCount: 2},
		},
	}, nil)
	h.SetAssistantClient(newPipeClientForTest(t, mockHub), arbitrator.Options{Debounce: 100 * time.Millisecond})

	if err := h.StartServer(); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer func() { _ = h.StopServer() }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		mockHub.inbound <- c
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cl, err := companion.Dial(ctx, ln.Addr().String(), h.Config().Token, h.srv.Fingerprint())
	if err != nil {
		t.Fatalf("Dial over VPN-excluded ListenInbound: %v", err)
	}
	_ = cl.Close()
}

// TestAndroidHostBackgroundPassiveInboundAndSuspend verifies zero-timer Android power saving:
//  1. With Standby==true, leaving foreground closes OpWatch while keeping ServiceRegistration
//     and userspace ListenInbound alive with 0 idle AcquireLease (BackgroundPassiveInbound).
//  2. With Standby==false, leaving foreground tears down OpWatch/Service/ListenInbound and
//     invokes CloseBridge (OnIdleSuspend) for 0 mAh Android Cached-App Freezer suspension.
func TestAndroidHostBackgroundPassiveInboundAndSuspend(t *testing.T) {
	h := New(t.TempDir(), nil)
	var closeBridgeCalls atomic.Int32
	h.mu.Lock()
	h.cfg.ListenPort = 0
	h.cfg.Standby = true
	h.idleGrace = 40 * time.Millisecond
	h.onIdleSuspend = func() { closeBridgeCalls.Add(1) }
	h.mu.Unlock()

	mockHub := newMockPhoneBridge(bridge.Status{
		Capabilities: []string{bridge.CapabilityListenTCP},
		Dataplane:    bridge.DataplaneAndroidUserspace,
		CallerRouted: false,
		Networks: []bridge.NetworkStatus{
			{ID: "hub-ts", Name: "Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.88.2.9", PeerCount: 2},
		},
	}, nil)
	h.SetAssistantClient(newPipeClientForTest(t, mockHub), arbitrator.Options{Debounce: 100 * time.Millisecond})

	if err := h.StartServer(); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer func() { _ = h.StopServer() }()

	// Wait for active foreground OpWatch + ServiceRegistration + ListenInbound.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		mockHub.mu.Lock()
		nSvc := len(mockHub.services)
		mockHub.mu.Unlock()
		if mockHub.activeWatch.Load() > 0 && nSvc > 0 && mockHub.inboundReady.Load() > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if mockHub.activeWatch.Load() == 0 {
		t.Fatal("expected active OpWatch in foreground")
	}

	// 1. Background with Standby==true -> BackgroundPassiveInbound: OpWatch closes, 0 AcquireLease,
	// ServiceRegistration + ListenInbound stay open, and CloseBridge is NOT called!
	h.SetForeground(false)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if mockHub.activeWatch.Load() == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if mockHub.activeWatch.Load() != 0 {
		t.Fatal("BackgroundPassiveInbound must close OpWatch after IdleGrace")
	}
	mockHub.mu.Lock()
	nSvc, nLease := len(mockHub.services), len(mockHub.leases)
	mockHub.mu.Unlock()
	if nSvc == 0 || nLease != 0 || mockHub.inboundReady.Load() == 0 || closeBridgeCalls.Load() != 0 {
		t.Fatalf("unexpected PassiveInbound state: svc=%d lease=%d inbound=%d closeBridge=%d", nSvc, nLease, mockHub.inboundReady.Load(), closeBridgeCalls.Load())
	}

	// Unsolicited inbound Companion TLS connection still works while in BackgroundPassiveInbound!
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			mockHub.inbound <- c
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	cl, err := companion.Dial(ctx, ln.Addr().String(), h.Config().Token, h.srv.Fingerprint())
	cancel()
	if err != nil {
		t.Fatalf("inbound Companion dial failed in BackgroundPassiveInbound: %v", err)
	}
	_ = cl.Close()

	// 2. Turn Standby off while backgrounded -> BackgroundSuspend tears down everything and invokes CloseBridge!
	h.SetStandby(false)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if closeBridgeCalls.Load() > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if closeBridgeCalls.Load() == 0 {
		t.Fatal("BackgroundSuspend must invoke CloseBridge (OnIdleSuspend) after IdleGrace")
	}
	mockHub.mu.Lock()
	nSvc, nLease = len(mockHub.services), len(mockHub.leases)
	mockHub.mu.Unlock()
	if nSvc != 0 || nLease != 0 || mockHub.activeWatch.Load() != 0 {
		t.Fatalf("expected all hub sessions closed on BackgroundSuspend: svc=%d lease=%d watch=%d", nSvc, nLease, mockHub.activeWatch.Load())
	}
}

// TestAndroidHostForegroundOnlyLANAdvertising verifies Channel 3 LAN mDNS (_mygo._tcp.local.):
//   - Starts advertising dynamic TCP port strictly while running AND Foreground == true.
//   - Immediately stops the UDP responder socket (TTL=0 goodbye) on SetForeground(false) for
//     zero background Wi-Fi multicast battery drain, even when Standby == true.
//   - Resumes advertising on SetForeground(true) and tears down completely on StopServer.
func TestAndroidHostForegroundOnlyLANAdvertising(t *testing.T) {
	uconn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("reserve ephemeral UDP port: %v", err)
	}
	lanPort := uconn.LocalAddr().(*net.UDPAddr).Port
	_ = uconn.Close()
	mcastAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(lanPort))
	loSnaps := func() ([]netaddr.InterfaceSnapshot, error) {
		return []netaddr.InterfaceSnapshot{{
			Name:  "lo",
			Flags: net.FlagUp | net.FlagLoopback | net.FlagMulticast,
			Addrs: []net.IPNet{{IP: net.IPv4(127, 0, 0, 1).To4(), Mask: net.CIDRMask(8, 32)}},
		}}, nil
	}

	h := New(t.TempDir(), nil)
	phoneID := nodeid.Derive("android", "lan-fg-only-phone")
	h.OnNodeIDConverged(phoneID)
	h.SetLANConfig(landisc.Config{
		MulticastAddr:      mcastAddr,
		AllowLoopback:      true,
		InterfaceSnapshots: loSnaps,
		QueryWindow:        200 * time.Millisecond,
	})

	if err := h.StartServer(); err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer func() { _ = h.StopServer() }()

	if !h.LANAdvertising() {
		t.Fatal("expected foreground running Companion to advertise over LAN mDNS")
	}

	// Independent querier discovers phone over _mygo._tcp.local. with actual dynamic port.
	pcID := nodeid.Derive("desktop", "lan-querier-pc")
	querier := landisc.New(landisc.Config{
		MulticastAddr:      mcastAddr,
		AllowLoopback:      true,
		InterfaceSnapshots: loSnaps,
		SelfNodeID:         func() nodeid.NodeID { return pcID },
		QueryWindow:        250 * time.Millisecond,
	})
	defer querier.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	peers, err := querier.Query(ctx, mesh.AssistantService)
	cancel()
	if err != nil || len(peers) == 0 {
		t.Fatalf("LAN mDNS query did not discover foreground Android Companion: peers=%+v err=%v", peers, err)
	}
	if peers[0].NodeID != phoneID || int(peers[0].Port) != h.ListenPort() || peers[0].Meta["kind"] != mesh.KindPhone {
		t.Fatalf("unexpected LAN peer: %+v (want nodeID=%s port=%d)", peers[0], phoneID.Hex(), h.ListenPort())
	}

	// Backgrounding immediately stops the UDP responder even when Standby == true!
	h.SetForeground(false)
	if h.LANAdvertising() {
		t.Fatal("Android Companion must stop LAN mDNS advertising immediately when leaving foreground")
	}

	// Returning to foreground resumes advertising cleanly.
	h.SetForeground(true)
	if !h.LANAdvertising() {
		t.Fatal("expected LAN mDNS advertising to resume when returning to foreground")
	}

	// StopServer tears down responder permanently.
	if err := h.StopServer(); err != nil {
		t.Fatalf("StopServer: %v", err)
	}
	if h.LANAdvertising() {
		t.Fatal("StopServer must close LAN mDNS responder")
	}
}
