package gui

import (
	"context"
	"encoding/json"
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

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	L "github.com/YuanZhe-99/AndroFuse/locales"
)

type guiMockBridge struct {
	mu       sync.Mutex
	status   bridge.Status
	peers    []bridge.PeerRecord
	services map[string]bridge.ServiceRegistration
	leases   map[string]bridge.LeaseRequest
}

func (m *guiMockBridge) Status(_ context.Context, _ bridge.Caller) (bridge.Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, nil
}

func (m *guiMockBridge) Peers(_ context.Context, _ bridge.Caller) ([]bridge.PeerRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.peers), nil
}

func (m *guiMockBridge) Resolve(_ context.Context, _ bridge.Caller, _ bridge.ResolveQuery) ([]bridge.PeerRecord, error) {
	return m.Peers(context.Background(), bridge.Caller{})
}

func (m *guiMockBridge) Watch(ctx context.Context, _ bridge.Caller, _ func(bridge.WatchEvent) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func (m *guiMockBridge) RegisterService(_ context.Context, _ bridge.Caller, connID string, reg bridge.ServiceRegistration) error {
	m.mu.Lock()
	if m.services == nil {
		m.services = map[string]bridge.ServiceRegistration{}
	}
	m.services[connID] = reg
	m.mu.Unlock()
	return nil
}

func (m *guiMockBridge) UnregisterService(_ context.Context, _ bridge.Caller, connID string, _ bridge.ServiceRegistration) error {
	m.mu.Lock()
	delete(m.services, connID)
	m.mu.Unlock()
	return nil
}

func (m *guiMockBridge) AcquireLease(_ context.Context, _ bridge.Caller, connID string, req bridge.LeaseRequest) error {
	m.mu.Lock()
	if m.leases == nil {
		m.leases = map[string]bridge.LeaseRequest{}
	}
	m.leases[connID] = req
	m.mu.Unlock()
	return nil
}

func (m *guiMockBridge) ReleaseLease(_ context.Context, _ bridge.Caller, connID string, _ string) error {
	m.mu.Lock()
	delete(m.leases, connID)
	m.mu.Unlock()
	return nil
}

func (m *guiMockBridge) HandleSOCKS5(_ context.Context, _ bridge.Caller, conn net.Conn) error {
	return conn.Close()
}

func (m *guiMockBridge) HandleListenAccept(ctx context.Context, _ bridge.Caller, _ string, _ bridge.ListenRequest, _ net.Conn) error {
	<-ctx.Done()
	return ctx.Err()
}

func (m *guiMockBridge) HandleForward(_ context.Context, _ bridge.Caller, _ bridge.ForwardHeader, _ net.Conn) error {
	return nil
}

func (m *guiMockBridge) OnDisconnect(connID string) {
	m.mu.Lock()
	delete(m.services, connID)
	delete(m.leases, connID)
	m.mu.Unlock()
}

func newGUIPipeBridge(t *testing.T, h bridge.Handler) *bridge.Client {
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

func TestURLAnd4x4NodeIDDirectConnectAndEndpointPurge(t *testing.T) {
	// URL & domain parsing in ConnectByAddress helpers.
	for _, tc := range []struct {
		in   string
		host string
		port int
		ok   bool
	}{
		{"https://phone.tail12345.ts.net:34567/dex", "phone.tail12345.ts.net", 34567, true},
		{"http://192.168.1.20:41235", "192.168.1.20", 41235, true},
		{"tcp://phone.local:37000", "phone.local", 37000, true},
		{"androfuse://phone.home.mygo.internal:36000", "phone.home.mygo.internal", 36000, true},
	} {
		if !looksLikeAddress(tc.in) {
			t.Errorf("looksLikeAddress(%q) = false, want true", tc.in)
		}
		h, p, ok := splitAddress(tc.in)
		if h != tc.host || p != tc.port || ok != tc.ok {
			t.Errorf("splitAddress(%q) = (%q,%d,%v), want (%q,%d,%v)", tc.in, h, p, ok, tc.host, tc.port, tc.ok)
		}
	}

	// Verify loadDevices actively purges stale invalid LANHost & AdvertisedEndpoints on boot.
	dir := t.TempDir()
	staleDevices := []RememberedDevice{{
		HardwareHash: "hw-stale",
		Name:         "Fold8",
		Companion: &CompanionBinding{
			Port:        34567,
			Fingerprint: "AA:BB",
			SealedToken: []byte("tok"),
			LANHost:     "100.100.100.2", // Fusion sentinel -> must be purged
			AdvertisedEndpoints: []string{
				"192.168.1.25:34567",
				"phone.tail12345.ts.net:34567",
				"100.100.100.2:34567",
				"198.18.0.1:34567",
				"tail12345.ts.net:34567",
				"et.net:34567",
			},
		},
	}}
	raw, _ := json.MarshalIndent(staleDevices, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "devices.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	a := New("test", dir)
	r, ok := a.RememberedFor("hw-stale")
	if !ok || r.Companion == nil {
		t.Fatal("missing loaded device")
	}
	if r.Companion.LANHost != "" {
		t.Fatalf("stale sentinel LANHost was not purged: %q", r.Companion.LANHost)
	}
	wantEps := []string{"192.168.1.25:34567", "phone.tail12345.ts.net:34567"}
	if !slices.Equal(r.Companion.AdvertisedEndpoints, wantEps) {
		t.Fatalf("AdvertisedEndpoints after loadDevices = %v, want %v", r.Companion.AdvertisedEndpoints, wantEps)
	}
	if matched, ok := a.rememberedAtAddress("phone.tail12345.ts.net"); !ok || matched.HardwareHash != "hw-stale" {
		t.Fatalf("rememberedAtAddress failed to match synced Tailscale FQDN: %+v ok=%v", matched, ok)
	}
}

func TestAssistantTailscaleUserspaceRoutingArbitrationAndUI(t *testing.T) {
	dir := t.TempDir()
	a := New("test", dir)
	defer a.stopAssistant()

	phoneNode := nodeid.Derive("android", "gui-tailscale-phone")
	pubID := mesh.PublicNetID("studio-mesh", "")

	a.mu.Lock()
	a.prefs.Mesh = &MeshPrefs{
		Networks: []MeshNetwork{{
			ID:          "net-studio",
			Label:       "Studio Mesh",
			NetworkName: "studio-mesh",
			Join:        true,
		}},
	}
	a.localLANAddrs = []string{"192.168.10.5", "workstation.local", "workstation.tail9999.ts.net"}
	a.remembered = []RememberedDevice{{
		HardwareHash:  "hw-fold8",
		Name:          "Galaxy Z Fold8",
		NodeID:        phoneNode.Hex(),
		AutoReconnect: true,
		Companion: &CompanionBinding{
			Port:        34567,
			Fingerprint: "11:22:33",
			SealedToken: []byte("sealed"),
			NodeID:      phoneNode.Hex(),
		},
	}}
	a.mu.Unlock()

	hub := &guiMockBridge{
		status: bridge.Status{
			Dataplane:    bridge.DataplaneUserspaceSOCKS5,
			CallerRouted: false,
			Networks: []bridge.NetworkStatus{
				{ID: "hub-et", Name: "Studio Mesh", Kind: "easytier", PublicNetID: pubID, Connected: true, SelfIPv4: "10.126.126.1", PeerCount: 2},
				{ID: "hub-ts", Name: "Work Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.77.1.1", MagicDNSDomain: "workstation.tail9999.ts.net", PeerCount: 3},
			},
		},
		peers: []bridge.PeerRecord{{
			NodeID:       phoneNode,
			DisplayName:  "Galaxy Z Fold8",
			IPv4s:        []string{"100.77.1.9"},
			ScopedDomain: "fold8.tail9999.ts.net",
			NetworkIDs:   []string{"hub-ts"},
			RTTMs:        12,
			Services: []bridge.ServiceRegistration{{
				AppID:   mesh.AssistantAppID,
				AppName: mesh.AssistantAppName,
				Service: mesh.AssistantService,
				Port:    34567,
				Meta:    map[string]string{"kind": mesh.KindPhone, "node_id": phoneNode.Hex(), "name": "Galaxy Z Fold8"},
			}},
		}},
	}
	a.SetAssistantClient(newGUIPipeBridge(t, hub), arbitrator.Options{Debounce: 100 * time.Millisecond})

	// Reconcile must delegate matching built-in EasyTier network without starting core.
	a.reconcileAssistant(context.Background())
	a.mu.Lock()
	nv := a.netViews["net-studio"]
	a.mu.Unlock()
	if !nv.Delegated || nv.MatchedHubNetID != "hub-et" {
		t.Fatalf("expected net-studio delegated to hub-et, got %+v", nv)
	}

	// JoinNetwork must keep net-studio delegated without requiring core library.
	a.JoinNetwork("net-studio")
	a.mu.Lock()
	nvAfterJoin := a.netViews["net-studio"]
	a.mu.Unlock()
	if !nvAfterJoin.Delegated {
		t.Fatalf("JoinNetwork lost delegation: %+v", nvAfterJoin)
	}

	// companionRoutes must resolve paired phone across Tailscale via userspace BridgeForwarder.
	routes, err := a.companionRoutes(context.Background(), "hw-fold8", *a.remembered[0].Companion)
	if err != nil || len(routes) == 0 {
		t.Fatalf("companionRoutes over Tailscale userspace failed: routes=%+v err=%v", routes, err)
	}
	if !routes[0].viaAssistant || !routes[0].isMesh || !a.isMeshRoute(routes[0].addr) {
		t.Fatalf("expected Assistant userspace forwarder route, got %+v", routes[0])
	}

	// Stream profile must treat low-latency Tailscale Assistant peer as direct (not relayed!),
	// even when b.MeshHost is empty.
	br, fps, _, _, _, relayed := a.companionStreamProfile(*a.remembered[0].Companion, routes[0].addr, true)
	if relayed || br != 6_000_000 || fps != 60 {
		t.Fatalf("Tailscale direct desktop stream profile = (br=%d, fps=%d, relayed=%v), want direct 6Mbps@60", br, fps, relayed)
	}

	// Synced endpoints filter self-IPs and persist clean peer endpoints.
	a.syncCompanionEndpoints("hw-fold8", *a.remembered[0].Companion, []string{
		"192.168.10.5:34567", // PC's own IP -> must be dropped
		"192.168.10.99:34567",
		"fold8.local:34567",
		"fold8.tail9999.ts.net:34567",
		"100.100.100.2:34567",
	})
	r, _ := a.RememberedFor("hw-fold8")
	wantSynced := []string{"192.168.10.99:34567", "fold8.local:34567", "fold8.tail9999.ts.net:34567"}
	if !slices.Equal(r.Companion.AdvertisedEndpoints, wantSynced) {
		t.Fatalf("syncCompanionEndpoints = %v, want %v", r.Companion.AdvertisedEndpoints, wantSynced)
	}

	// Render Settings -> Network across en & zh-Hans, light & dark, desktop & compact widths.
	a.settingsOpen = true
	a.settingsPage = setNetwork
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			for _, width := range []float32{1120, 680} {
				tt := ui.NewTester(a.view, width, 1100)
				tt.SetDark(dark)
				tt.Frame()
				tt.Frame()
				if !tt.HasText(a.nodeIDFormatted()) {
					t.Fatalf("%s dark=%v w=%.0f: missing unified 4x4 NodeID %q", lang, dark, width, a.nodeIDFormatted())
				}
				if !tt.HasText(L.NetAssistantToggle()) {
					t.Fatalf("%s dark=%v w=%.0f: missing App Network Assistant toggle", lang, dark, width)
				}
				if !tt.HasText("Work Tailnet") {
					t.Fatalf("%s dark=%v w=%.0f: missing shared Tailscale network", lang, dark, width)
				}
				if !tt.HasText(L.NetDelegatedBadge()) {
					t.Fatalf("%s dark=%v w=%.0f: missing Managed by EasyTier MyGo badge", lang, dark, width)
				}
				if !tt.HasText("workstation.tail9999.ts.net") {
					t.Fatalf("%s dark=%v w=%.0f: missing detected local address chip", lang, dark, width)
				}
				if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
					t.Fatalf("%s dark=%v w=%.0f: reactive issues untracked=%v static=%v", lang, dark, width, tt.Untracked(), tt.StaticEffects())
				}
				tt.Close()
			}
		}
	}
}

