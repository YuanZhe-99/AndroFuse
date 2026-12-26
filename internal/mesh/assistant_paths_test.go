package mesh

import (
	"context"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/YuanZhe-99/MyGo-Network/bridge"
	"github.com/YuanZhe-99/MyGo-Network/nodeid"
)

// pathFixture describes a userspace hub with two independent address spaces.
func pathFixture() AssistantSnapshot {
	return AssistantSnapshot{Enabled: true, Available: true, UserspaceMode: true, Status: bridge.Status{
		Dataplane: bridge.DataplaneUserspaceSOCKS5,
		Networks:  []bridge.NetworkStatus{{ID: "left", Connected: true}, {ID: "right", Connected: true}},
	}}
}

// TestAssistantPathOwnership checks both repair lookup and fingerprint reconciliation.
func TestAssistantPathOwnership(t *testing.T) {
	s := pathFixture()
	id := nodeid.Derive("android", "fixture-paths")
	service := func(port uint16) []bridge.ServiceRegistration {
		return []bridge.ServiceRegistration{{Service: AssistantService, Port: port, Meta: map[string]string{"kind": KindPhone}}}
	}
	left, right := net.IPv4(10, 0, 0, 1), net.IPv4(10, 0, 0, 2)
	s.Peers = []bridge.PeerRecord{{NodeID: id, NetworkIDs: []string{"left", "right"}, ScopedDomain: "aggregate.invalid", Services: service(3000), Paths: []bridge.PeerPath{
		{NetworkID: "left", IPv4: left.String(), Services: service(3001)},
		{NetworkID: "right", IPv4: right.String(), Services: service(3002)},
	}}}
	phones := s.Phones("")
	if len(phones) != 2 || phones[0].NetworkID != "left" || phones[1].NetworkID != "right" ||
		!slices.Equal(phones[0].Targets, []string{net.JoinHostPort(left.String(), "3001")}) ||
		!slices.Equal(phones[1].Targets, []string{net.JoinHostPort(right.String(), "3002")}) {
		t.Fatal("mixed path targets")
	}
	if !s.MatchesOverlayEndpoint(phones[1].Targets[0]) || !s.HasPeerIP(&net.TCPAddr{IP: left}) {
		t.Fatal("path-only IP classified as direct")
	}
	if p, ok := s.ResolvePhoneByNodeID(id.Hex()); !ok || !slices.Equal(p.Targets, phones[0].Targets) {
		t.Fatal("repair used aggregate fields")
	}
	s.Peers[0].Paths = nil
	s.Status.Networks[0].ScopedSOCKS5 = true
	f := NewBridgeForwarder(nil)
	defer f.Close()
	f.UpdateSnapshot(s)
	if _, err := f.Target("", "aggregate.invalid:3000"); err == nil {
		t.Fatal("ambiguous flat record reached proxy")
	}
	if p, ok := s.ResolvePhoneByNodeID(id.Hex()); ok && p.NetworkID != "" {
		t.Fatal("guessed flat network")
	}
	for _, p := range s.Phones("") {
		if p.NetworkID != "" {
			t.Fatal("guessed fingerprint route")
		}
	}
	s.Peers[0].NetworkIDs = []string{"right"}
	if p, ok := s.ResolvePhoneByNodeID(id.Hex()); !ok || p.NetworkID != "right" || len(p.Targets) != 1 {
		t.Fatal("lost legacy single path")
	}
}

// scopedFixtureBridge permits only the requested network and rejects unscoped upgrades.
type scopedFixtureBridge struct{ *stubBridgeHandler }

// HandleSOCKS5 rejects an accidental downgrade to the legacy handshake.
func (h *scopedFixtureBridge) HandleSOCKS5(context.Context, bridge.Caller, net.Conn) error {
	return bridge.ErrUnavailable
}

// PrepareSOCKS5 binds the echo stream to the left network.
func (h *scopedFixtureBridge) PrepareSOCKS5(ctx context.Context, caller bridge.Caller, id string) (func(net.Conn) error, error) {
	if id != "left" {
		return nil, bridge.ErrUnavailable
	}
	return func(c net.Conn) error { return h.stubBridgeHandler.HandleSOCKS5(ctx, caller, c) }, nil
}

