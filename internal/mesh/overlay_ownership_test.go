package mesh

import (
	"net"
	"testing"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
)

// TestOverlayExactOwnership separates neighboring addresses from explicit path evidence.
func TestOverlayExactOwnership(t *testing.T) {
	v4 := func(n byte) string { return net.IPv4(192, 0, 2, n).String() }
	v6 := func(n byte) string { return net.IP{0x20, 1, 0xd, 0xb8, 15: n}.String() }
	n := bridge.NetworkStatus{ID: "fixture", Connected: true, SelfIPv4: v4(1), SelfIPv6: v6(1)}
	s := AssistantSnapshot{Enabled: true, Available: true, SharedNetworks: []bridge.NetworkStatus{n},
		Status: bridge.Status{Networks: []bridge.NetworkStatus{n}},
		Peers:  []bridge.PeerRecord{{NetworkIDs: []string{n.ID}, IPv4s: []string{v4(2)}, IPv6s: []string{v6(2)}, ScopedDomain: "fixture.invalid."}},
	}
	for _, host := range []string{v4(3), v6(3), "other.invalid"} {
		if s.MatchesOverlayEndpoint(net.JoinHostPort(host, "443")) {
			t.Fatal("neighbor claimed by overlay")
		}
	}
	for _, host := range []string{v4(2), v6(2), "FIXTURE.INVALID."} {
		ep := net.JoinHostPort(host, "443")
		if !s.MatchesOverlayEndpoint(ep) || s.EndpointNetwork(ep) != n.ID {
			t.Fatal("explicit path lost")
		}
		s.Available = false
		if !s.MatchesOverlayEndpoint(ep) {
			t.Fatal("unavailable proxy downgraded known host")
		}
		s.Available = true
	}
	for _, host := range []string{cgnatIPv4.Addr().Next().String(), tailscaleULA.Addr().Next().String(), "fixture.zone.ts.net."} {
		if !(AssistantSnapshot{}).MatchesOverlayEndpoint(net.JoinHostPort(host, "443")) {
			t.Fatal("reserved target downgraded")
		}
	}
}
