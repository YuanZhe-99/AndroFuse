package gui

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
	"github.com/YuanZhe-99/MyGo-Network/peerdisc"
)

// TestCachedRouteOverlap preserves manual target order without turning proxy targets into LAN routes.
func TestCachedRouteOverlap(t *testing.T) {
	a := New("fixture", t.TempDir())
	v4 := func(n byte) string { return net.IPv4(10, 3, 2, n).String() }
	v6 := func(n byte) string { return net.IP{0xfd, 1, 0, 2, 15: n}.String() }
	ep := func(host string) string { return net.JoinHostPort(host, "443") }
	n := bridge.NetworkStatus{ID: "fixture", Connected: true, SelfIPv4: v4(1), SelfIPv6: v6(1)}
	a.assistantSnap = mesh.AssistantSnapshot{Enabled: true, Available: true, SharedNetworks: []bridge.NetworkStatus{n},
		Status: bridge.Status{Networks: []bridge.NetworkStatus{n}},
		Peers:  []bridge.PeerRecord{{NetworkIDs: []string{n.ID}, IPv4s: []string{v4(2)}, IPv6s: []string{v6(2)}, ScopedDomain: "managed.invalid"}},
	}
	b := CompanionBinding{Port: 443, LANHost: v4(2), AdvertisedEndpoints: []string{ep(v4(2)), ep(v4(3)), ep(v6(3)), ep(v6(2)), ep("managed.invalid"), ep("fixture.invalid"), ep("fixture.zone.ts.net")}}
	for _, input := range []string{"FIXTURE.INVALID.:443", "[fd01:2:0:0:0:0:0:3]:443", "managed.invalid:443"} {
		a.connect.Input = input
		routes, err := a.companionRoutes(t.Context(), "fixture", b)
		if err != nil || len(routes) != len(b.AdvertisedEndpoints) {
			t.Fatal("missing or duplicated route", err)
		}
		want, _, _ := mesh.NormalizeDirectTarget(input)
		if ip := net.ParseIP(want); ip != nil {
			want = ip.String()
		}
		if !strings.EqualFold(mesh.EndpointHost(routes[0].addr), want) {
			t.Fatal("manual candidate did not lead")
		}
		for _, r := range routes {
			switch mesh.EndpointHost(r.addr) {
			case v4(3), v6(3):
				if !r.directLAN || r.isMesh {
					t.Fatal("neighbor lost LAN path")
				}
			case "fixture.invalid":
				if r.directLAN || r.isMesh {
					t.Fatal("ordinary DNS was treated as a literal IP or a managed path")
				}
			default:
				if !r.viaAssistant || !r.isMesh || r.directLAN {
					t.Fatal("proxy boundary lost")
				}
				if _, err := a.routeAddress(t.Context(), r); err == nil {
					t.Fatal("missing proxy permitted fallback")
				}
			}
		}
	}
	if _, err := a.routeAddress(t.Context(), companionRoute{addr: ep(v4(2)), directLAN: true, port: 443}); err == nil {
		t.Fatal("stale direct route bypassed new ownership")
	}
}

// TestRouteAliasPriority tries another network before aliases, with explicit port selection first.
func TestRouteAliasPriority(t *testing.T) {
	id := nodeid.Derive("android", "fixture-order")
	peer := bridge.PeerRecord{NodeID: id, Paths: []bridge.PeerPath{
		{NetworkID: "a", IPv4: net.IPv4(10, 3, 2, 8).String(), ScopedDomain: "alias.invalid", Services: []bridge.ServiceRegistration{{Service: mesh.AssistantService, Port: 443}}},
		{NetworkID: "b", ScopedDomain: "other.invalid", Services: []bridge.ServiceRegistration{{Service: mesh.AssistantService, Port: 444}}},
	}}
	b := CompanionBinding{NodeID: id.Hex(), Port: 445}
	a := New("fixture", t.TempDir())
	a.assistantSnap = mesh.AssistantSnapshot{Enabled: true, Available: true, Peers: []bridge.PeerRecord{peer}}
	a.peerDiscSnap = peerdisc.Snapshot{ValidUntil: time.Now().Add(time.Minute), ByNetwork: map[string][]peerdisc.DiscoveredPeer{peerdisc.LANNetworkID: {{NodeID: id, Endpoints: []peerdisc.DiscoveredEndpoint{{Channel: peerdisc.ChannelLAN, Host: "fixture.local", Port: 446}}}}}}
	routes, err := a.companionRoutes(t.Context(), "fixture", b)
	if err != nil || len(routes) < 4 || routes[0].network != "a" || routes[1].network != "b" || routes[1].port != 444 {
		t.Fatal("aliases starved next network", err)
	}
	if routes[3].port != 446 || routes[3].directLAN || routes[3].isMesh {
		t.Fatal("discovered DNS target lost priority or treated as an IP")
	}
	a.connect.Input = "ALIAS.INVALID.:445"
	routes, err = a.companionRoutes(t.Context(), "fixture", b)
	if err != nil || len(routes) == 0 || routes[0].port != 445 || routes[0].network != "a" || !routes[0].viaAssistant {
		t.Fatal("manual port lost its scope", err)
	}
}

