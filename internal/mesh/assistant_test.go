package mesh

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/YuanZhe-99/MyGo-Helper/localipc"
	"github.com/YuanZhe-99/MyGo-Network/arbitrator"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

type stubBridgeHandler struct {
	mu           sync.Mutex
	status       bridge.Status
	peers        []bridge.PeerRecord
	services     map[string]bridge.ServiceRegistration
	leases       map[string]bridge.LeaseRequest
	socks5Target string
}

func newStubBridgeHandler(st bridge.Status, peers []bridge.PeerRecord) *stubBridgeHandler {
	return &stubBridgeHandler{
		status:   st,
		peers:    peers,
		services: make(map[string]bridge.ServiceRegistration),
		leases:   make(map[string]bridge.LeaseRequest),
	}
}

func (h *stubBridgeHandler) setStatus(st bridge.Status) {
	h.mu.Lock()
	h.status = st
	h.mu.Unlock()
}

func (h *stubBridgeHandler) Status(_ context.Context, _ bridge.Caller) (bridge.Status, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status, nil
}

func (h *stubBridgeHandler) Peers(_ context.Context, _ bridge.Caller) ([]bridge.PeerRecord, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]bridge.PeerRecord, len(h.peers))
	copy(out, h.peers)
	return out, nil
}

func (h *stubBridgeHandler) Resolve(_ context.Context, _ bridge.Caller, _ bridge.ResolveQuery) ([]bridge.PeerRecord, error) {
	return h.Peers(context.Background(), bridge.Caller{})
}

func (h *stubBridgeHandler) Watch(ctx context.Context, _ bridge.Caller, _ func(bridge.WatchEvent) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func (h *stubBridgeHandler) RegisterService(_ context.Context, _ bridge.Caller, connID string, reg bridge.ServiceRegistration) error {
	h.mu.Lock()
	h.services[connID] = reg
	h.mu.Unlock()
	return nil
}

func (h *stubBridgeHandler) UnregisterService(_ context.Context, _ bridge.Caller, connID string, _ bridge.ServiceRegistration) error {
	h.mu.Lock()
	delete(h.services, connID)
	h.mu.Unlock()
	return nil
}

func (h *stubBridgeHandler) AcquireLease(_ context.Context, _ bridge.Caller, connID string, req bridge.LeaseRequest) error {
	h.mu.Lock()
	h.leases[connID] = req
	h.mu.Unlock()
	return nil
}

func (h *stubBridgeHandler) ReleaseLease(_ context.Context, _ bridge.Caller, connID string, _ string) error {
	h.mu.Lock()
	delete(h.leases, connID)
	h.mu.Unlock()
	return nil
}

// HandleSOCKS5 implements a minimal RFC 1928 NO-AUTH CONNECT proxy forwarding every stream to h.socks5Target.
func (h *stubBridgeHandler) HandleSOCKS5(_ context.Context, _ bridge.Caller, conn net.Conn) error {
	defer conn.Close()
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(conn, hdr); err != nil || hdr[0] != 0x05 {
		return err
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(conn, methods); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
		return err
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(conn, req); err != nil || req[0] != 0x05 || req[1] != 0x01 {
		return err
	}
	switch req[3] {
	case 0x01:
		var b [4]byte
		if _, err := io.ReadFull(conn, b[:]); err != nil {
			return err
		}
	case 0x03:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			return err
		}
		dom := make([]byte, n[0])
		if _, err := io.ReadFull(conn, dom); err != nil {
			return err
		}
	case 0x04:
		var b [16]byte
		if _, err := io.ReadFull(conn, b[:]); err != nil {
			return err
		}
	}
	var portBuf [2]byte
	if _, err := io.ReadFull(conn, portBuf[:]); err != nil {
		return err
	}
	_ = binary.BigEndian.Uint16(portBuf[:])

	h.mu.Lock()
	target := h.socks5Target
	h.mu.Unlock()
	dst, err := net.DialTimeout("tcp", target, 3*time.Second)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return err
	}
	defer dst.Close()
	if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0}); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(dst, conn)
		close(done)
	}()
	_, _ = io.Copy(conn, dst)
	<-done
	return nil
}

