package gui

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/YuanZhe-99/AndroFuse/internal/mesh"
	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// TestCachedPathOnlyEndpoint ensures a cached overlay address never becomes a direct candidate.
func TestCachedPathOnlyEndpoint(t *testing.T) {
	a := New("fixture-paths", t.TempDir())
	defer a.stopAssistant()
	id := nodeid.Derive("android", "fixture-cached")
	overlayIP, lanIP := net.IPv4(10, 0, 0, 1).String(), net.IPv4(10, 0, 0, 2).String()
	a.mu.Lock()
	a.peerDiscSnap.ValidUntil = time.Now().Add(time.Minute)
	a.assistantSnap = mesh.AssistantSnapshot{Enabled: true, Available: true,
		Status: bridge.Status{Networks: []bridge.NetworkStatus{{ID: "left", Connected: true, ScopedSOCKS5: true}}},
		Peers:  []bridge.PeerRecord{{NodeID: id, Paths: []bridge.PeerPath{{NetworkID: "left", IPv4: overlayIP}}}},
	}
	a.mu.Unlock()
	b := CompanionBinding{NodeID: id.Hex(), Port: 3001, AdvertisedEndpoints: []string{net.JoinHostPort(overlayIP, "3001"), net.JoinHostPort(lanIP, "3001")}}
	routes, err := a.companionRoutes(context.Background(), "fixture-cached", b)
	if err != nil {
		t.Fatal(err)
	}
	var overlay, direct int
	for _, r := range routes {
		switch r.addr {
		case b.AdvertisedEndpoints[0]:
			if !r.viaAssistant || r.network != "left" {
				t.Fatal("lost overlay ownership")
			}
			overlay++
		case b.AdvertisedEndpoints[1]:
			if r.viaAssistant || !r.directLAN {
				t.Fatal("lost direct address")
			}
			direct++
		}
	}
	if overlay != 1 || direct != 1 {
		t.Fatal("duplicate or missing candidate")
	}
}

// TestAssistantDialAfterReset keeps an obsolete UI snapshot while the forwarder is revoked.
func TestAssistantDialAfterReset(t *testing.T) {
	a := New("fixture-reset", t.TempDir())
	defer a.stopAssistant()
	f := mesh.NewBridgeForwarder(nil)
	s := mesh.AssistantSnapshot{Enabled: true, Available: true, Status: bridge.Status{Networks: []bridge.NetworkStatus{{ID: "left", Connected: true, ScopedSOCKS5: true}}}}
	a.rt.coreMu.Lock()
	a.rt.assistantFwd = f
	a.rt.coreMu.Unlock()
	a.mu.Lock()
	a.assistantSnap = s
	a.mu.Unlock()
	f.UpdateSnapshot(s)
	r := companionRoute{network: "left", addr: "fixture.invalid:3001", viaAssistant: true, isMesh: true}
	addr, err := a.routeAddress(context.Background(), r)
	if err != nil || !f.OwnsAddr(addr) {
		t.Fatal("expected scoped listener", err)
	}
	f.Reset()
	if _, err := a.routeAddress(context.Background(), r); err == nil || f.OwnsAddr(addr) {
		t.Fatal("stale UI snapshot restored listener")
	}
}