// TestOverlappingForwardWinner exercises real TLS over two prebound listeners for the same target.
func TestOverlappingForwardWinner(t *testing.T) {
	token, err := companion.GeneratePairingToken()
	if err != nil {
		t.Fatal(err)
	}
	id := nodeid.Derive("android", "fixture-overlap").Hex()
	srv, err := companion.NewServer(token, "fixture", "17", 37, companion.Handler{NodeID: func() string { return id }, GetPermissions: func() companion.Permissions { return companion.Permissions{Telemetry: true} }})
	if err != nil {
		t.Fatal(err)
	}
	listen := net.JoinHostPort(net.IPv4(127, 0, 0, 1).String(), "0")
	if err := srv.Listen(listen); err != nil {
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
	attempted := make(chan struct{})
	go func() {
		if c, e := dead.Accept(); e == nil {
			close(attempted)
			_ = c.Close()
		}
	}()
	a := New("fixture", t.TempDir())
	a.localLANAddrs = []string{"self.invalid"}
	ip := net.IPv4(192, 0, 2, 9).String()
	b := CompanionBinding{NodeID: id, Port: 443, Fingerprint: srv.Fingerprint(), AdvertisedEndpoints: []string{net.JoinHostPort(ip, "443")}}
	a.remembered = []RememberedDevice{{HardwareHash: "fixture", Companion: &b}}
	a.peerDiscSnap.ValidUntil = time.Now().Add(time.Minute)
	a.prefs.Mesh = &MeshPrefs{}
	a.rt.meshMgr = mesh.NewManager(nil)
	a.rt.meshCfgs = make(map[string]mesh.Config)
	for network, addr := range map[string]string{"a": dead.Addr().String(), "b": srv.Addr()} {
		_, local, ok := mesh.NormalizeDirectTarget(addr)
		if !ok {
			t.Fatal("listener unavailable")
		}
		a.prefs.Mesh.Networks = append(a.prefs.Mesh.Networks, MeshNetwork{ID: network, Join: true})
		a.rt.meshCfgs[network] = mesh.Config{Enabled: true, Instance: network, PortForwards: []mesh.PortForward{{RemoteHost: ip, RemotePort: b.Port, LocalPort: local}}}
		a.netViews[network] = netView{Status: mesh.Status{Running: true}, Info: mesh.Info{Peers: []mesh.Peer{{Hostname: mesh.PhoneMeshHostname(id, uint16(b.Port)), IPv4: ip, Direct: network == "a", Latency: 8}}}}
	}
	routes, err := a.companionRoutes(ctx, "fixture", b)
	if err != nil || len(routes) != 2 || routes[0].network != "a" || routes[1].network != "b" {
		t.Fatal("lost network scope or attempted system route", err)
	}
	c, addr, winner, err := a.findCompanionRoute(ctx, "fixture", b, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-attempted:
	default:
		t.Fatal("first network was skipped")
	}
	rate, fps, _, _, _, relay := a.streamProfileForRoute(winner, false)
	if addr != srv.Addr() || winner != routes[1] || !relay || rate != 1_000_000 || fps != 30 {
		t.Fatal("profile did not follow authenticated network")
	}
}