// TestAsymmetricChannel1HostAndChannel3Peer verifies the suite-wide asymmetric rule:
// Host A runs EasyTier MyGo (Channel 1) and STILL broadcasts Tailscale/EasyTier IPs and FQDNs
// alongside LAN in Channel 3 AdvertisedEndpoints, while Peer B has NO EasyTier MyGo
// (UseAppAssistant == false) and still receives, retains, and routes to those Tailscale/EasyTier
// endpoints directly over Channel 3.
func TestAsymmetricChannel1HostAndChannel3Peer(t *testing.T) {
	// Host A (with EasyTier MyGo active) produces AdvertisedEndpoints containing LAN + *.ts.net + *.et.net + SelfIPv4.
	hostHub := &bridge.Status{
		Dataplane: bridge.DataplaneTUN,
		Networks: []bridge.NetworkStatus{
			{ID: "ts", Kind: "tailscale", Connected: true, SelfIPv4: "100.88.2.9", MagicDNSDomain: "phone.tail8888.ts.net"},
			{ID: "et", Kind: "easytier", Connected: true, SelfIPv4: "10.126.126.9", MagicDNSDomain: "phone.et.net", ScopedDomain: "phone.home.mygo.internal"},
		},
	}
	hostEps := mesh.DetectAdvertisedEndpoints(context.Background(), 34567, hostHub, "192.168.10.99")
	for _, mustBroadcast := range []string{
		"192.168.10.99:34567",
		"phone.tail8888.ts.net:34567",
		"phone.et.net:34567",
		"100.88.2.9:34567",
		"10.126.126.9:34567",
	} {
		if !slices.Contains(hostEps, mustBroadcast) {
			t.Fatalf("Host A AdvertisedEndpoints missing %q when Channel 1 active: %v", mustBroadcast, hostEps)
		}
	}

	// Peer B has NO EasyTier MyGo (UseAppAssistant = false).
	peerB := New("test-peer-b", t.TempDir())
	off := false
	peerB.mu.Lock()
	peerB.prefs.Mesh = &MeshPrefs{UseAppAssistant: &off}
	peerB.localLANAddrs = []string{"192.168.10.5"}
	b := CompanionBinding{
		Port:        34567,
		Fingerprint: "AA:BB:CC",
		SealedToken: []byte("tok"),
	}
	peerB.remembered = []RememberedDevice{{
		HardwareHash:  "hw-phone-a",
		Name:          "Phone A",
		AutoReconnect: true,
		Companion:     &b,
	}}
	peerB.mu.Unlock()

	peerB.syncCompanionEndpoints("hw-phone-a", b, hostEps)
	r, ok := peerB.RememberedFor("hw-phone-a")
	if !ok || r.Companion == nil {
		t.Fatal("missing remembered Phone A")
	}
	routes, err := peerB.companionRoutes(context.Background(), "hw-phone-a", *r.Companion)
	if err != nil {
		t.Fatalf("Peer B companionRoutes failed without EasyTier MyGo: %v", err)
	}
	gotAddrs := make([]string, 0, len(routes))
	for _, rt := range routes {
		gotAddrs = append(gotAddrs, rt.addr)
	}
	for _, wantAddr := range []string{
		"192.168.10.99:34567",
		"phone.tail8888.ts.net:34567",
		"phone.et.net:34567",
		"100.88.2.9:34567",
		"10.126.126.9:34567",
	} {
		if !slices.Contains(gotAddrs, wantAddr) {
			t.Fatalf("Peer B without EasyTier MyGo lost Channel 3 route %q; routes=%v", wantAddr, gotAddrs)
		}
	}
	// Peer B also matches direct Channel 3 URL / FQDN input to Phone A!
	for _, q := range []string{"https://phone.tail8888.ts.net:34567/", "phone.et.net", "100.88.2.9"} {
		h, _, ok := splitAddress(q)
		if !ok {
			t.Fatalf("splitAddress(%q) failed", q)
		}
		if matched, found := peerB.rememberedAtAddress(h); !found || matched.HardwareHash != "hw-phone-a" {
			t.Fatalf("Peer B failed to resolve Channel 3 target %q -> host %q", q, h)
		}
	}
}