func (h *stubBridgeHandler) HandleListenAccept(ctx context.Context, _ bridge.Caller, _ string, _ bridge.ListenRequest, _ net.Conn) error {
	<-ctx.Done()
	return ctx.Err()
}

func (h *stubBridgeHandler) HandleForward(_ context.Context, _ bridge.Caller, _ bridge.ForwardHeader, _ net.Conn) error {
	return nil
}

func (h *stubBridgeHandler) OnDisconnect(connID string) {
	h.mu.Lock()
	delete(h.services, connID)
	delete(h.leases, connID)
	h.mu.Unlock()
}

func newPipeBridgeClient(t *testing.T, h bridge.Handler) *bridge.Client {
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

func TestHostnameUTF8RuneSafetyAndLegacyCompat(t *testing.T) {
	nid := "0123456789abcdef"
	cases := []struct {
		kind string
		id   string
		name string
	}{
		{KindPhone, nid, "Galaxy Z Fold8 Ultra Pro Max"},
		{KindPC, nid, "我的中文工作站电脑主机名特别长"},
		{KindPhone, nid, "🚀📱Fold设备🔥测试"},
		{KindPhone, "0a1b2c3d", "Legacy v0.3.4 Phone Name Very Long"},
	}
	for _, tc := range cases {
		h := Hostname(tc.kind, tc.id, tc.name)
		if len(h) > MaxHostnameBytes {
			t.Fatalf("Hostname(%q,%q,%q) exceeded 32 bytes: %d (%q)", tc.kind, tc.id, tc.name, len(h), h)
		}
		if !utf8.ValidString(h) {
			t.Fatalf("Hostname(%q,%q,%q) produced invalid UTF-8: %q", tc.kind, tc.id, tc.name, h)
		}
		k, id, _, ok := ParseHostname(h)
		if !ok || k != tc.kind || id != tc.id {
			t.Fatalf("ParseHostname(%q) = (%q,%q,ok=%v), want (%q,%q,true)", h, k, id, ok, tc.kind, tc.id)
		}
	}
}

func TestEndpointSanitizationAndURLParsing(t *testing.T) {
	// URL, IP, IPv6, and domain target parsing.
	for _, tc := range []struct {
		raw  string
		host string
		port int
		ok   bool
	}{
		{"https://phone.tail12345.ts.net:34567/connect?x=1", "phone.tail12345.ts.net", 34567, true},
		{"http://192.168.1.20:41235/path", "192.168.1.20", 41235, true},
		{"tcp://phone.local:37000", "phone.local", 37000, true},
		{"androfuse://phone.home.mygo.internal:36000", "phone.home.mygo.internal", 36000, true},
		{"[fd7a::1]:37000", "fd7a::1", 37000, true},
		{"fd7a::1", "fd7a::1", 0, true},
		{"phone.et.net", "phone.et.net", 0, true},
		{"ftp://192.168.1.20:21", "", 0, false},
		{"192.168.1.20:99999", "", 0, false},
		{"   ", "", 0, false},
	} {
		h, p, ok := NormalizeDirectTarget(tc.raw)
		if h != tc.host || p != tc.port || ok != tc.ok {
			t.Errorf("NormalizeDirectTarget(%q) = (%q,%d,%v), want (%q,%d,%v)", tc.raw, h, p, ok, tc.host, tc.port, tc.ok)
		}
	}

	// Disallowed IPs & Fusion sentinels.
	for _, bad := range []string{
		"127.0.0.1", "127.0.0.153", "169.254.1.2", "169.254.53.53",
		"198.18.0.1", "198.19.255.254",
		"100.100.100.1", "100.100.100.2", "100.100.100.53", "100.100.100.100", "100.100.100.101",
		"fd4d:7947:6f00::1", "fd4d:7947:6f00::53",
	} {
		ip := net.ParseIP(bad)
		if !IsDisallowedIP(ip) {
			t.Errorf("IsDisallowedIP(%s) = false, want true", bad)
		}
		if IsSafeDirectLANIP(bad) {
			t.Errorf("IsSafeDirectLANIP(%s) = true, want false", bad)
		}
	}
	if IsSafeDirectLANIP("100.64.0.12") {
		t.Error("IsSafeDirectLANIP must reject CGNAT 100.64.0.12")
	}
	if !IsSafeDirectLANIP("192.168.10.25") || !IsSafeDirectLANIP("10.0.0.8") {
		t.Error("IsSafeDirectLANIP rejected valid RFC 1918 LAN IPv4")
	}

	// Bare DNS zone suffix rejection.
	for _, bare := range []string{"", "et.net", "ts.net", "tail12345.ts.net", "mygo.internal", "local"} {
		if !IsBareOverlayZone(bare) {
			t.Errorf("IsBareOverlayZone(%q) = false, want true", bare)
		}
	}
	for _, valid := range []string{"phone.local", "phone.et.net", "phone.tail12345.ts.net", "phone.home.mygo.internal"} {
		if IsBareOverlayZone(valid) {
			t.Errorf("IsBareOverlayZone(%q) = true, want false", valid)
		}
	}

	// FilterPeerEndpoints purges invalid IPs, Fusion sentinels, bare zones, and self-addresses.
	filtered := FilterPeerEndpoints([]string{
		"192.168.1.10:34567", // self IP -> must be dropped
		"192.168.1.25:34567", // clean peer LAN -> keep
		"198.18.0.2:34567",   // Fake-IP -> drop
		"100.100.100.2:34567",
		"100.100.100.53:34567",
		"[fd4d:7947:6f00::1]:34567",
		"169.254.10.1:34567",
		"127.0.0.1:34567",
		"et.net:34567",
		"tail12345.ts.net:34567",
		"home.mygo.internal:34567",
		"phone.local:34567",
		"phone.tail12345.ts.net:34567",
		"phone.et.net:34567",
		"phone.home.mygo.internal:34567",
	}, []string{"192.168.1.10"})
	want := []string{
		"192.168.1.25:34567",
		"phone.local:34567",
		"phone.tail12345.ts.net:34567",
		"phone.et.net:34567",
		"phone.home.mygo.internal:34567",
	}
	if !EqualEndpointLists(filtered, want) {
		t.Fatalf("FilterPeerEndpoints = %v, want %v", filtered, want)
	}

	// DetectLocalAddresses filters bad hub fields and keeps true host FQDNs + valid overlay IPs.
	hub := &bridge.Status{
		Networks: []bridge.NetworkStatus{
			{
				ID:             "ts1",
				Kind:           "tailscale",
				Connected:      true,
				SelfIPv4:       "100.99.1.5",
				MagicDNSDomain: "phone.tail12345.ts.net",
				ScopedDomain:   "work.mygo.internal", // bare 3-label net subzone -> must be dropped
			},
			{
				ID:             "et1",
				Kind:           "easytier",
				Connected:      true,
				SelfIPv4:       "100.100.100.2", // Fusion sentinel -> must be dropped
				MagicDNSDomain: "et.net",        // bare zone -> must be dropped
				ScopedDomain:   "phone.home.mygo.internal",
			},
		},
	}
	addrs := DetectLocalAddresses(context.Background(), hub, "192.168.50.7", "198.18.0.5")
	has := func(target string) bool {
		for _, a := range addrs {
			if a == target {
				return true
			}
		}
		return false
	}
	for _, mustHave := range []string{"192.168.50.7", "phone.tail12345.ts.net", "phone.home.mygo.internal", "100.99.1.5"} {
		if !has(mustHave) {
			t.Errorf("DetectLocalAddresses missing %q in %v", mustHave, addrs)
		}
	}
	for _, mustNot := range []string{"198.18.0.5", "100.100.100.2", "et.net", "work.mygo.internal"} {
		if has(mustNot) {
			t.Errorf("DetectLocalAddresses leaked disallowed entry %q in %v", mustNot, addrs)
		}
	}
	// Universal overlay IPs (SelfIPv4/SelfIPv6) must rank ahead of *.mygo.internal so they are
	// never truncated behind *.mygo.internal at the 12-entry cap (#165).
	idxIP, idxMyGo := -1, -1
	for i, a := range addrs {
		if a == "100.99.1.5" {
			idxIP = i
		}
		if a == "phone.home.mygo.internal" {
			idxMyGo = i
		}
	}
	if idxIP < 0 || idxMyGo < 0 || idxIP > idxMyGo {
		t.Fatalf("universal SelfIPv4 (%d) must precede *.mygo.internal (%d) in %v", idxIP, idxMyGo, addrs)
	}
	if !IsOverlayEndpoint("[fd7a:115c:a1e0::5]:34567") {
		t.Fatal("IsOverlayEndpoint must recognize Tailscale IPv6 fd7a:115c:a1e0::/48")
	}
}

func TestAssistantArbitrationAndTailscaleResolution(t *testing.T) {
	phoneNode := nodeid.Derive("android", "test-phone-unit")
	pcNode := nodeid.Derive("desktop", "test-pc-unit")
	pubID := PublicNetID("home-mesh", "s3cret")

	h := newStubBridgeHandler(bridge.Status{
		NodeID:       pcNode,
		Dataplane:    bridge.DataplaneUserspaceSOCKS5,
		CallerRouted: false,
		Networks: []bridge.NetworkStatus{
			{ID: "hub-et", Name: "Home Mesh", Kind: "easytier", PublicNetID: pubID, Connected: true, SelfIPv4: "10.126.126.1", PeerCount: 2},
			{ID: "hub-ts", Name: "My Tailnet", Kind: "tailscale", Connected: true, SelfIPv4: "100.88.1.1", MagicDNSDomain: "pc.tail9999.ts.net", PeerCount: 2},
		},
	}, []bridge.PeerRecord{
		{
			NodeID:       phoneNode,
			DisplayName:  "Galaxy Z Fold8",
			IPv4s:        []string{"100.88.1.9", "100.100.100.2"},
			ScopedDomain: "fold8.tail9999.ts.net",
			NetworkIDs:   []string{"hub-ts"},
			RTTMs:        14,
			Services: []bridge.ServiceRegistration{{
				AppID:   AssistantAppID,
				AppName: AssistantAppName,
				Service: AssistantService,
				Port:    34567,
				Meta:    map[string]string{"kind": KindPhone, "node_id": phoneNode.Hex(), "name": "Galaxy Z Fold8"},
			}},
		},
	})
	client := newPipeBridgeClient(t, h)
	now := time.Now()
	ast := NewAssistant(client, arbitrator.Options{
		Debounce: 3 * time.Second,
		Now:      func() time.Time { return now },
	})

	cfgs := []arbitrator.NetworkConfig{{ID: "local-1", Name: "home-mesh", Secret: "s3cret", PublicNetID: pubID}}
	snap, debouncing := ast.Probe(context.Background(), true, cfgs)
	if !snap.Available || !snap.UserspaceMode || debouncing {
		t.Fatalf("unexpected initial snapshot: avail=%v userspace=%v debounce=%v", snap.Available, snap.UserspaceMode, debouncing)
	}
	if ev := snap.Delegated["local-1"]; ev.Decision != arbitrator.DelegatedToHub || ev.MatchedHubNetworkID != "hub-et" {
		t.Fatalf("expected local-1 delegated to hub-et, got %+v", ev)
	}

	// Phone resolution across Tailscale by 4x4 NodeID (and Fusion sentinel stripped).
	ap, ok := snap.ResolvePhoneByNodeID(phoneNode.Hex())
	if !ok || ap.NetworkKind != "tailscale" || ap.Port != 34567 || len(ap.IPv4s) != 1 || ap.IPv4s[0] != "100.88.1.9" {
		t.Fatalf("unexpected Tailscale AssistantPhone: %+v ok=%v", ap, ok)
	}
	if !snap.HasPeerIP(&net.TCPAddr{IP: net.ParseIP("100.88.1.9")}) || snap.HasPeerIP(&net.TCPAddr{IP: net.ParseIP("100.100.100.2")}) {
		t.Fatal("HasPeerIP misclassified Tailscale peer or Fusion sentinel")
	}

	// Service registration & lease acquisition.
	svc, err := ast.RegisterService(context.Background(), 35000, KindPC, pcNode.Hex(), "Workstation")
	if err != nil {
		t.Fatalf("RegisterService: %v", err)
	}
	lease, err := ast.AcquireLease(context.Background(), LeaseReasonSession)
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	_ = svc.Close()
	_ = lease.Close()

	// Disconnect hub EasyTier network: must hold delegation during 3s debounce, then fall back to standalone.
	h.setStatus(bridge.Status{NodeID: pcNode, Dataplane: bridge.DataplaneUserspaceSOCKS5})
	snap2, deb2 := ast.Probe(context.Background(), true, cfgs)
	if !deb2 || snap2.Delegated["local-1"].Decision != arbitrator.DelegatedToHub {
		t.Fatalf("expected 3s debounce to hold delegation, got debounce=%v ev=%+v", deb2, snap2.Delegated["local-1"])
	}
	now = now.Add(4 * time.Second)
	snap3, deb3 := ast.Probe(context.Background(), true, cfgs)
	if deb3 || snap3.Delegated["local-1"].Decision != arbitrator.RunStandalone {
		t.Fatalf("expected standalone resume after 3s debounce, got debounce=%v ev=%+v", deb3, snap3.Delegated["local-1"])
	}
}

func TestBridgeForwarderUserspaceSOCKS5(t *testing.T) {
	// Echo server standing in for a remote Android Companion over Tailscale/EasyTier userspace mode.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	h := newStubBridgeHandler(bridge.Status{
		Dataplane:    bridge.DataplaneAndroidUserspace,
		CallerRouted: false,
	}, nil)
	h.socks5Target = echoLn.Addr().String()
	client := newPipeBridgeClient(t, h)
	fwd := NewBridgeForwarder(client)
	defer fwd.Close()
	fwd.UpdateStatus(h.status)

	localAddr, err := fwd.Forward("100.88.1.9:34567")
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if !fwd.OwnsAddr(localAddr) {
		t.Fatalf("OwnsAddr(%q) = false", localAddr)
	}
	// Forwarding the same target reuses the existing loopback listener.
	localAddr2, err := fwd.Forward("100.88.1.9:34567")
	if err != nil || localAddr2 != localAddr {
		t.Fatalf("Forward reuse mismatch: %q vs %q err=%v", localAddr2, localAddr, err)
	}

	conn, err := net.DialTimeout("tcp", localAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial forwarder: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("ping-androfuse")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("ping-androfuse"))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping-androfuse" {
		t.Fatalf("echoed %q, want ping-androfuse", string(buf))
	}

	fwd.Reset()
	if fwd.OwnsAddr(localAddr) {
		t.Fatal("OwnsAddr must be false after Reset")
	}
}