// TestScopedStreamLifetime checks the real upgrade and both sides of selective retirement.
func TestScopedStreamLifetime(t *testing.T) {
	s := pathFixture()
	s.Status.Networks[0].ScopedSOCKS5 = true
	s.Peers = []bridge.PeerRecord{{Paths: []bridge.PeerPath{{NetworkID: "left", ScopedDomain: "fixture.invalid"}, {NetworkID: "right", ScopedDomain: "fixture.invalid"}}}}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	h := &scopedFixtureBridge{newStubBridgeHandler(pathFixture().Status, nil)}
	h.socks5Target = ln.Addr().String()
	f := NewBridgeForwarder(newPipeBridgeClient(t, h))
	defer f.Close()
	f.UpdateSnapshot(s)
	addr, err := f.Target("left", "fixture.invalid:3001")
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	deadline := time.Now().Add(3 * time.Second)
	_ = ln.SetDeadline(deadline)
	remote, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	_ = c.SetDeadline(deadline)
	_ = remote.SetDeadline(deadline)
	s.Status.Networks[1].Connected = false
	s.Peers = []bridge.PeerRecord{{Paths: s.Peers[0].Paths[:1]}}
	f.UpdateSnapshot(s)
	if _, err := remote.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := io.ReadFull(c, b[:]); err != nil || b[0] != 1 {
		t.Fatal("unrelated network closed stream", err)
	}
	s.Peers = nil
	f.UpdateSnapshot(s)
	if _, err := c.Read(b[:]); err == nil || f.OwnsAddr(addr) {
		t.Fatal("withdrawn stream retained")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("stream retirement timed out")
	}
}

// TestAssistantForwardOwnership checks previously issued addresses after peer-only changes.
func TestAssistantForwardOwnership(t *testing.T) {
	const target = "fixture.invalid:3001"
	peer := func(id string) bridge.PeerRecord {
		return bridge.PeerRecord{NetworkIDs: []string{id}, ScopedDomain: "fixture.invalid"}
	}
	for _, next := range [][]bridge.PeerRecord{nil, {peer("right")}, {peer("left"), peer("right")}} {
		s := pathFixture()
		s.Peers = []bridge.PeerRecord{peer("left")}
		f := NewBridgeForwarder(nil)
		t.Cleanup(f.Close)
		f.UpdateSnapshot(s)
		addr, err := f.Target("left", target)
		if err != nil || !f.OwnsAddr(addr) {
			t.Fatal("missing legacy listener", err)
		}
		s.Peers = next
		f.UpdateSnapshot(s)
		if f.OwnsAddr(addr) {
			t.Fatal("stale listener survived ownership change")
		}
		if _, err := f.Target("left", target); err == nil {
			t.Fatal("retired route recreated")
		}
	}
}

// TestAssistantForwardStability exercises scoped reuse and explicit manual destinations.
func TestAssistantForwardStability(t *testing.T) {
	s := pathFixture()
	s.Status.Networks[0].ScopedSOCKS5 = true
	f := NewBridgeForwarder(nil)
	defer f.Close()
	f.UpdateSnapshot(s)
	const target = "fixture.invalid:3001"
	a, err := f.Target("left", target)
	if err != nil {
		t.Fatal(err)
	}
	manual, err := f.Target("", target)
	if err != nil || manual == a {
		t.Fatal("manual destination collapsed into scoped path", err)
	}
	slices.Reverse(s.Status.Networks)
	s.Status.Networks[1].Name = "renamed"
	s.Status.Networks[0].Connected = false
	f.UpdateSnapshot(s)
	if b, err := f.Target("left", target); err != nil || a != b || !f.OwnsAddr(a) {
		t.Fatal("unrelated change interrupted listener")
	}
	f.Reset()
	if _, err := f.Target("left", target); err == nil || f.OwnsAddr(a) {
		t.Fatal("reset allowed obsolete route")
	}
}

// TestLegacySingleNetworkForward preserves older peers without network IDs until a switch.
func TestLegacySingleNetworkForward(t *testing.T) {
	s := pathFixture()
	s.Status.Networks[1].Connected = false
	s.Peers = []bridge.PeerRecord{{ScopedDomain: "legacy.invalid"}}
	f := NewBridgeForwarder(nil)
	defer f.Close()
	f.UpdateSnapshot(s)
	const target = "legacy.invalid:3001"
	addr, err := f.Target("", target)
	if err != nil || !f.OwnsAddr(addr) {
		t.Fatal("legacy path unavailable", err)
	}
	s.Status.Networks[0].PeerCount++
	f.UpdateSnapshot(s)
	if again, err := f.Target("", target); err != nil || again != addr {
		t.Fatal("legacy listener not reused", err)
	}
	s.Status.Networks[0].Connected = false
	s.Status.Networks[1].Connected = true
	f.UpdateSnapshot(s)
	if f.OwnsAddr(addr) {
		t.Fatal("legacy listener survived a network switch")
	}
}