// TestUserspaceSOCKS5RoutesSyncedEasyTierAndTailscaleIPv6Endpoints checks that when PC A runs
// EasyTier MyGo in No-privileges (userspace_socks5) mode without a kernel TUN and a standalone
// phone advertises non-CGNAT EasyTier (10.126.126.x) and Tailscale IPv6 (fd7a:115c:a1e0::/48)
// endpoints via Channel 3, companionRoutes forwards both through BridgeForwarder SOCKS5 instead
// of dialing raw directLAN OS TCP.
func TestUserspaceSOCKS5RoutesSyncedEasyTierAndTailscaleIPv6Endpoints(t *testing.T) {
	a := New("test-userspace-ch3", t.TempDir())
	defer a.stopAssistant()

	hub := &guiMockBridge{
		status: bridge.Status{
			Dataplane:    bridge.DataplaneUserspaceSOCKS5,
			CallerRouted: false,
			Networks: []bridge.NetworkStatus{
				{ID: "hub-et", Name: "Home ET", Kind: "easytier", Connected: true, SelfIPv4: "10.126.126.1", PeerCount: 2},
				{ID: "hub-ts", Name: "Home TS", Kind: "tailscale", Connected: true, SelfIPv4: "100.77.1.1", SelfIPv6: "fd7a:115c:a1e0::1", PeerCount: 2},
			},
		},
	}
	a.SetAssistantClient(newGUIPipeBridge(t, hub), arbitrator.Options{Debounce: 100 * time.Millisecond})
	a.reconcileAssistant(context.Background())

	b := CompanionBinding{
		Port:        34567,
		Fingerprint: "AA:BB:CC",
		SealedToken: []byte("tok"),
		AdvertisedEndpoints: []string{
			"192.168.50.8:34567",
			"10.126.126.5:34567",
			"[fd7a:115c:a1e0::5]:34567",
		},
	}
	a.mu.Lock()
	a.remembered = []RememberedDevice{{
		HardwareHash:  "hw-standalone-phone",
		Name:          "Standalone Phone",
		AutoReconnect: true,
		Companion:     &b,
	}}
	a.mu.Unlock()

	routes, err := a.companionRoutes(context.Background(), "hw-standalone-phone", b)
	if err != nil {
		t.Fatalf("companionRoutes: %v", err)
	}
	var sawDirectLAN int
	var sawAssistantFwd int
	for _, rt := range routes {
		if rt.directLAN {
			if rt.addr != "192.168.50.8:34567" {
				t.Fatalf("overlay endpoint leaked into directLAN: %+v", rt)
			}
			sawDirectLAN++
		}
		if rt.viaAssistant {
			if !rt.isMesh || !a.isMeshRoute(rt.addr) {
				t.Fatalf("expected userspace BridgeForwarder route, got %+v", rt)
			}
			sawAssistantFwd++
		}
	}
	if sawDirectLAN != 1 || sawAssistantFwd != 2 {
		t.Fatalf("expected 1 directLAN + 2 userspace Assistant routes (10.126.126.5 + Tailscale IPv6), got directLAN=%d assistant=%d routes=%+v", sawDirectLAN, sawAssistantFwd, routes)
	}
}