// TestPhoneMeshHostnameAndHardenedPhoneMatching verifies:
//  1. PhoneMeshHostname encodes/decodes "af-<16hex>-<4hexport>" within 32 bytes and matches
//     legacy "AF-p-<16hex> <Name>" via SameDevice.
//  2. Phones() scans all peer.Services preferring meta["kind"]=="phone" even when a stale
//     meta["kind"]=="pc" entry also exists on the same peer.
//  3. ResolvePhoneByNodeID NEVER discards an already-paired RememberedDevice even when legacy
//     or stale metadata had meta["kind"]=="pc" and name=="localhost".
func TestPhoneMeshHostnameAndHardenedPhoneMatching(t *testing.T) {
	nid := "6dfc47e6b1f97ee5"
	h := PhoneMeshHostname(nid, 53124)
	if len(h) > MaxHostnameBytes {
		t.Fatalf("PhoneMeshHostname exceeded 32 bytes: %q (%d)", h, len(h))
	}
	kind, id, _, port, ok := ParseHostnameWithPort(h)
	if !ok || kind != KindPhone || id != nid || port != 53124 {
		t.Fatalf("ParseHostnameWithPort(%q) = (%q,%q,%d,ok=%v)", h, kind, id, port, ok)
	}
	if !SameDevice(h, "AF-p-6dfc47e6b1f97ee5 Galaxy Z Fold8") {
		t.Fatal("SameDevice failed between v0.4.1 dynamic hostname and legacy v0.4.0 hostname")
	}
	if !SameDevice(h, PhoneMeshHostname(nid, 54000)) {
		t.Fatal("SameDevice failed across dynamic port change")
	}

	phoneNode, _ := nodeid.Parse(nid)
	dualNode := nodeid.Derive("android", "dual-service-phone")
	pcNode := nodeid.Derive("desktop", "real-windows-pc")
	snap := AssistantSnapshot{
		Enabled:   true,
		Available: true,
		Status: bridge.Status{
			Networks: []bridge.NetworkStatus{
				{ID: "ts1", Name: "My Tailnet", Kind: "tailscale", Connected: true},
			},
		},
		Peers: []bridge.PeerRecord{
			{
				// Simulates the live v0.4.0 Galaxy Z Fold 8 bug: stale kind=="pc", name=="localhost".
				NodeID:      phoneNode,
				DisplayName: "Galaxy Z Fold 8",
				Platform:    "android",
				IPv4s:       []string{"100.77.1.8"},
				NetworkIDs:  []string{"ts1"},
				RTTMs:       12,
				Services: []bridge.ServiceRegistration{{
					AppID:   AssistantAppID,
					Service: AssistantService,
					Port:    47310,
					Meta:    map[string]string{"kind": KindPC, "node_id": nid, "name": "localhost"},
				}},
			},
			{
				// Peer with BOTH stale kind=="pc" and real kind=="phone" entries.
				NodeID:      dualNode,
				DisplayName: "Pixel 9",
				IPv4s:       []string{"100.77.1.9"},
				NetworkIDs:  []string{"ts1"},
				Services: []bridge.ServiceRegistration{
					{AppID: AssistantAppID, Service: AssistantService, Port: 47310, Meta: map[string]string{"kind": KindPC, "name": "localhost"}},
					{AppID: AssistantAppID, Service: AssistantService, Port: 55111, Meta: map[string]string{"kind": KindPhone, "name": "Pixel 9"}},
				},
			},
			{
				// Real Windows PC must NOT show up in Phones().
				NodeID:      pcNode,
				DisplayName: "Workstation",
				Platform:    "windows",
				IPv4s:       []string{"100.77.1.2"},
				NetworkIDs:  []string{"ts1"},
				Services: []bridge.ServiceRegistration{{
					AppID:   AssistantAppID,
					Service: AssistantService,
					Port:    51000,
					Meta:    map[string]string{"kind": KindPC, "name": "Workstation"},
				}},
			},
		},
	}

	// Already-paired phone matched by NodeID must NEVER be discarded even with stale kind=="pc"!
	resolved, ok := snap.ResolvePhoneByNodeID(nid, 53124)
	if !ok || resolved.Name != "Galaxy Z Fold 8" || len(resolved.Targets) < 2 || resolved.Targets[0] != "100.77.1.8:53124" {
		t.Fatalf("ResolvePhoneByNodeID failed to preserve already-paired phone with stale kind=pc: %+v ok=%v", resolved, ok)
	}

	// Phones() must pick the kind=="phone" entry (port 55111) on dualNode, include Android phoneNode, and exclude Windows pcNode.
	phones := snap.Phones("")
	var foundDual, foundPC bool
	for _, p := range phones {
		if p.NodeID == dualNode.Hex() {
			if p.Port != 55111 {
				t.Fatalf("dualNode selected wrong service port %d, want 55111", p.Port)
			}
			foundDual = true
		}
		if p.NodeID == pcNode.Hex() {
			foundPC = true
		}
	}
	if !foundDual || foundPC {
		t.Fatalf("Phones() mismatch: foundDual=%v foundPC=%v phones=%+v", foundDual, foundPC, phones)
	}
}
