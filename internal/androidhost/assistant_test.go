package androidhost

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/YuanZhe-99/MyGo-Helper/localipc"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

type mockPhoneBridge struct {
	mu       sync.Mutex
	status   bridge.Status
	peers    []bridge.PeerRecord
	services map[string]bridge.ServiceRegistration
	leases   map[string]bridge.LeaseRequest
	inbound  chan net.Conn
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

func (m *mockPhoneBridge) Watch(ctx context.Context, _ bridge.Caller, _ func(bridge.WatchEvent) error) error {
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
	h.noteComputerEndpoints(pcNode.Hex(), []string{
		"192.168.1.44:35000",
		"pc.tail1234.ts.net:35000",
		"100.100.100.2:35000",
		"198.18.0.1:35000",
		"tail1234.ts.net:35000",
	})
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

	// Wait briefly for runAssistantLoop to reconcile Mode B inbound, service registration, standby lease, and arbitration.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mockHub.mu.Lock()
		nSvc, nLease := len(mockHub.services), len(mockHub.leases)
		mockHub.mu.Unlock()
		if h.MeshDelegated() && nSvc > 0 && nLease > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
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
	mockHub.mu.Unlock()
	if nSvc == 0 || nLease == 0 {
		t.Fatalf("expected service registration (%d) and standby lease (%d)", nSvc, nLease)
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
