package gui

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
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

type guiMockBridge struct {
	mu            sync.Mutex
	status        bridge.Status
	peers         []bridge.PeerRecord
	resolvePeers  []bridge.PeerRecord
	resolveCalled int
	services      map[string]bridge.ServiceRegistration
	leases        map[string]bridge.LeaseRequest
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

func (m *guiMockBridge) Resolve(_ context.Context, _ bridge.Caller, q bridge.ResolveQuery) ([]bridge.PeerRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resolveCalled++
	var out []bridge.PeerRecord
	source := m.peers
	if len(m.resolvePeers) > 0 && q.Refresh {
		source = append(slices.Clone(m.peers), m.resolvePeers...)
	}
	for _, p := range source {
		if !q.NodeID.IsZero() && p.NodeID != q.NodeID {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (m *guiMockBridge) Watch(ctx context.Context, _ bridge.Caller, send func(bridge.WatchEvent) error) error {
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
	dialAddr, err := a.routeAddress(context.Background(), routes[0])
	if err != nil || !routes[0].viaAssistant || !routes[0].isMesh || !a.isMeshRoute(dialAddr) {
		t.Fatalf("expected Assistant userspace forwarder route, got %+v", routes[0])
	}

	// Stream profile must treat low-latency Tailscale Assistant peer as direct (not relayed!),
	// even when b.MeshHost is empty.
	br, fps, _, _, _, relayed := a.companionStreamProfile(*a.remembered[0].Companion, dialAddr, true)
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
		// Exact peer ownership is required even when the interface shares a prefix.
		peers: []bridge.PeerRecord{{Paths: []bridge.PeerPath{
			{NetworkID: "hub-et", IPv4: "10.126.126.5"},
			{NetworkID: "hub-ts", IPv6: "fd7a:115c:a1e0::5"},
		}}},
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
			dialAddr, err := a.routeAddress(context.Background(), rt)
			if err != nil || !rt.isMesh || !a.isMeshRoute(dialAddr) {
				t.Fatalf("expected userspace BridgeForwarder route, got %+v", rt)
			}
			sawAssistantFwd++
		}
	}
	if sawDirectLAN != 1 || sawAssistantFwd != 2 {
		t.Fatalf("expected 1 directLAN + 2 userspace Assistant routes (10.126.126.5 + Tailscale IPv6), got directLAN=%d assistant=%d routes=%+v", sawDirectLAN, sawAssistantFwd, routes)
	}
}

// TestAndroidIsolationInAppStart verifies Bug A: calling startForOS("android") never starts
// desktop bridge.Manager / KindPC service registration or desktop diagnostics/ADB loops.
func TestAndroidIsolationInAppStart(t *testing.T) {
	a := New("test-android-iso", t.TempDir())
	defer a.stopAssistant()

	hub := &guiMockBridge{
		status: bridge.Status{Dataplane: bridge.DataplaneTUN},
	}
	a.SetAssistantClient(newGUIPipeBridge(t, hub), arbitrator.Options{Debounce: 100 * time.Millisecond})

	a.startForOS("android")
	time.Sleep(100 * time.Millisecond)

	hub.mu.Lock()
	nSvc := len(hub.services)
	hub.mu.Unlock()
	if nSvc != 0 {
		t.Fatalf("Android startForOS registered %d desktop bridge services, want 0", nSvc)
	}
	a.rt.coreMu.Lock()
	hasMgr := a.rt.bridgeMgr != nil
	a.rt.coreMu.Unlock()
	if hasMgr {
		t.Fatal("Android startForOS must not initialize desktop bridge.Manager")
	}
}

// TestDynamicPortPriorityAndNoEarlyFingerprintAbort verifies Bug B:
//  1. When live Channel 1 advertises a new dynamic port differing from stale cached b.Port,
//     companionRoutes places the live Channel 1 route AHEAD of stale cached b.Port / AdvertisedEndpoints.
//  2. Even if an earlier candidate route hits another sibling app's TLS server (ErrFingerprint),
//     findCompanionOnRoutes does NOT abort early, connects to the real Companion with matching
//     pinned fingerprint, and persists the updated b.Port automatically.
func TestDynamicPortPriorityAndNoEarlyFingerprintAbort(t *testing.T) {
	dir := t.TempDir()
	a := New("test-dynport", dir)
	defer a.stopAssistant()

	// Start a "wrong sibling app" TLS server (e.g. occupying old port 47310) and the real Companion.
	wrongSrv, err := companion.NewServer("other-token", "OtherApp", "16", 36, companion.Handler{})
	if err != nil {
		t.Fatal(err)
	}
	wrongPort, err := wrongSrv.ListenDynamic("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() { _ = wrongSrv.Serve(ctx) }()
	defer wrongSrv.Close()

	realTok := "fixture-real-token-0123456789"
	realSrv, err := companion.NewServer(realTok, "SM-F971U1", "17", 37, companion.Handler{})
	if err != nil {
		t.Fatal(err)
	}
	realPort, err := realSrv.ListenDynamic("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = realSrv.Serve(ctx) }()
	defer realSrv.Close()

	phoneNode := nodeid.Derive("android", "fold8-port-collision")
	sealedTok, err := sealSecret([]byte(realTok))
	if err != nil {
		t.Fatal(err)
	}
	b := CompanionBinding{
		Port:        wrongPort, // stale cached port now occupied by another app
		Fingerprint: realSrv.Fingerprint(),
		SealedToken: sealedTok,
		NodeID:      phoneNode.Hex(),
		LANHost:     "192.168.50.9",
		AdvertisedEndpoints: []string{
			net.JoinHostPort("192.168.50.9", strconv.Itoa(wrongPort)),
		},
	}
	a.mu.Lock()
	a.remembered = []RememberedDevice{{
		HardwareHash:  "hw-fold8-col",
		Name:          "Galaxy Z Fold8",
		NodeID:        phoneNode.Hex(),
		AutoReconnect: true,
		Companion:     &b,
	}}
	a.mu.Unlock()

	// Hub reports live Channel 1 dynamic port = realPort (different from stale b.Port = wrongPort).
	hub := &guiMockBridge{
		status: bridge.Status{
			Dataplane:    bridge.DataplaneTUN,
			CallerRouted: true,
			Networks: []bridge.NetworkStatus{
				{ID: "hub-ts", Name: "Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.77.1.1", PeerCount: 2},
			},
		},
		peers: []bridge.PeerRecord{{
			NodeID:      phoneNode,
			DisplayName: "Galaxy Z Fold8",
			IPv4s:       []string{"100.77.1.9"},
			NetworkIDs:  []string{"hub-ts"},
			RTTMs:       11,
			Services: []bridge.ServiceRegistration{{
				AppID:   mesh.AssistantAppID,
				AppName: mesh.AssistantAppName,
				Service: mesh.AssistantService,
				Port:    uint16(realPort),
				Meta:    map[string]string{"kind": mesh.KindPhone, "node_id": phoneNode.Hex(), "name": "Galaxy Z Fold8"},
			}},
		}},
	}
	a.SetAssistantClient(newGUIPipeBridge(t, hub), arbitrator.Options{Debounce: 100 * time.Millisecond})
	a.reconcileAssistant(ctx)

	routes, err := a.companionRoutes(ctx, "hw-fold8-col", b)
	if err != nil || len(routes) < 2 {
		t.Fatalf("companionRoutes = %+v err=%v", routes, err)
	}
	if !routes[0].viaAssistant || routes[0].port != realPort {
		t.Fatalf("expected live Channel 1 port %d FIRST ahead of stale cached port %d, got routes[0]=%+v", realPort, wrongPort, routes[0])
	}

	// Now explicitly test findCompanionOnRoutes with wrong-cert port FIRST and real Companion port SECOND.
	c, usedAddr, err := a.findCompanionOnRoutes(ctx, "hw-fold8-col", b, realTok, []companionRoute{
		{addr: wrongSrv.Addr(), port: wrongPort, isMesh: true},
		{addr: realSrv.Addr(), port: realPort, isMesh: true, viaAssistant: true},
	})
	if err != nil || c == nil {
		t.Fatalf("findCompanionOnRoutes aborted early on ErrFingerprint instead of trying real port: err=%v", err)
	}
	_ = c.Close()
	if usedAddr != realSrv.Addr() {
		t.Fatalf("usedAddr = %q, want %q", usedAddr, realSrv.Addr())
	}
	updated, ok := a.RememberedFor("hw-fold8-col")
	if !ok || updated.Companion == nil || updated.Companion.Port != realPort {
		t.Fatalf("expected noteCompanionRoute to update b.Port to %d, got %+v", realPort, updated.Companion)
	}
}

// TestDesktopSessionActivityLeaseAndPeerDiscDiscovery verifies Bug C on desktop:
//  1. AcquireActivity("androfuse-session") acquires hub AcquireLease strictly while len(sessions)>0
//     and releases immediately when sessions drop to 0.
//  2. peerdisc.Engine surfaces Channel 1 + Channel 2 ("af-<16hex>-<4hexport>") phones in
//     othersInNetworks() and Settings -> Network under each network with [Copy ID] and [Pair & connect].
//  3. resolveUnpairedByNodeID resolves a 4x4 NodeID not yet in passive snapshot via Refresh:true.
func TestDesktopSessionActivityLeaseAndPeerDiscDiscovery(t *testing.T) {
	a := New("test-bugc", t.TempDir())
	defer a.stopAssistant()

	ch1Phone := nodeid.Derive("android", "ch1-unpaired-phone")
	ch2Phone := nodeid.Derive("android", "ch2-dynamic-phone")
	onDemandPhone := nodeid.Derive("android", "ondemand-resolve-phone")

	hub := &guiMockBridge{
		status: bridge.Status{
			Dataplane:    bridge.DataplaneTUN,
			CallerRouted: true,
			Networks: []bridge.NetworkStatus{
				{ID: "hub-ts", Name: "Family Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.88.1.1", PeerCount: 3},
			},
		},
		peers: []bridge.PeerRecord{{
			NodeID:      ch1Phone,
			DisplayName: "Pixel 9 Pro",
			IPv4s:       []string{"100.88.1.20"},
			NetworkIDs:  []string{"hub-ts"},
			RTTMs:       15,
			Services: []bridge.ServiceRegistration{{
				AppID:   mesh.AssistantAppID,
				AppName: mesh.AssistantAppName,
				Service: mesh.AssistantService,
				Port:    51234,
				Meta:    map[string]string{"kind": mesh.KindPhone, "node_id": ch1Phone.Hex(), "name": "Pixel 9 Pro"},
			}},
		}},
		resolvePeers: []bridge.PeerRecord{{
			NodeID:      onDemandPhone,
			DisplayName: "Galaxy S25",
			IPv4s:       []string{"100.88.1.35"},
			NetworkIDs:  []string{"hub-ts"},
			RTTMs:       18,
			Services: []bridge.ServiceRegistration{{
				AppID:   mesh.AssistantAppID,
				AppName: mesh.AssistantAppName,
				Service: mesh.AssistantService,
				Port:    52345,
				Meta:    map[string]string{"kind": mesh.KindPhone, "node_id": onDemandPhone.Hex(), "name": "Galaxy S25"},
			}},
		}},
	}
	a.SetAssistantClient(newGUIPipeBridge(t, hub), arbitrator.Options{Debounce: 100 * time.Millisecond})
	a.reconcileAssistant(context.Background())

	// Add a running built-in Channel 2 network with an af-<16hex>-<4hexport> dynamic-port phone.
	a.mu.Lock()
	a.prefs.Mesh = &MeshPrefs{
		Networks: []MeshNetwork{{
			ID:          "net-home",
			Label:       "Home EasyTier",
			NetworkName: "home-et",
			Join:        true,
		}},
	}
	a.netViews["net-home"] = netView{
		Status: mesh.Status{Enabled: true, Running: true},
		Info: mesh.Info{
			IPv4: "10.126.126.1",
			Peers: []mesh.Peer{{
				Hostname: mesh.PhoneMeshHostname(ch2Phone.Hex(), 53456),
				IPv4:     "10.126.126.8",
				Direct:   true,
				Latency:  9,
			}},
		},
	}
	a.mu.Unlock()

	// 1. Desktop idle -> 0 hub AcquireLease; active session -> 1 lease; session closed -> 0 leases!
	hub.mu.Lock()
	idleLeases := len(hub.leases)
	hub.mu.Unlock()
	if idleLeases != 0 {
		t.Fatalf("idle desktop must hold 0 hub AcquireLease, got %d", idleLeases)
	}
	a.mu.Lock()
	a.sessions["s1"] = newSessionWindow(a, SessionSpec{ID: "s1", DeviceKey: "hw1"})
	a.mu.Unlock()
	a.syncAssistantLease()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.leases)
		hub.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	hub.mu.Lock()
	activeLeases := len(hub.leases)
	hub.mu.Unlock()
	if activeLeases == 0 {
		t.Fatal("expected active desktop session to hold hub AcquireLease")
	}
	a.mu.Lock()
	delete(a.sessions, "s1")
	a.mu.Unlock()
	a.syncAssistantLease()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.leases)
		hub.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	hub.mu.Lock()
	afterLeases := len(hub.leases)
	hub.mu.Unlock()
	if afterLeases != 0 {
		t.Fatalf("expected hub AcquireLease released when sessions ended, got %d", afterLeases)
	}

	// 2. othersInNetworks() discovers both Channel 1 (port 51234) and Channel 2 (port 53456).
	others := a.othersInNetworks()
	var sawCh1, sawCh2 bool
	for _, p := range others {
		if p.NodeID == ch1Phone.Hex() && p.Port == 51234 && p.ViaAssistant {
			sawCh1 = true
		}
		if p.NodeID == ch2Phone.Hex() && p.Port == 53456 && !p.ViaAssistant {
			sawCh2 = true
		}
	}
	if !sawCh1 || !sawCh2 {
		t.Fatalf("othersInNetworks missing Channel 1 or Channel 2 phone: %+v", others)
	}

	// 3. On-demand resolveUnpairedByNodeID resolves a newly online 4x4 NodeID via Refresh:true.
	rctx, rcancel := context.WithTimeout(context.Background(), 3*time.Second)
	resolvedPhone, ok := a.resolveUnpairedByNodeID(rctx, onDemandPhone)
	rcancel()
	if !ok || resolvedPhone.NodeID != onDemandPhone.Hex() || resolvedPhone.Port != 52345 {
		t.Fatalf("resolveUnpairedByNodeID = %+v ok=%v, want port 52345", resolvedPhone, ok)
	}
	hub.mu.Lock()
	rc := hub.resolveCalled
	hub.mu.Unlock()
	if rc == 0 {
		t.Fatal("expected on-demand bridge Resolve(Refresh:true) call")
	}

	// 4. Settings -> Network renders discovered phones underneath BOTH networks with [Copy ID] & [Pair & connect].
	a.settingsOpen = true
	a.settingsPage = setNetwork
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(a.view, 1120, 1400)
			tt.SetDark(dark)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("Pixel 9 Pro") || !tt.HasText(ch1Phone.Format()) {
				t.Fatalf("%s dark=%v: Settings -> Network missing Channel 1 phone / NodeID", lang, dark)
			}
			if !tt.HasText(ch2Phone.Format()) {
				t.Fatalf("%s dark=%v: Settings -> Network missing Channel 2 phone NodeID %q", lang, dark, ch2Phone.Format())
			}
			if !tt.HasText(L.ActionCopyID()) || !tt.HasText(L.NetworkPairConnect()) {
				t.Fatalf("%s dark=%v: Settings -> Network missing Copy ID or Pair & connect button", lang, dark)
			}
			if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
				t.Fatalf("%s dark=%v: reactive leaks untracked=%v static=%v", lang, dark, tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}
}

// TestChannelLANmDNSDiscoveryAndResolveNodeID verifies Channel 3 LAN mDNS (_mygo._tcp.local.)
// end-to-end without EasyTier MyGo or built-in EasyTier:
//  1. peerdisc.Engine.Refresh discovers a same-Wi-Fi phone and surfaces it in othersInNetworks()
//     and Settings -> Network under Direct local addresses with [Copy ID] & [Pair & connect].
//  2. resolveUnpairedByNodeID resolves a 4x4 NodeID directly to <lan_ip>:<dynamic_port>.
//  3. companionRoutes places a fresh live Channel 3 LAN dynamic port ahead of a stale cached port.
func TestChannelLANmDNSDiscoveryAndResolveNodeID(t *testing.T) {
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

	phoneNode := nodeid.Derive("android", "same-wifi-lan-phone")
	phoneAdv := landisc.New(landisc.Config{
		Service:            mesh.AssistantService,
		AppID:              mesh.AssistantAppID,
		MulticastAddr:      mcastAddr,
		AllowLoopback:      true,
		InterfaceSnapshots: loSnaps,
		SelfNodeID:         func() nodeid.NodeID { return phoneNode },
	})
	defer phoneAdv.Close()
	if err := phoneAdv.SetAdvertising(&landisc.Advertisement{
		NodeID:      phoneNode,
		Service:     mesh.AssistantService,
		AppID:       mesh.AssistantAppID,
		DisplayName: "Galaxy Z Fold8 LAN",
		Platform:    "android",
		Port:        54321,
		Meta:        map[string]string{"kind": mesh.KindPhone},
	}); err != nil {
		t.Fatalf("phoneAdv.SetAdvertising: %v", err)
	}

	a := New("test-lan-disc", t.TempDir())
	defer a.stopAssistant()
	off := false
	a.mu.Lock()
	a.prefs.Mesh = &MeshPrefs{UseAppAssistant: &off}
	a.mu.Unlock()
	a.SetLANConfig(&landisc.Config{
		MulticastAddr:      mcastAddr,
		AllowLoopback:      true,
		InterfaceSnapshots: loSnaps,
		QueryWindow:        250 * time.Millisecond,
	})

	// 1. On-demand ResolveNodeID discovers the 4x4 NodeID over Channel 3 LAN mDNS without Hub/Mesh.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	resolved, ok := a.resolveUnpairedByNodeID(ctx, phoneNode)
	cancel()
	if !ok || !resolved.DirectLAN || resolved.ViaAssistant || resolved.Port != 54321 || resolved.NodeID != phoneNode.Hex() {
		t.Fatalf("resolveUnpairedByNodeID over LAN = %+v ok=%v, want DirectLAN port 54321", resolved, ok)
	}
	if !slices.Contains(resolved.Targets, "127.0.0.1:54321") {
		t.Fatalf("expected 127.0.0.1:54321 in LAN targets, got %v", resolved.Targets)
	}

	// 2. Refresh populates othersInNetworks() with DirectLAN phone and localized LAN badge.
	rctx, rcancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = a.ensurePeerDisc().Refresh(rctx, a.buildPeerDiscInput())
	rcancel()
	others := a.othersInNetworks()
	var found bool
	for _, p := range others {
		if p.NodeID == phoneNode.Hex() && p.DirectLAN && p.Port == 54321 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("othersInNetworks missing Channel 3 LAN phone: %+v", others)
	}

	// 3. Render Settings -> Network with discovered Channel 3 LAN phone across en & zh-Hans, light & dark.
	a.settingsOpen = true
	a.settingsPage = setNetwork
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(a.view, 1120, 1400)
			tt.SetDark(dark)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("Galaxy Z Fold8 LAN") || !tt.HasText(phoneNode.Format()) {
				t.Fatalf("%s dark=%v: Settings -> Network missing Channel 3 LAN phone", lang, dark)
			}
			if !tt.HasText(L.NetChannelLAN()) {
				t.Fatalf("%s dark=%v: Settings -> Network missing LAN channel heading", lang, dark)
			}
			if len(tt.Untracked())+len(tt.StaticEffects()) != 0 {
				t.Fatalf("%s dark=%v: reactive leaks untracked=%v static=%v", lang, dark, tt.Untracked(), tt.StaticEffects())
			}
			tt.Close()
		}
	}

	// 4. For an already-paired phone with stale port 47310, companionRoutes prioritizes fresh LAN dynamic port 54321!
	b := CompanionBinding{
		Port:        47310,
		Fingerprint: "AA:BB:CC",
		SealedToken: []byte("tok"),
		NodeID:      phoneNode.Hex(),
		LANHost:     "192.168.50.9",
		AdvertisedEndpoints: []string{
			"192.168.50.9:47310",
		},
	}
	a.mu.Lock()
	a.remembered = []RememberedDevice{{
		HardwareHash:  "hw-lan-moved",
		Name:          "Galaxy Z Fold8 LAN",
		NodeID:        phoneNode.Hex(),
		AutoReconnect: true,
		Companion:     &b,
	}}
	a.mu.Unlock()
	routes, err := a.companionRoutes(context.Background(), "hw-lan-moved", b)
	if err != nil || len(routes) == 0 {
		t.Fatalf("companionRoutes over Channel 3 LAN failed: routes=%+v err=%v", routes, err)
	}
	if !routes[0].directLAN || routes[0].port != 54321 || routes[0].addr != "127.0.0.1:54321" {
		t.Fatalf("expected live Channel 3 LAN dynamic port 54321 FIRST ahead of stale 47310, got routes[0]=%+v all=%+v", routes[0], routes)
	}
}
